package telemetry

import (
	"fmt"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/sirupsen/logrus"

	"github.com/AF2B/fintrack-goals/internal/logging"
)

const (
	flushTimeout = 2 * time.Second
	requestIDTag = "request_id"
)

// ErrorReporting holds what Sentry needs to know about this process.
type ErrorReporting struct {
	DSN         string // empty turns the reporting off
	Environment string
	Release     string
}

// ReportErrors sends every line logged as error, or worse, to Sentry.
//
// Only the message, the error and the request ID leave the process. The other
// log fields stay out, because they may hold personal data.
//
// Parameters:
//   - logger: receives the hook
//   - reporting: destination and identity of the process
//
// The returned function waits for the pending reports: call it before exiting.
func ReportErrors(logger *logrus.Logger, reporting ErrorReporting) (func(), error) {
	if reporting.DSN == "" {
		return func() {}, nil
	}

	client, err := sentry.NewClient(sentry.ClientOptions{
		Dsn:         reporting.DSN,
		Environment: reporting.Environment,
		Release:     reporting.Release,
	})
	if err != nil {
		return nil, fmt.Errorf("create sentry client: %w", err)
	}

	hub := sentry.NewHub(client, sentry.NewScope())
	logger.AddHook(sentryHook{hub: hub})
	return func() { hub.Flush(flushTimeout) }, nil
}

type sentryHook struct {
	hub *sentry.Hub
}

// Levels makes the hook run for errors only.
func (sentryHook) Levels() []logrus.Level {
	return []logrus.Level{logrus.PanicLevel, logrus.FatalLevel, logrus.ErrorLevel}
}

// Fire queues the entry; the Sentry client sends it in the background.
func (h sentryHook) Fire(entry *logrus.Entry) error {
	hub := h.hub.Clone() // one scope per entry: goroutines log at the same time
	if entry.Context != nil {
		hub.Scope().SetTag(requestIDTag, logging.RequestID(entry.Context))
	}

	if err, ok := entry.Data[logrus.ErrorKey].(error); ok {
		hub.CaptureException(fmt.Errorf("%s: %w", entry.Message, err))
		return nil
	}
	hub.CaptureMessage(entry.Message)
	return nil
}
