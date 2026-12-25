package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/AF2B/fintrack-domain/calendar"

	"github.com/AF2B/fintrack-goals/internal/httpapi"
	"github.com/AF2B/fintrack-goals/internal/httpserver"
	"github.com/AF2B/fintrack-goals/internal/ledger"
	"github.com/AF2B/fintrack-goals/internal/logging"
	"github.com/AF2B/fintrack-goals/internal/postgres"
	"github.com/AF2B/fintrack-goals/internal/telemetry"
)

const (
	apiWriteTimeout = 15 * time.Second
	// adminWriteTimeout leaves room for a CPU profile, 30 s by default.
	adminWriteTimeout = 2 * time.Minute
)

func newServeCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Run the HTTP service",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			settings, err := loadConfig(command)
			if err != nil {
				return err
			}
			return serve(command.Context(), settings, command.OutOrStdout())
		},
	}
}

func serve(
	ctx context.Context,
	settings *config,
	logOutput io.Writer,
) error {
	logger := logging.New(logOutput, settings.logLevel)
	flushErrors, err := telemetry.ReportErrors(logger, telemetry.ErrorReporting{
		DSN:         settings.sentryDSN,
		Environment: settings.environment,
		Release:     buildVersion(),
	})
	if err != nil {
		return fmt.Errorf("set up error reporting: %w", err)
	}
	defer flushErrors()

	pool, err := openDatabase(ctx, settings.databaseURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer pool.Close()

	metrics := telemetry.NewMetrics()
	api := httpapi.New(&httpapi.Dependencies{
		Logger:   logger,
		Observer: metrics,
		Database: pool,
		Store:    postgres.NewStore(pool),
		Ledger:   ledger.New(settings.ledgerURL),
		Today: func() calendar.Date {
			return calendar.DateOf(time.Now().In(settings.location))
		},
	})

	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error {
		return listenAndServe(ctx, settings.listenAddress, httpserver.New(logger, api, apiWriteTimeout))
	})
	group.Go(func() error {
		return listenAndServe(ctx, settings.adminAddress, newAdminServer(logger, metrics))
	})

	if err := group.Wait(); err != nil {
		logger.WithError(err).Error("service failed")
		return err
	}
	return nil
}

func newAdminServer(logger *logrus.Logger, metrics *telemetry.Metrics) *httpserver.Server {
	return httpserver.New(logger, telemetry.NewAdminHandler(metrics), adminWriteTimeout)
}

func listenAndServe(
	ctx context.Context,
	address string,
	server *httpserver.Server,
) error {
	var listen net.ListenConfig
	listener, err := listen.Listen(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", address, err)
	}
	return server.Run(ctx, listener)
}
