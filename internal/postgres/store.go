package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

// lockOwner makes the writes of one owner run one at a time, until the end of
// the transaction. Rules that read before writing need no other lock.
const lockOwner = `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`

// Store keeps the data of the ledger; build it with [NewStore].
type Store struct {
	pool *pgxpool.Pool
}

// NewStore builds a store on an open pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// write runs an action in a transaction that is alone for its owner.
func (s *Store) write(
	ctx context.Context,
	owner planning.OwnerID,
	action func(tx pgx.Tx) error,
) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockOwner, uuid.UUID(owner)); err != nil {
			return fmt.Errorf("lock owner: %w", err)
		}
		return action(tx)
	})
}

// notFound translates the absence of a row.
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return planning.ErrNotFound
	}
	return err
}
