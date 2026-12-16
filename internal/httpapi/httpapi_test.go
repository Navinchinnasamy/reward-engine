package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"log/slog"

	"rewardengine/internal/app"
	"rewardengine/internal/config"
)

type client struct {
	t   *testing.T
	srv *httptest.Server
	key string
	usr string
}

func newServer(t *testing.T, mutate func(*config.Config)) *client {
	t.Helper()
	cfg := config.Default()
	cfg.Database.DSN = filepath.Join(t.TempDir(), "api.db")
	cfg.Demo.Seed = true
	if mutate != nil {
		mutate(&cfg)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}, "assets/app.js": {Data: []byte("js")}}
	a, err := app.Build(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), ui)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler)
	t.Cleanup(func() { srv.Close(); a.Close() })
	return &client{t: t, srv: srv, usr: "maker"}
}

func (c *client) do(method, path string, body any) (int, map[string]any, http.Header) {
	c.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		raw, _ := json.Marshal(b)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, c.srv.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	if c.key != "" {
		req.Header.Set("X-API-Key", c.key)
	}
	req.Header.Set("X-User", c.usr)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	if len(out) == 0 {
		out["_raw"] = string(raw)
	}
	return resp.StatusCode, out, resp.Header
}

func errCode(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func TestEvaluateAndReplay(t *testing.T) {
	c := newServer(t, nil)
	txn := map[string]any{"transactionId": "H1", "userId": "U1", "amount": 499, "txnType": "UPI"}
	st, body, _ := c.do("POST", "/api/v1/evaluate", txn)
	if st != 200 || body["totalCashback"].(float64) != 24.95 {
		t.Fatalf("%d %v", st, body)
	}
	st, body, h := c.do("POST", "/api/v1/evaluate", txn)
	if st != 200 || body["duplicate"] != true || h.Get("Idempotent-Replay") != "true" {
		t.Fatalf("replay %d %v", st, body)
	}
	st, body, _ = c.do("GET", "/api/v1/transactions/H1/rewards", nil)
	if st != 200 || len(body["rewards"].([]any)) != 1 {
		t.Fatalf("%d %v", st, body)
	}
	st, body, _ = c.do("POST", "/api/v1/transactions/H1/reverse", map[string]string{"reason": "refund"})
	if st != 200 || body["reversed"].(float64) != 1 {
		t.Fatalf("reverse %d %v", st, body)
	}
}

func TestEvaluateBadInput(t *testing.T) {
	c := newServer(t, nil)
	cases := []struct {
		body any
		code int
		err  string
	}{
		{"{not json", 400, "bad_request"},
		{map[string]any{"transactionId": "X", "userId": "U", "amount": 1, "surprise": 1}, 400, "bad_request"},
		{map[string]any{"transactionId": "", "userId": "", "amount": -5}, 422, "validation_failed"},
		{map[string]any{"transactionId": "X", "userId": "U", "amount": 10.555}, 400, "bad_request"},
	}
	for _, tc := range cases {
		st, body, _ := c.do("POST", "/api/v1/evaluate", tc.body)
		if st != tc.code || errCode(body) != tc.err {
			t.Errorf("%v: got %d %v", tc.body, st, body)
		}
	}
	if st, _, _ := c.do("POST", "/api/v1/transactions/NOPE/reverse", nil); st != 404 {
		t.Errorf("reverse unknown: %d", st)
	}
	if st, body, _ := c.do("GET", "/api/v1/nothing", nil); st != 404 || errCode(body) != "not_found" {
		t.Errorf("unknown route: %d", st)
	}
}

func campaignBody(code string) map[string]any {
	return map[string]any{"code": code, "name": "API test " + code, "priority": 10,
		"conditions": map[string]any{"type": "group", "logic": "AND", "children": []any{map[string]any{"type": "rule", "field": "txnType", "operator": "eq", "value": "CARD"}}},
		"reward":     map[string]any{"type": "CASHBACK_FIXED", "fixedAmount": 15},
		"budget":     map[string]any{"totalBudget": 1000, "userDailyBudget": 30}}
}

func TestCampaignLifecycleOverHTTP(t *testing.T) {
	c := newServer(t, nil)
	st, body, h := c.do("POST", "/api/v1/campaigns", campaignBody("card-15"))
	if st != 201 || body["status"] != "DRAFT" || h.Get("Location") == "" {
		t.Fatalf("create %d %v", st, body)
	}
	id := int(body["id"].(float64))
	path := "/api/v1/campaigns/" + itoa(id)
	if st, body, _ = c.do("POST", "/api/v1/campaigns", campaignBody("CARD-15")); st != 409 {
		t.Fatalf("duplicate code: %d %v", st, body)
	}
	upd := campaignBody("CARD-15")
	upd["version"] = 1
	upd["name"] = "Card ₹15"
	if st, body, _ = c.do("PUT", path, upd); st != 200 || body["version"].(float64) != 2 {
		t.Fatalf("update %d %v", st, body)
	}
	if st, body, _ = c.do("PUT", path, upd); st != 409 || errCode(body) != "conflict" {
		t.Fatalf("stale update %d %v", st, body)
	}
	if st, body, _ = c.do("POST", path+"/actions/submit", nil); st != 200 || body["status"] != "PENDING_APPROVAL" {
		t.Fatalf("submit %d %v", st, body)
	}
	if st, body, _ = c.do("POST", path+"/actions/approve", nil); st != 403 {
		t.Fatalf("self approve %d %v", st, body)
	}
	c.usr = "checker"
	if st, body, _ = c.do("POST", path+"/actions/approve", map[string]string{"note": "ok"}); st != 200 || body["status"] != "ACTIVE" || body["approvedBy"] != "checker" {
		t.Fatalf("approve %d %v", st, body)
	}
	if st, body, _ = c.do("POST", path+"/actions/resume", nil); st != 409 || errCode(body) != "invalid_state" {
		t.Fatalf("resume active %d %v", st, body)
	}
	st, body, _ = c.do("POST", "/api/v1/evaluate", map[string]any{"transactionId": "C1", "userId": "U1", "amount": 100, "txnType": "CARD"})
	if st != 200 || body["totalCashback"].(float64) != 15 {
		t.Fatalf("new campaign live at once: %v", body)
	}
	if st, body, _ = c.do("GET", path+"/audit", nil); st != 200 || len(body["items"].([]any)) != 4 {
		t.Fatalf("audit %d %v", st, body)
	}
	if st, body, _ = c.do("POST", path+"/clone", map[string]string{"code": "CARD-15-B"}); st != 201 || body["status"] != "DRAFT" {
		t.Fatalf("clone %d %v", st, body)
	}
	if st, body, _ = c.do("GET", "/api/v1/campaigns?status=active", nil); st != 200 || len(body["items"].([]any)) != 7 {
		t.Fatalf("list active %d %d", st, len(body["items"].([]any)))
	}
	bad := campaignBody("ok-code")
	bad["reward"] = map[string]any{"type": "CASHBACK_PERCENT", "percent": 150}
	if st, body, _ = c.do("POST", "/api/v1/campaigns/validate", bad); st != 422 || len(body["error"].(map[string]any)["fields"].([]any)) == 0 {
		t.Fatalf("validate %d %v", st, body)
	}
	if st, _, _ = c.do("GET", "/api/v1/campaigns/abc", nil); st != 400 {
		t.Fatalf("bad id %d", st)
	}
	if st, _, _ = c.do("GET", "/api/v1/campaigns/9999", nil); st != 404 {
		t.Fatalf("missing %d", st)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestDryRunEndpoints(t *testing.T) {
	c := newServer(t, nil)
	st, body, _ := c.do("POST", "/api/v1/dry-run", map[string]any{"includeActive": true, "dataset": "mixed-500"})
	if st != 200 || body["summary"].(map[string]any)["transactions"].(float64) != 500 {
		t.Fatalf("%d %v", st, body["summary"])
	}
	if st, _, _ = c.do("POST", "/api/v1/dry-run", map[string]any{"includeActive": true, "dataset": "nope"}); st != 404 {
		t.Fatalf("unknown dataset %d", st)
	}
	st, body, _ = c.do("GET", "/api/v1/dry-run/datasets", nil)
	if st != 200 || len(body["items"].([]any)) != 3 {
		t.Fatalf("datasets %v", body)
	}

	upload := func(csv string, fields map[string]string) (int, map[string]any) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "t.csv")
		fw.Write([]byte(csv))
		for k, v := range fields {
			mw.WriteField(k, v)
		}
		mw.Close()
		req, _ := http.NewRequest("POST", c.srv.URL+"/api/v1/dry-run/csv", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out := map[string]any{}
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	draft, _ := json.Marshal(campaignBody("DRAFT-X"))
	st, body = upload("userId,amount,txnType\nU1,100,CARD\nU1,100,CARD\nU1,100,CARD\n,5,CARD\n", map[string]string{"draft": string(draft)})
	sum := body["summary"].(map[string]any)
	if st != 200 || sum["rewards"].(float64) != 2 || sum["rowsSkipped"].(float64) != 1 || len(body["errors"].([]any)) != 1 {
		t.Fatalf("csv %d %v", st, body)
	}
	if st, body = upload("foo,bar\n1,2\n", map[string]string{"includeActive": "true"}); st != 422 || errCode(body) != "bad_csv" {
		t.Fatalf("bad csv %d %v", st, body)
	}
	if st, _ = upload("userId,amount\nU1,1\n", map[string]string{"campaignIds": "x"}); st != 400 {
		t.Fatalf("bad ids %d", st)
	}
}

func TestDashboardMetaHealthAndUI(t *testing.T) {
	c := newServer(t, nil)
	if st, body, _ := c.do("GET", "/api/v1/dashboard", nil); st != 200 || body["activeCampaigns"].(float64) != 6 {
		t.Fatalf("dashboard %d %v", st, body)
	}
	if st, body, _ := c.do("GET", "/api/v1/meta", nil); st != 200 || len(body["rewardTypes"].([]any)) != 7 {
		t.Fatalf("meta %d", st)
	}
	for _, p := range []string{"/healthz", "/readyz", "/metrics", "/api/openapi.yaml"} {
		if st, _, _ := c.do("GET", p, nil); st != 200 {
			t.Errorf("%s: %d", p, st)
		}
	}
	if _, body, _ := c.do("GET", "/campaigns/12/edit", nil); !strings.Contains(body["_raw"].(string), "app") {
		t.Errorf("client routes should fall back to index.html: %v", body)
	}
	if _, body, h := c.do("GET", "/assets/app.js", nil); body["_raw"] != "js" || !strings.Contains(h.Get("Cache-Control"), "immutable") {
		t.Errorf("assets: %v %v", body, h)
	}
	if st, _, _ := c.do("GET", "/metrics", nil); st != 200 {
		t.Error("metrics")
	}
}

func TestSecurityKeys(t *testing.T) {
	c := newServer(t, func(cfg *config.Config) {
		cfg.Security.Enabled = true
		cfg.Security.AdminKeys = []string{"admin-key"}
		cfg.Security.ClientKeys = []string{"client-key"}
	})
	txn := map[string]any{"transactionId": "K1", "userId": "U1", "amount": 499, "txnType": "UPI"}
	if st, body, _ := c.do("POST", "/api/v1/evaluate", txn); st != 401 || errCode(body) != "unauthorized" {
		t.Fatalf("no key %d", st)
	}
	c.key = "wrong"
	if st, _, _ := c.do("GET", "/api/v1/dashboard", nil); st != 401 {
		t.Fatalf("wrong key %d", st)
	}
	c.key = "client-key"
	if st, _, _ := c.do("POST", "/api/v1/evaluate", txn); st != 200 {
		t.Fatalf("client evaluate %d", st)
	}
	if st, body, _ := c.do("GET", "/api/v1/campaigns", nil); st != 403 || errCode(body) != "forbidden" {
		t.Fatalf("client on admin route %d", st)
	}
	c.key = "admin-key"
	if st, _, _ := c.do("GET", "/api/v1/campaigns", nil); st != 200 {
		t.Fatalf("admin %d", st)
	}
	c.key = ""
	if st, _, _ := c.do("GET", "/healthz", nil); st != 200 {
		t.Fatal("health must stay open for probes")
	}
}

func TestCORS(t *testing.T) {
	c := newServer(t, func(cfg *config.Config) { cfg.Server.CORSOrigins = []string{"http://localhost:5173"} })
	req, _ := http.NewRequest("OPTIONS", c.srv.URL+"/api/v1/meta", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != 204 || resp.Header.Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Fatalf("preflight %d %v", resp.StatusCode, resp.Header)
	}
	req.Header.Set("Origin", "http://evil.example")
	resp, _ = http.DefaultClient.Do(req)
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("unknown origin must not be allowed")
	}
}
