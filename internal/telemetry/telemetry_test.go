package telemetry_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/AF2B/fintrack-goals/internal/logging"
	"github.com/AF2B/fintrack-goals/internal/telemetry"
)

var errPayment = errors.New("payment refused")

func TestAdminHandlerExposesTheRequests(t *testing.T) {
	metrics := telemetry.NewMetrics()
	metrics.ObserveRequest("GET /orders/{id}", http.StatusOK, 10*time.Millisecond)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody)

	telemetry.NewAdminHandler(metrics).ServeHTTP(recorder, request)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(),
		`http_request_duration_seconds_count{route="GET /orders/{id}",status="200"} 1`)
}

func TestReportErrorsSendsTheErrorWithoutTheFields(t *testing.T) {
	reports := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err == nil {
			reports <- string(body)
		}
	}))
	defer server.Close()

	logger := logging.New(io.Discard, logrus.InfoLevel)
	flush, err := telemetry.ReportErrors(logger, telemetry.ErrorReporting{
		DSN: strings.Replace(server.URL, "http://", "http://key@", 1) + "/1",
	})
	require.NoError(t, err)

	ctx := logging.WithRequestID(t.Context(), "request-1")
	logger.WithContext(ctx).WithField("email", "ada@example.com").WithError(errPayment).Error("charge failed")
	flush()

	report := <-reports
	require.Contains(t, report, "charge failed: payment refused")
	require.Contains(t, report, "request-1")
	require.NotContains(t, report, "ada@example.com")
}

func TestReportErrorsIsOffWithoutDSN(t *testing.T) {
	logger := logging.New(io.Discard, logrus.InfoLevel)
	hooks := len(logger.Hooks[logrus.ErrorLevel])

	_, err := telemetry.ReportErrors(logger, telemetry.ErrorReporting{})

	require.NoError(t, err)
	require.Len(t, logger.Hooks[logrus.ErrorLevel], hooks)
}
