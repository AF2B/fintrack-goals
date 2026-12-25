// Package telemetry exposes metrics and profiles, and reports errors.
package telemetry

import (
	"net/http"
	"net/http/pprof"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics holds the metrics of the service; build it with [NewMetrics].
type Metrics struct {
	registry *prometheus.Registry
	requests *prometheus.HistogramVec
}

// NewMetrics registers the metrics of the runtime and of the HTTP API.
func NewMetrics() *Metrics {
	metrics := &Metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "Duration of the HTTP requests; its count gives rate and errors.",
			Buckets: prometheus.DefBuckets,
		}, []string{"route", "status"}),
	}
	metrics.registry.MustRegister(
		metrics.requests,
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
	return metrics
}

// ObserveRequest records one finished request.
//
// Parameters:
//   - route: pattern of the route, never the raw path: every distinct value
//     creates a new series
//   - status: HTTP status sent to the client
//   - duration: time from the first byte read to the end of the handler
func (m *Metrics) ObserveRequest(
	route string,
	status int,
	duration time.Duration,
) {
	m.requests.WithLabelValues(route, strconv.Itoa(status)).Observe(duration.Seconds())
}

// NewAdminHandler serves /metrics and /debug/pprof/. Expose it only inside the
// network: a profile reveals internals of the service.
func NewAdminHandler(metrics *Metrics) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(metrics.registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
	return mux
}
