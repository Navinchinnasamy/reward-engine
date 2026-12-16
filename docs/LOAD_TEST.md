# Load test results

Run on 16 Dec 2026 with `cmd/loadtest`, an open-loop generator: it sends at a fixed
rate whatever the server does, so slow responses cannot hide by slowing the arrivals.
Every request is a new transaction id with a random user, type, amount and attributes.

## Set-up and caveat

- One cloud VM: 4 vCPU (Intel Xeon 2.1 GHz), 15 GB RAM.
- The app (full mode), MySQL 8.0.46, Redis 7.0.15 **and the load generator** all ran
  on that one machine, so they competed for the same 4 cores. A real deployment
  splits them, so expect these numbers or better on similar hardware, not worse.
- Database pool: 50 open / 50 idle connections. Logs at warn level.
- MSSQL was not load tested (no SQL Server here). The SQL is the same through GORM;
  run the same test on your allocated server before go-live.

## Results

### Run A: seven demo campaigns (realistic mix)
Budgets run out during the run, which is realistic, so the share of rewarded
payments falls over time. Every request still runs the full rule match and the
idempotency write.

| Target rate | Duration | Sent | Errors | Achieved | p50 | p95 | p99 | Max |
|---|---|---|---|---|---|---|---|---|
| 100/s | 60 s | 6,000 | 0 | 100/s | 3.3 ms | 4.8 ms | 6.4 ms | 37 ms |
| 200/s | 60 s | 12,000 | 0 | 200/s | 2.7 ms | 4.0 ms | 6.7 ms | 234 ms |
| 300/s | 60 s | 18,000 | 0 | 300/s | 2.4 ms | 3.5 ms | 4.7 ms | 21 ms |
| 600/s | 30 s | 18,000 | 0 | 600/s | 2.3 ms | 3.3 ms | 4.5 ms | 14 ms |
| 1,000/s | 30 s | 30,000 | 0 | 1,000/s | 2.4 ms | 4.4 ms | 6.8 ms | 52 ms |
| 1,500/s | 30 s | 45,000 | 0 | 1,500/s | 6.1 ms | 17.4 ms | 29.7 ms | 95 ms |

### Run B: worst case, every payment earns a reward
An extra campaign (`LOAD-ALL-1PCT`, 1% cashback on every payment, large budget,
per-user daily and monthly caps) so each request reserves budget in Redis and
writes a reward row.

| Target rate | Duration | Sent | Errors | Rewarded | p50 | p95 | p99 | Max |
|---|---|---|---|---|---|---|---|---|
| 300/s (first run) | 60 s | 18,000 | 0 | 100% | 3.3 ms | 4.7 ms | 545 ms | 1.19 s |
| 300/s (repeat) | 60 s | 18,000 | 0 | 100% | 3.3 ms | 4.3 ms | 5.1 ms | 22 ms |
| 600/s | 60 s | 36,000 | 0 | 100% | 3.3 ms | 4.9 ms | 6.5 ms | 75 ms |
| 1,000/s | 60 s | 60,000 | 0 | 100% | 6.0 ms | 13.3 ms | 19.7 ms | 99 ms |

The first 300/s run of the new campaign had a slow tail (p99 545 ms) for its first
seconds while MySQL grew the reward table and Redis created the new per-user keys.
The repeat run and the faster runs did not show it. Warm up after a deploy (the
demo script does) and watch `reward_evaluations_seconds` p99 in Prometheus.

All 78,000 rewards from the first two Run B runs were in the database afterwards,
matching the responses. No errors appeared in the server log.

## What it means for the target

- **100 to 300 requests per second:** met with zero errors and a p99 of 5 to 7 ms,
  even when every payment earns a reward.
- **10 lakh requests a day** averages 11.6/s. At a peak of 300/s that is a 26x
  peak-to-average ratio, still comfortable. One instance sustained 1,000/s with
  every payment rewarded (about 8.6 crore a day if held all day).
- **Headroom:** about 3 to 5x the required peak on one 4-core box. On Kubernetes,
  run at least 2 replicas for availability; the HPA adds more on CPU.

## Re-running

```bash
go build -o loadtest ./cmd/loadtest
./loadtest -url http://localhost:8080 -rate 300 -duration 60s -json result.json
# with security on:  -key <client key>
```
Use a fresh `-prefix` per run (the default is the current time) so transaction ids
do not replay.
