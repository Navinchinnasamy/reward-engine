// Package metrics exposes Prometheus metrics for evaluations, rewards and HTTP.
package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"rewardengine/internal/domain"
)

// Metrics implements service.Metrics and the HTTP middleware hooks.
type Metrics struct {
	reg          *prometheus.Registry
	evals        *prometheus.HistogramVec
	rewards      *prometheus.CounterVec
	rewardCost   *prometheus.CounterVec
	httpRequests *prometheus.HistogramVec
}

// New registers all collectors on a fresh registry.
func New() *Metrics {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	m := &Metrics{reg: reg,
		evals: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "reward_evaluations_seconds", Help: "Evaluation latency by outcome.",
			Buckets: []float64{.0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1}}, []string{"outcome"}),
		rewards:    prometheus.NewCounterVec(prometheus.CounterOpts{Name: "reward_issued_total", Help: "Rewards issued."}, []string{"campaign", "type"}),
		rewardCost: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "reward_cost_rupees_total", Help: "Cost of rewards issued, in rupees."}, []string{"campaign"}),
		httpRequests: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "http_request_duration_seconds", Help: "HTTP latency by route and status.",
			Buckets: prometheus.DefBuckets}, []string{"route", "method", "status"}),
	}
	reg.MustRegister(m.evals, m.rewards, m.rewardCost, m.httpRequests)
	return m
}

// ObserveEvaluation records one evaluation.
func (m *Metrics) ObserveEvaluation(outcome string, d time.Duration) {
	m.evals.WithLabelValues(outcome).Observe(d.Seconds())
}

// ObserveReward records one issued reward.
func (m *Metrics) ObserveReward(campaign, rewardType string, cost domain.Money) {
	m.rewards.WithLabelValues(campaign, rewardType).Inc()
	m.rewardCost.WithLabelValues(campaign).Add(cost.Float())
}

// ObserveHTTP records one request.
func (m *Metrics) ObserveHTTP(route, method string, status int, d time.Duration) {
	m.httpRequests.WithLabelValues(route, method, strconv.Itoa(status)).Observe(d.Seconds())
}

// Handler serves /metrics.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.reg, promhttp.HandlerOpts{})
}
