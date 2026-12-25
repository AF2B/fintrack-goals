package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/AF2B/fintrack-goals/internal/ledger"
	"github.com/AF2B/fintrack-goals/internal/logging"
	"github.com/AF2B/fintrack-goals/internal/planning"
	"github.com/AF2B/fintrack-goals/internal/sheet"
)

const (
	contentTypeHeader  = "Content-Type"
	jsonContentType    = "application/json"
	problemContentType = "application/problem+json"
	// statusClientLeft is the one nginx records for the same case. Nobody reads
	// the answer: it keeps the request out of the failures of the service.
	statusClientLeft = 499
)

// problem is an error the client may see. The code is stable: clients compare
// it, and never the title. Internal details stay in the log.
type problem struct {
	status int
	code   string
	title  string
}

var (
	internalError     = problem{http.StatusInternalServerError, "internal_error", "Something went wrong"}
	unavailable       = problem{http.StatusServiceUnavailable, "unavailable", "The service is not ready"}
	unauthenticated   = problem{http.StatusUnauthorized, "unauthenticated", "The request has no owner"}
	notFound          = problem{http.StatusNotFound, "not_found", "The resource does not exist"}
	goalCompleted     = problem{http.StatusConflict, "goal_completed", "The goal has nothing left to save"}
	alreadySent       = problem{http.StatusConflict, "already_sent", "The same request was recorded with other values"}
	goalChanged       = problem{http.StatusConflict, "goal_changed", "The saved amount changed since the goal was read"}
	nothingToCopy     = problem{http.StatusConflict, "nothing_to_copy", "No earlier month has a limit that this one lacks"}
	ledgerUnavailable = problem{http.StatusBadGateway, "ledger_unavailable", "The entries cannot be read now"}
	invalidRequest    = problem{http.StatusBadRequest, "invalid_request", "The request cannot be read"}
	invalidValue      = problem{http.StatusUnprocessableEntity, "invalid_value", "Some values are not valid"}
	tooLarge          = problem{http.StatusRequestEntityTooLarge, "too_large", "The request is too large"}
	clientLeft        = problem{statusClientLeft, "client_left", "The client did not wait for the answer"}
)

// problemBody is the RFC 9457 representation of a problem.
type problemBody struct {
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Code      string `json:"code"`
	RequestID string `json:"request_id"`
	detail
}

// maxReportedLines keeps the answer readable when a whole file is wrong.
const maxReportedLines = 100

// detail tells what is invalid in the input, when there is something.
type detail struct {
	Fields []string           `json:"fields,omitempty"`
	Lines  []*sheet.LineError `json:"lines,omitempty"`
}

// invalidLines collects every joined [sheet.LineError], up to the limit.
func invalidLines(cause error) []*sheet.LineError {
	if joined, isJoined := cause.(interface{ Unwrap() []error }); isJoined { //nolint:errorlint // walks the tree
		members := joined.Unwrap()
		lines := make([]*sheet.LineError, 0, min(len(members), maxReportedLines))
		for _, member := range members {
			lines = append(lines, invalidLines(member)...)
		}
		return lines[:min(len(lines), maxReportedLines)]
	}
	if invalid, isLine := errors.AsType[*sheet.LineError](cause); isLine {
		return []*sheet.LineError{invalid}
	}
	return nil
}

// writeError answers the error of a handler. What no rule explains is a failure
// of the service: it goes to the log, never to the client.
func (a *api) writeError(w http.ResponseWriter, r *http.Request, cause error) {
	known := classify(cause)
	if errors.Is(r.Context().Err(), context.Canceled) && errors.Is(cause, context.Canceled) {
		known = clientLeft
	}
	if known.status >= http.StatusInternalServerError {
		a.logger.WithContext(r.Context()).WithError(cause).Error("request failed")
	}
	a.writeProblem(w, r, known, detail{Fields: planning.InvalidFields(cause), Lines: invalidLines(cause)})
}

func classify(cause error) problem {
	var tooManyBytes *http.MaxBytesError
	switch {
	case errors.As(cause, &tooManyBytes):
		return tooLarge
	case errors.Is(cause, errInvalidBody), errors.Is(cause, errInvalidQuery), errors.Is(cause, errInvalidKey):
		return invalidRequest
	case errors.Is(cause, planning.ErrNotFound):
		return notFound
	case errors.Is(cause, ledger.ErrUnavailable):
		return ledgerUnavailable
	case errors.Is(cause, planning.ErrGoalCompleted):
		return goalCompleted
	case errors.Is(cause, planning.ErrAlreadySent):
		return alreadySent
	case errors.Is(cause, planning.ErrGoalChanged):
		return goalChanged
	case errors.Is(cause, planning.ErrNothingToCopy):
		return nothingToCopy
	case errors.Is(cause, planning.ErrInvalid):
		return invalidValue
	default:
		return internalError
	}
}

func (a *api) writeProblem(
	w http.ResponseWriter,
	r *http.Request,
	cause problem,
	details detail,
) {
	w.Header().Set(contentTypeHeader, problemContentType)
	a.writeBody(w, r, cause.status, problemBody{
		Title:     cause.title,
		Status:    cause.status,
		Code:      cause.code,
		RequestID: logging.RequestID(r.Context()),
		detail:    details,
	})
}

func (a *api) writeJSON(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	body any,
) {
	w.Header().Set(contentTypeHeader, jsonContentType)
	a.writeBody(w, r, status, body)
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
