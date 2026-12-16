// Command loadtest sends payments to /api/v1/evaluate at a fixed rate
// (open loop, so a slow server cannot slow the arrival rate down) and reports
// throughput, error rate and latency percentiles.
//
//	loadtest -url http://localhost:8080 -rate 300 -duration 60s -users 50000
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type result struct {
	latency  time.Duration
	status   int
	rewarded bool
	err      bool
}

// Summary is printed as a table and optionally written as JSON.
type Summary struct {
	TargetRate   int     `json:"targetRate"`
	DurationSec  float64 `json:"durationSec"`
	Sent         int     `json:"sent"`
	OK           int     `json:"ok"`
	Errors       int     `json:"errors"`
	AchievedRPS  float64 `json:"achievedRps"`
	RewardedPct  float64 `json:"rewardedPct"`
	P50ms        float64 `json:"p50Ms"`
	P90ms        float64 `json:"p90Ms"`
	P95ms        float64 `json:"p95Ms"`
	P99ms        float64 `json:"p99Ms"`
	MaxMs        float64 `json:"maxMs"`
	StatusCounts map[int]int `json:"statusCounts"`
}

var types = []struct {
	t string
	w int
}{{"UPI", 50}, {"CARD", 18}, {"BILL_PAY", 12}, {"RECHARGE", 10}, {"WALLET_LOAD", 5}, {"P2P", 5}}

func pickType(r *rand.Rand) string {
	n := r.IntN(100)
	for _, x := range types {
		if n < x.w {
			return x.t
		}
		n -= x.w
	}
	return "UPI"
}

func main() {
	url := flag.String("url", "http://localhost:8080", "server base URL")
	rate := flag.Int("rate", 100, "requests per second")
	dur := flag.Duration("duration", 30*time.Second, "how long to send")
	users := flag.Int("users", 50000, "distinct user ids")
	key := flag.String("key", "", "client API key (X-API-Key)")
	prefix := flag.String("prefix", fmt.Sprintf("LT%d", time.Now().Unix()), "transaction id prefix (keep unique per run)")
	out := flag.String("json", "", "write the summary as JSON to this file")
	maxInFlight := flag.Int("max-in-flight", 2000, "cap on concurrent requests")
	flag.Parse()

	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{MaxIdleConns: 4000, MaxIdleConnsPerHost: 4000, IdleConnTimeout: 90 * time.Second}}
	total := int(float64(*rate) * dur.Seconds())
	results := make([]result, 0, total)
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, *maxInFlight)
	var dropped atomic.Int64

	interval := time.Second / time.Duration(*rate)
	start := time.Now()
	fmt.Fprintf(os.Stderr, "sending %d requests at %d/s for %s to %s\n", total, *rate, *dur, *url)
	for i := 0; i < total; i++ {
		next := start.Add(time.Duration(i) * interval)
		if d := time.Until(next); d > 0 {
			time.Sleep(d)
		}
		select {
		case sem <- struct{}{}:
		default:
			dropped.Add(1)
			continue
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			r := rand.New(rand.NewPCG(uint64(i), 7))
			typ := pickType(r)
			amount := float64(r.IntN(500000)+100) / 100
			attrs := map[string]any{"userSegment": []string{"NEW", "REGULAR", "REGULAR", "DORMANT", "HNI"}[r.IntN(5)], "tier": []string{"SILVER", "SILVER", "GOLD", "PLATINUM"}[r.IntN(4)], "isNewUser": r.IntN(10) == 0}
			body, _ := json.Marshal(map[string]any{"transactionId": fmt.Sprintf("%s-%d", *prefix, i), "userId": fmt.Sprintf("LU%d", r.IntN(*users)),
				"amount": amount, "txnType": typ, "channel": "APP", "mcc": []string{"5411", "5812", "5999", "4900"}[r.IntN(4)], "attributes": attrs})
			req, _ := http.NewRequest("POST", strings.TrimRight(*url, "/")+"/api/v1/evaluate", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if *key != "" {
				req.Header.Set("X-API-Key", *key)
			}
			t0 := time.Now()
			resp, err := client.Do(req)
			res := result{latency: time.Since(t0)}
			if err != nil {
				res.err = true
			} else {
				res.status = resp.StatusCode
				var parsed struct {
					Rewards []json.RawMessage `json:"rewards"`
				}
				raw, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				res.latency = time.Since(t0)
				if json.Unmarshal(raw, &parsed) == nil {
					res.rewarded = len(parsed.Rewards) > 0
				}
			}
			mu.Lock()
			results = append(results, res)
			mu.Unlock()
		}(i)
	}
	sendDone := time.Since(start)
	wg.Wait()

	s := summarize(results, *rate, sendDone)
	s.Errors += int(dropped.Load())
	printSummary(s, dropped.Load())
	if *out != "" {
		raw, _ := json.MarshalIndent(s, "", "  ")
		os.WriteFile(*out, raw, 0o644)
	}
	if s.Errors > 0 {
		os.Exit(1)
	}
}

func pctl(lat []time.Duration, p float64) float64 {
	if len(lat) == 0 {
		return 0
	}
	i := int(float64(len(lat)-1) * p)
	return float64(lat[i].Microseconds()) / 1000
}

func summarize(rs []result, rate int, elapsed time.Duration) Summary {
	s := Summary{TargetRate: rate, DurationSec: elapsed.Seconds(), Sent: len(rs), StatusCounts: map[int]int{}}
	lat := make([]time.Duration, 0, len(rs))
	rewarded := 0
	for _, r := range rs {
		if r.err {
			s.Errors++
			continue
		}
		s.StatusCounts[r.status]++
		if r.status == 200 {
			s.OK++
			lat = append(lat, r.latency)
			if r.rewarded {
				rewarded++
			}
		} else {
			s.Errors++
		}
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	s.AchievedRPS = float64(s.OK) / elapsed.Seconds()
	if s.OK > 0 {
		s.RewardedPct = 100 * float64(rewarded) / float64(s.OK)
	}
	s.P50ms, s.P90ms, s.P95ms, s.P99ms = pctl(lat, .50), pctl(lat, .90), pctl(lat, .95), pctl(lat, .99)
	if len(lat) > 0 {
		s.MaxMs = float64(lat[len(lat)-1].Microseconds()) / 1000
	}
	return s
}

func printSummary(s Summary, dropped int64) {
	fmt.Printf("target %d/s | sent %d in %.1fs | ok %d | errors %d (dropped %d) | achieved %.1f/s | rewarded %.1f%%\n",
		s.TargetRate, s.Sent, s.DurationSec, s.OK, s.Errors, dropped, s.AchievedRPS, s.RewardedPct)
	fmt.Printf("latency ms: p50 %.2f | p90 %.2f | p95 %.2f | p99 %.2f | max %.2f | statuses %v\n", s.P50ms, s.P90ms, s.P95ms, s.P99ms, s.MaxMs, s.StatusCounts)
}
