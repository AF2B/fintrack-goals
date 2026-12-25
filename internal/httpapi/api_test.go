package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/AF2B/fintrack-goals/internal/httpapi"
	"github.com/AF2B/fintrack-goals/internal/ledger"
	"github.com/AF2B/fintrack-goals/internal/logging"
	"github.com/AF2B/fintrack-goals/internal/planning"
)

var errDatabaseDown = errors.New("connection refused by 10.0.0.7")

type fakeDatabase struct {
	ping func() error
}

func (d fakeDatabase) Ping(context.Context) error { return d.ping() }

type observation struct {
	Route  string
	Status int
}

type fakeObserver struct {
	observations []observation
}

func (o *fakeObserver) ObserveRequest(route string, status int, _ time.Duration) {
	o.observations = append(o.observations, observation{Route: route, Status: status})
}

type fixture struct {
	handler  http.Handler
	observer *fakeObserver
	logs     *bytes.Buffer
}

func newFixture(ping func() error) fixture {
	logs := &bytes.Buffer{}
	logger := logging.New(logs, logrus.InfoLevel)
	observer := &fakeObserver{}
	return fixture{
		handler: httpapi.New(&httpapi.Dependencies{
			Logger:   logger,
			Observer: observer,
			Database: fakeDatabase{ping: ping},
		}),
		observer: observer,
		logs:     logs,
	}
}

func (f fixture) get(t *testing.T, path, requestID string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
	request.Header.Set("X-Request-ID", requestID)
	f.handler.ServeHTTP(recorder, request)
	return recorder
}

func TestRoutes(t *testing.T) {
	healthy := func() error { return nil }
	tests := []struct {
		name       string
		path       string
		ping       func() error
		wantStatus int
		wantRoute  string
	}{
		{"alive", "/healthz", healthy, http.StatusNoContent, "GET /healthz"},
		{"ready", "/readyz", healthy, http.StatusNoContent, "GET /readyz"},
		{"not ready", "/readyz", func() error { return errDatabaseDown }, http.StatusServiceUnavailable, "GET /readyz"},
		{"survives a panic", "/readyz", func() error { panic("boom") }, http.StatusInternalServerError, "GET /readyz"},
		{"unknown path", "/nope", healthy, http.StatusNotFound, "unmatched"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newFixture(test.ping)

			response := fixture.get(t, test.path, "")

			require.Equal(t, test.wantStatus, response.Code)
			want := []observation{{Route: test.wantRoute, Status: test.wantStatus}}
			if diff := cmp.Diff(want, fixture.observer.observations); diff != "" {
				t.Fatalf("observations (-want +got):\n%s", diff)
			}
		})
	}
}

func TestProblemHidesTheInternalError(t *testing.T) {
	fixture := newFixture(func() error { return errDatabaseDown })
	requestID := uuid.Must(uuid.NewV7()).String()

	response := fixture.get(t, "/readyz", requestID)

	require.Equal(t, "application/problem+json", response.Header().Get("Content-Type"))
	require.JSONEq(t, `{
		"title": "The service is not ready",
		"status": 503,
		"code": "unavailable",
		"request_id": "`+requestID+`"
	}`, response.Body.String())
	require.Contains(t, fixture.logs.String(), errDatabaseDown.Error())
	require.Contains(t, fixture.logs.String(), requestID)
}

func TestRequestIDReplacesAnInvalidOne(t *testing.T) {
	response := newFixture(func() error { return nil }).get(t, "/healthz", "not-a-uuid")

	requestID, err := uuid.Parse(response.Header().Get("X-Request-ID"))
	require.NoError(t, err)
	require.Equal(t, uuid.Version(7), requestID.Version())
}

// slowLedger answers only after the client is gone.
type slowLedger struct {
	httpapi.Ledger
}

func (slowLedger) Categories(ctx context.Context, _ planning.OwnerID) ([]planning.Category, error) {
	return nil, fmt.Errorf("%w: %w", ledger.ErrUnavailable, ctx.Err())
}

func TestClientThatLeftIsNotAFailure(t *testing.T) {
	logs := &bytes.Buffer{}
	observer := &fakeObserver{}
	handler := httpapi.New(&httpapi.Dependencies{
		Logger: logging.New(logs, logrus.ErrorLevel), Observer: observer, Ledger: slowLedger{},
	})
	ctx, leave := context.WithCancel(t.Context())
	leave()
	request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/goals/file", http.NoBody)
	request.Header.Set("X-Owner-ID", uuid.NewString())

	handler.ServeHTTP(httptest.NewRecorder(), request)

	require.Equal(t, []observation{{Route: "POST /goals/file", Status: 499}}, observer.observations)
	require.Empty(t, logs.String())
}
