package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/google/uuid"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

const (
	ownerHeader = "X-Owner-ID"
	idParameter = "id"
	// requestKeyHeader names a request that creates something, so that sending it
	// again after a lost answer creates nothing.
	requestKeyHeader = "Idempotency-Key"
)

var (
	errInvalidBody  = errors.New("invalid body")
	errInvalidQuery = errors.New("invalid query")
	errInvalidKey   = errors.New("invalid request key")
)

// ownedHandler answers a request made on behalf of an owner.
type ownedHandler func(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error

// owned gives the handler the owner of the request, which only the gateway may
// set, and answers its error.
func (a *api) owned(next ownedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		owner, err := uuid.Parse(r.Header.Get(ownerHeader))
		if err != nil || owner == uuid.Nil {
			a.writeProblem(w, r, unauthenticated, detail{})
			return
		}
		if err := next(w, r, planning.OwnerID(owner)); err != nil {
			a.writeError(w, r, err)
		}
	}
}

// decode reads exactly one JSON value, without unknown fields.
func decode[T any](r *http.Request) (T, error) {
	var body T
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		return body, fmt.Errorf("%w: %w", errInvalidBody, err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return body, fmt.Errorf("%w: more than one value", errInvalidBody)
	}
	return body, nil
}

// pathID reads the identifier of the path. One that is not valid names nothing.
func pathID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(idParameter))
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: %w", planning.ErrNotFound, err)
	}
	return id, nil
}

// requestKey reads the key of the request, or nil when the client sent none.
func requestKey(r *http.Request) (*uuid.UUID, error) {
	text := r.Header.Get(requestKeyHeader)
	if text == "" {
		return nil, nil //nolint:nilnil // no key is a valid request
	}
	key, err := uuid.Parse(text)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidKey, err)
	}
	return &key, nil
}

// optionalQuery returns the zero value when the parameter is absent.
func optionalQuery[T any](
	r *http.Request,
	name string,
	parse func(string) (T, error),
) (T, error) {
	if r.URL.Query().Get(name) == "" {
		var absent T
		return absent, nil
	}
	return parseQuery(r, name, parse)
}

func parseQuery[T any](
	r *http.Request,
	name string,
	parse func(string) (T, error),
) (T, error) {
	value, err := parse(r.URL.Query().Get(name))
	if err != nil {
		return value, fmt.Errorf("%w: %s: %w", errInvalidQuery, name, err)
	}
	return value, nil
}
