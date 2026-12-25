package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AF2B/fintrack-domain/calendar"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

const selectContributions = `
SELECT id, goal_id, amount_cents, made_on
FROM contributions
WHERE owner_id = $1
ORDER BY made_on, id`

// deleteOwner removes everything an owner has. Contributions go with the goals.
var deleteOwner = [...]string{
	`DELETE FROM goals WHERE owner_id = $1`,
	`DELETE FROM budgets WHERE owner_id = $1`,
}

// Columns of each table, in the order a restore writes them.
var (
	goalRestore = strings.Fields(
		`owner_id id created_on name kind target_cents saved_cents monthly_cents deadline`)
	contributionRestore = strings.Fields(`owner_id goal_id id amount_cents made_on`)
	budgetRestore       = strings.Fields(`owner_id month category limit_cents`)
)

// errDryRun undoes a restore that was only a test.
var errDryRun = errors.New("dry run")

// Backup returns everything the owner has, as of a single instant.
func (s *Store) Backup(ctx context.Context, owner planning.OwnerID) (*planning.Backup, error) {
	backup := &planning.Backup{}
	snapshot := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, snapshot, func(tx pgx.Tx) (err error) {
		if backup.Goals, err = collect(ctx, tx, selectGoals, owner, scanGoal); err != nil {
			return err
		}
		if backup.Contributions, err = collect(ctx, tx, selectContributions, owner, scanContribution); err != nil {
			return err
		}
		backup.Budgets, err = collect(ctx, tx, selectAllBudgets, owner, scanBudget)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read backup: %w", err)
	}
	return backup, nil
}

// Restore replaces everything the owner has.
//
// Parameters:
//   - ctx: bounds the write
//   - owner: person the backup belongs to
//   - backup: content, already validated
//   - dryRun: checks that the restore works and changes nothing
//
// The error is a [planning.FieldError] when the database refuses the content.
func (s *Store) Restore(
	ctx context.Context,
	owner planning.OwnerID,
	backup *planning.Backup,
	dryRun bool,
) error {
	err := s.write(ctx, owner, func(tx pgx.Tx) error {
		for _, statement := range deleteOwner {
			if _, err := tx.Exec(ctx, statement, uuid.UUID(owner)); err != nil {
				return err
			}
		}
		if err := restoreAll(ctx, tx, owner, backup); err != nil {
			return err
		}
		if dryRun {
			return errDryRun
		}
		return nil
	})
	if err != nil && !errors.Is(err, errDryRun) {
		return fmt.Errorf("restore backup: %w", refused(err))
	}
	return nil
}

func restoreAll(
	ctx context.Context,
	tx pgx.Tx,
	owner planning.OwnerID,
	backup *planning.Backup,
) error {
	id := uuid.UUID(owner)
	err := restore(ctx, tx, "goals", goalRestore, backup.Goals,
		func(item *planning.Goal) []any {
			return goalArguments(&item.GoalInput, id, item.ID, item.CreatedOn.Time())
		})
	if err != nil {
		return err
	}
	err = restore(ctx, tx, "contributions", contributionRestore, backup.Contributions,
		func(item *planning.Contribution) []any {
			return []any{id, item.GoalID, item.ID, int64(item.Amount), item.Date.Time()}
		})
	if err != nil {
		return err
	}
	return restore(ctx, tx, "budgets", budgetRestore, backup.Budgets,
		func(item *planning.Budget) []any {
			return []any{id, item.Month.Day(1).Time(), item.Category.String(), int64(item.Limit)}
		})
}

func scanContribution(row pgx.CollectableRow) (planning.Contribution, error) {
	var (
		stored planning.Contribution
		madeOn time.Time
	)
	err := row.Scan(&stored.ID, &stored.GoalID, &stored.Amount, &madeOn)
	stored.Date = calendar.DateOf(madeOn)
	return stored, err
}

// restore copies items into a table.
func restore[T any](
	ctx context.Context,
	tx pgx.Tx,
	table string,
	columns []string,
	items []T,
	values func(item *T) []any,
) error {
	_, err := tx.CopyFrom(ctx, pgx.Identifier{table}, columns,
		pgx.CopyFromSlice(len(items), func(index int) ([]any, error) {
			return values(&items[index]), nil
		}))
	if err != nil {
		return fmt.Errorf("restore %s: %w", table, err)
	}
	return nil
}

func collect[T any](
	ctx context.Context,
	tx pgx.Tx,
	query string,
	owner planning.OwnerID,
	scan pgx.RowToFunc[T],
) ([]T, error) {
	rows, err := tx.Query(ctx, query, uuid.UUID(owner))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

// refused translates the violation of a rule of the database.
func refused(err error) error {
	if violation, isDatabase := errors.AsType[*pgconn.PgError](err); isDatabase &&
		pgerrcode.IsIntegrityConstraintViolation(violation.Code) {
		return &planning.FieldError{Field: violation.TableName}
	}
	return err
}
