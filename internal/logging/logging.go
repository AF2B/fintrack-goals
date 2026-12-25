// Package logging builds the structured logger of the program.
//
// Personal or health data never goes into a field: log the identifier only.
package logging

import (
	"context"
	"io"

	"github.com/sirupsen/logrus"
)

const requestIDField = "request_id"

type requestIDKey struct{}

// New builds a JSON logger that adds the request ID found in the context.
//
// Parameters:
//   - output: receives one JSON object per line
//   - level: least severe level that is written
func New(output io.Writer, level logrus.Level) *logrus.Logger {
	logger := logrus.New()
	logger.SetOutput(output)
	logger.SetLevel(level)
	logger.SetFormatter(&logrus.JSONFormatter{})
	logger.AddHook(requestIDHook{})
	return logger
}

// WithRequestID returns a context whose log lines carry the request ID.
//
// Parameters:
//   - ctx: parent context
//   - requestID: identifier shared by every log line of one request
func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, requestID)
}

// RequestID returns the request ID of the context, or "" when there is none.
func RequestID(ctx context.Context) string {
	requestID, ok := ctx.Value(requestIDKey{}).(string)
	if !ok {
		return ""
	}
	return requestID
}

type requestIDHook struct{}

// Levels makes the hook run for every level.
func (requestIDHook) Levels() []logrus.Level {
	return logrus.AllLevels
}

// Fire copies the request ID from the context of the entry to its fields.
func (requestIDHook) Fire(entry *logrus.Entry) error {
	if entry.Context == nil {
		return nil
	}
	if requestID := RequestID(entry.Context); requestID != "" {
		entry.Data[requestIDField] = requestID
	}
	return nil
}
