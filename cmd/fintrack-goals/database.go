package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/cobra"
)

// Pool limits. The sum over every instance must stay below max_connections.
const (
	maxConnections    = 10
	maxConnectionLife = 30 * time.Minute
	maxConnectionIdle = 5 * time.Minute
	connectTimeout    = 5 * time.Second
)

// withDatabase opens the database for the duration of one command.
func withDatabase(
	command *cobra.Command,
	action func(ctx context.Context, pool *pgxpool.Pool) error,
) error {
	settings, err := loadConfig(command)
	if err != nil {
		return err
	}
	pool, err := openDatabase(command.Context(), settings.databaseURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer pool.Close()

	return action(command.Context(), pool)
}

// openDatabase builds the connection pool. It connects on first use, so the
// service starts, and reports itself as not ready, while the database is down.
//
// Parameters:
//   - ctx: ends the background work of the pool
//   - url: PostgreSQL URL; the error never shows its password
func openDatabase(ctx context.Context, url string) (*pgxpool.Pool, error) {
	settings, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse database URL: %w", err)
	}
	settings.MaxConns = maxConnections
	settings.MaxConnLifetime = maxConnectionLife
	settings.MaxConnIdleTime = maxConnectionIdle
	settings.ConnConfig.ConnectTimeout = connectTimeout

	pool, err := pgxpool.NewWithConfig(ctx, settings)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	return pool, nil
}
