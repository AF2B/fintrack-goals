package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/cobra"

	"github.com/AF2B/fintrack-goals/internal/postgres"
)

func newMigrateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "migrate",
		Short: "Apply every pending database migration",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return withDatabase(command, func(_ context.Context, pool *pgxpool.Pool) error {
				if err := postgres.Migrate(pool); err != nil {
					return fmt.Errorf("migrate: %w", err)
				}
				return nil
			})
		},
	}
}
