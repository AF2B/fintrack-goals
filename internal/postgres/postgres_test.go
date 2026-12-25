package postgres_test

import (
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/AF2B/fintrack-goals/internal/postgres"
)

const testDatabaseKey = "TEST_DATABASE_URL"

func TestMigrateIsIdempotent(t *testing.T) {
	pool := openTestDatabase(t)

	require.NoError(t, postgres.Migrate(pool))
	require.NoError(t, postgres.Migrate(pool))
}

// openTestDatabase skips the test without a database: `make test-integration`
// starts one, and `make ci` always runs it.
func openTestDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv(testDatabaseKey)
	if url == "" {
		t.Skipf("%s is not set: run make test-integration", testDatabaseKey)
	}
	pool, err := pgxpool.New(t.Context(), url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}
