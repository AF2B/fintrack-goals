// Package httpapi exposes the service over HTTP: routes, middlewares and the
// translation of errors.
package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/sirupsen/logrus"
)

const (
	maxBodyBytes     = 1 << 20
	readinessTimeout = 2 * time.Second
)

// Pinger tells whether a dependency answers.
type Pinger interface {
	Ping(ctx context.Context) error
}

// RequestObserver records the finished requests.
type RequestObserver interface {
	ObserveRequest(route string, status int, duration time.Duration)
}

// Dependencies holds what the API needs. Every field is required.
type Dependencies struct {
	Logger   *logrus.Logger
	Observer RequestObserver
	Database Pinger
}

type api struct {
	logger   *logrus.Logger
	observer RequestObserver
	database Pinger
}

// New builds the handler of the public API, middlewares included.
func New(dependencies Dependencies) http.Handler {
	service := &api{
		logger:   dependencies.Logger,
		observer: dependencies.Observer,
		database: dependencies.Database,
	}
	return service.withMiddlewares(service.routes())
}

func (a *api) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.handleHealth)
	mux.HandleFunc("GET /readyz", a.handleReadiness)
	return mux
}

// handleHealth answers whether the process is alive. It ignores dependencies:
// restarting the pod does not fix a database that is down.
func (*api) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

// handleReadiness answers whether the service can receive traffic.
func (a *api) handleReadiness(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
	defer cancel()

	if err := a.database.Ping(ctx); err != nil {
		a.logger.WithContext(ctx).WithError(err).Warn("database does not answer")
		a.writeProblem(w, r, unavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
