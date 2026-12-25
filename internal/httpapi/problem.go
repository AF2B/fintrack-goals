package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/AF2B/fintrack-goals/internal/logging"
)

const (
	contentTypeHeader  = "Content-Type"
	problemContentType = "application/problem+json"
)

// problem is an error the client may see. The code is stable: clients compare
// it, and never the title. Internal details stay in the log.
type problem struct {
	status int
	code   string
	title  string
}

var (
	internalError = problem{http.StatusInternalServerError, "internal_error", "Something went wrong"}
	unavailable   = problem{http.StatusServiceUnavailable, "unavailable", "The service is not ready"}
)

// problemBody is the RFC 9457 representation of a problem.
type problemBody struct {
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Code      string `json:"code"`
	RequestID string `json:"request_id"`
}

func (a *api) writeProblem(
	w http.ResponseWriter,
	r *http.Request,
	cause problem,
) {
	w.Header().Set(contentTypeHeader, problemContentType)
	a.writeBody(w, r, cause.status, problemBody{
		Title:     cause.title,
		Status:    cause.status,
		Code:      cause.code,
		RequestID: logging.RequestID(r.Context()),
	})
}

func (a *api) writeBody(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	body any,
) {
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		a.logger.WithContext(r.Context()).WithError(err).Warn("response not written")
	}
}
