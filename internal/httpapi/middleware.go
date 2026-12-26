package httpapi

import (
	"fmt"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"

	"github.com/AF2B/fintrack-goals/internal/logging"
)

const (
	requestIDHeader = "X-Request-ID"
	unmatchedRoute  = "unmatched"
)

// withMiddlewares wraps the routes. The first line below is the innermost.
//
// The mux writes the route into the request it receives, and observe reads it
// from there. So whatever replaces the request, as MaxBytesHandler and identify
// do, stays outside observe.
func (a *api) withMiddlewares(routes http.Handler) http.Handler {
	handler := a.recoverPanics(routes)
	handler = a.observe(handler)
	handler = limitBody(handler)
	return a.identify(handler)
}

// limitBody accepts a large body only where a person sends files.
func limitBody(next http.Handler) http.Handler {
	common := http.MaxBytesHandler(next, maxBodyBytes)
	files := http.MaxBytesHandler(next, maxFileBytes)
	backup := http.MaxBytesHandler(next, maxBackupBytes)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case filesPath:
			files.ServeHTTP(w, r)
		case backupPath:
			backup.ServeHTTP(w, r)
		default:
			common.ServeHTTP(w, r)
		}
	})
}

// identify gives every request an ID, kept when the caller sends a valid one.
func (a *api) identify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID, err := uuid.Parse(r.Header.Get(requestIDHeader))
		if err != nil {
			requestID, err = uuid.NewV7()
		}
		if err != nil {
			a.logger.WithError(err).Error("request ID not generated")
			a.writeProblem(w, r, internalError, detail{})
			return
		}

		w.Header().Set(requestIDHeader, requestID.String())
		next.ServeHTTP(w, r.WithContext(logging.WithRequestID(r.Context(), requestID.String())))
	})
}

// observe records and logs every request.
func (a *api) observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(recorder, r)

		duration := time.Since(start)
		route := r.Pattern
		if route == "" {
			route = unmatchedRoute
		}
		a.observer.ObserveRequest(route, recorder.sentStatus(), duration)
		// The raw path stays out: it may carry an identifier of a person.
		a.logger.WithContext(r.Context()).WithFields(logrus.Fields{
			"route":       route,
			"status":      recorder.sentStatus(),
			"duration_ms": duration.Milliseconds(),
		}).Info("request finished")
	})
}

// recoverPanics turns a panic into an answer, so that one request never takes
// the process down.
func (a *api) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer a.answerPanic(w, r)
		next.ServeHTTP(w, r)
	})
}

// answerPanic must be deferred directly: recover only works there.
func (a *api) answerPanic(w http.ResponseWriter, r *http.Request) {
	cause := recover()
	if cause == nil {
		return
	}
	if cause == http.ErrAbortHandler { //nolint:errorlint // net/http compares the same value
		panic(cause)
	}
	a.logger.WithContext(r.Context()).
		WithError(fmt.Errorf("panic: %v", cause)).
		WithField("stack", string(debug.Stack())).
		Error("request panicked")
	a.writeProblem(w, r, internalError, detail{})
}

// statusRecorder remembers the status sent to the client.
type statusRecorder struct {
	http.ResponseWriter

	status int
}

// WriteHeader records the first status, the only one that is sent.
func (r *statusRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap gives [http.ResponseController] access to the original writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// sentStatus returns 200 when the handler never set one, as net/http does.
func (r *statusRecorder) sentStatus() int {
	if r.status == 0 {
		return http.StatusOK
	}
	return r.status
}
