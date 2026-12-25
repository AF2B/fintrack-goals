package logging_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/AF2B/fintrack-goals/internal/logging"
)

func TestLoggerAddsTheRequestID(t *testing.T) {
	var output bytes.Buffer
	logger := logging.New(&output, logrus.InfoLevel)
	ctx := logging.WithRequestID(t.Context(), "request-1")

	logger.WithContext(ctx).Info("order created")

	var line struct {
		Message   string `json:"msg"`
		RequestID string `json:"request_id"`
	}
	require.NoError(t, json.Unmarshal(output.Bytes(), &line))
	require.Equal(t, "order created", line.Message)
	require.Equal(t, "request-1", line.RequestID)
}

func TestLoggerWithoutRequestID(t *testing.T) {
	var output bytes.Buffer

	logging.New(&output, logrus.InfoLevel).Info("starting")

	require.NotContains(t, output.String(), "request_id")
}
