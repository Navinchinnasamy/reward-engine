// Package httpapi is the REST layer: routing, middleware, JSON mapping and
// error translation. Business rules live in the service package.
package httpapi

import (
	"context"
	_ "embed"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"rewardengine/internal/domain"
	"rewardengine/internal/service"
	"rewardengine/internal/store"
)

//go:embed openapi.yaml
var openAPISpec []byte

// Campaigns is what the API needs from the campaign service.
type Campaigns interface {
	Create(ctx context.Context, actor string, c *domain.Campaign) (*domain.Campaign, error)
	Update(ctx context.Context, actor string, id int64, in *domain.Campaign, expectedVersion int) (*domain.Campaign, error)
	Transition(ctx context.Context, actor string, id int64, action, note string, expectedVersion int) (*domain.Campaign, error)
	Clone(ctx context.Context, actor string, id int64, code, name string) (*domain.Campaign, error)
	Get(ctx context.Context, id int64) (*domain.Campaign, error)
	List(ctx context.Context, f store.CampaignFilter) ([]*domain.Campaign, error)
	Audit(ctx context.Context, id int64) ([]store.AuditEntry, error)
	Validate(c *domain.Campaign) error
}

// Evaluations is the live transaction path.
type Evaluations interface {
	Evaluate(ctx context.Context, txn *domain.Transaction) (*domain.EvaluationResult, error)
	Reverse(ctx context.Context, txnID, reason string) (*service.ReverseResult, error)
}

// DryRuns runs sandbox evaluations.
type DryRuns interface {
	Run(ctx context.Context, req service.DryRunRequest) (*service.DryRunReport, error)
}

// Dashboards builds the home screen.
type Dashboards interface {
	Get(ctx context.Context) (*service.Dashboard, error)
}

// RewardLedger reads issued rewards.
type RewardLedger interface {
	SearchRewards(ctx context.Context, f store.RewardFilter) ([]domain.Reward, int64, error)
	RewardsByTransaction(ctx context.Context, txnID string) ([]domain.Reward, error)
}

// HTTPMetrics records request metrics.
type HTTPMetrics interface {
	ObserveHTTP(route, method string, status int, d time.Duration)
	Handler() http.Handler
}

// Check is one readiness probe (database, Redis).
type Check struct {
	Name string
	Fn   func(ctx context.Context) error
}

// Info describes the running server for the dashboard's settings screen.
type Info struct {
	Version          string `json:"version"`
	Mode             string `json:"mode"`
	Database         string `json:"database"`
	Redis            bool   `json:"redis"`
	ApprovalRequired bool   `json:"approvalRequired"`
	SecurityEnabled  bool   `json:"securityEnabled"`
	Timezone         string `json:"timezone"`
}

// Security holds API keys. Admin keys can do everything; client keys can
// only evaluate, reverse and read a transaction's rewards.
type Security struct {
	Enabled    bool
	AdminKeys  []string
	ClientKeys []string
}

// Server wires handlers to services.
type Server struct {
	Campaigns   Campaigns
	Evaluations Evaluations
	DryRuns     DryRuns
	Dashboard   Dashboards
	Ledger      RewardLedger
	Metrics     HTTPMetrics
	Checks      []Check
	Info        Info
	Security    Security
	CORSOrigins []string
	UI          fs.FS // built dashboard; nil when Nginx serves it
	Log         *slog.Logger
	Loc         *time.Location
	MaxCSVBytes int64
	MaxRows     int
}

// Handler returns the full HTTP handler with middleware.
func (s *Server) Handler() http.Handler {
	if s.Log == nil {
		s.Log = slog.Default()
	}
	if s.Loc == nil {
		s.Loc = time.UTC
	}
	mux := http.NewServeMux()
	client := func(p string, h http.HandlerFunc) { mux.Handle(p, s.auth(roleClient, h)) }
	admin := func(p string, h http.HandlerFunc) { mux.Handle(p, s.auth(roleAdmin, h)) }

	client("POST /api/v1/evaluate", s.evaluate)
	client("POST /api/v1/transactions/{id}/reverse", s.reverse)
	client("GET /api/v1/transactions/{id}/rewards", s.transactionRewards)

	admin("GET /api/v1/rewards", s.searchRewards)
	admin("GET /api/v1/campaigns", s.listCampaigns)
	admin("POST /api/v1/campaigns", s.createCampaign)
	admin("POST /api/v1/campaigns/validate", s.validateCampaign)
	admin("GET /api/v1/campaigns/{id}", s.getCampaign)
	admin("PUT /api/v1/campaigns/{id}", s.updateCampaign)
	admin("POST /api/v1/campaigns/{id}/actions/{action}", s.transition)
	admin("POST /api/v1/campaigns/{id}/clone", s.cloneCampaign)
	admin("GET /api/v1/campaigns/{id}/audit", s.audit)
	admin("GET /api/v1/meta", s.meta)
	admin("POST /api/v1/dry-run", s.dryRun)
	admin("POST /api/v1/dry-run/csv", s.dryRunCSV)
	admin("GET /api/v1/dry-run/datasets", s.datasets)
	admin("GET /api/v1/dry-run/datasets/{name}", s.downloadDataset)
	admin("GET /api/v1/dashboard", s.dashboard)

	mux.HandleFunc("GET /api/openapi.yaml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		w.Write(openAPISpec)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", s.ready)
	if s.Metrics != nil {
		mux.Handle("GET /metrics", s.Metrics.Handler())
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusNotFound, "not_found", "no such API route")
	})
	if s.UI != nil {
		mux.Handle("/", spaHandler(s.UI))
	}
	return s.requestID(s.recoverer(s.logging(s.cors(mux))))
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	out := map[string]string{}
	status := http.StatusOK
	for _, c := range s.Checks {
		if err := c.Fn(ctx); err != nil {
			out[c.Name] = "down: " + err.Error()
			status = http.StatusServiceUnavailable
		} else {
			out[c.Name] = "up"
		}
	}
	writeJSON(w, status, out)
}

// spaHandler serves the built dashboard and falls back to index.html for
// client-side routes.
func spaHandler(ui fs.FS) http.Handler {
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if _, err := fs.Stat(ui, p); err == nil {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, ui, "index.html")
	})
}
