// Package httpserver runs an HTTP handler with timeouts and a clean shutdown.
package httpserver

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/sirupsen/logrus"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	idleTimeout       = 60 * time.Second
	shutdownTimeout   = 20 * time.Second
	maxHeaderBytes    = 64 << 10
)

// Server is an HTTP server; build it with [New].
type Server struct {
	server *http.Server
	logger *logrus.Logger
}

// New builds a server with every timeout in place.
//
// Parameters:
//   - logger: receives the lifecycle events and the errors of the server
//   - handler: answers the requests
//   - writeTimeout: longest time a response may take
func New(
	logger *logrus.Logger,
	handler http.Handler,
	writeTimeout time.Duration,
) *Server {
	return &Server{
		server: &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: readHeaderTimeout,
			ReadTimeout:       readTimeout,
			WriteTimeout:      writeTimeout,
			IdleTimeout:       idleTimeout,
			MaxHeaderBytes:    maxHeaderBytes,
			ErrorLog:          log.New(warningWriter{logger: logger}, "", 0),
		},
		logger: logger,
	}
}

// Run serves until ctx is done, then finishes the requests in progress.
//
// Parameters:
//   - ctx: its end starts the graceful shutdown
//   - listener: accepts the connections; Run closes it
//
// It returns nil after a clean shutdown.
func (s *Server) Run(ctx context.Context, listener net.Listener) error {
	logger := s.logger.WithField("address", listener.Addr().String())
	serveErr := make(chan error, 1)
	go func() { serveErr <- s.server.Serve(listener) }()
	logger.Info("listening")

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()

	if err := s.server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down: %w", err)
	}
	return nil
}

// warningWriter turns the plain-text errors of net/http, mostly broken client
// connections, into structured warnings.
type warningWriter struct {
	logger *logrus.Logger
}

// Write logs one line of net/http.
func (w warningWriter) Write(line []byte) (int, error) {
	w.logger.WithField("detail", string(line)).Warn("http server error")
	return len(line), nil
}
