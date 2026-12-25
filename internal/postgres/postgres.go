// Package postgres implements the storage of the service on PostgreSQL.
package postgres

import (
	"embed"
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	migratepgx "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

const (
	migrationDirectory = "migrations"
	migrationDatabase  = "pgx5"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrate applies every pending migration. Running it again changes nothing,
// and a database lock keeps two instances from migrating at the same time.
func Migrate(pool *pgxpool.Pool) (err error) {
	source, err := iofs.New(migrations, migrationDirectory)
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	driver, err := migratepgx.WithInstance(stdlib.OpenDBFromPool(pool), &migratepgx.Config{})
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	migrator, err := migrate.NewWithInstance("iofs", source, migrationDatabase, driver)
	if err != nil {
		return fmt.Errorf("prepare migrations: %w", err)
	}
	defer func() {
		sourceErr, databaseErr := migrator.Close()
		err = errors.Join(err, sourceErr, databaseErr)
	}()

	if err := migrator.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}
