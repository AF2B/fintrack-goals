package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/category"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

const (
	selectBudgets = `
SELECT month, category, limit_cents
FROM budgets
WHERE owner_id = $1 AND month = $2
ORDER BY category`

	upsertBudget = `
INSERT INTO budgets (owner_id, month, category, limit_cents)
VALUES ($1, $2, $3, $4)
ON CONFLICT (owner_id, month, category) DO UPDATE SET limit_cents = excluded.limit_cents`

	// copyBudgets never changes a limit that the month already has.
	copyBudgets = `
INSERT INTO budgets (owner_id, month, category, limit_cents)
SELECT owner_id, $2, category, limit_cents
FROM budgets
WHERE owner_id = $1 AND category = ANY($3)
  AND month = (SELECT max(month) FROM budgets WHERE owner_id = $1 AND month < $2)
ON CONFLICT (owner_id, month, category) DO NOTHING`

	deleteBudget = `DELETE FROM budgets WHERE owner_id = $1 AND month = $2 AND category = $3`
)

// Budgets returns the budgets of a month.
func (s *Store) Budgets(
	ctx context.Context,
	owner planning.OwnerID,
	month calendar.Month,
) ([]planning.Budget, error) {
	rows, err := s.pool.Query(ctx, selectBudgets, uuid.UUID(owner), month.Day(1).Time())
	if err != nil {
		return nil, fmt.Errorf("query budgets: %w", err)
	}
	budgets, err := pgx.CollectRows(rows, scanBudget)
	if err != nil {
		return nil, fmt.Errorf("read budgets: %w", err)
	}
	return budgets, nil
}

// SetBudget records a budget. A limit of zero removes it.
func (s *Store) SetBudget(
	ctx context.Context,
	owner planning.OwnerID,
	budget planning.Budget,
) error {
	err := s.write(ctx, owner, func(tx pgx.Tx) error {
		return setBudget(ctx, tx, owner, budget)
	})
	if err != nil {
		return fmt.Errorf("set budget: %w", err)
	}
	return nil
}

// CopyBudgets gives a month the limits of the last month before it that has any. A
// limit that the month already has stays as it is.
//
// Parameters:
//   - ctx: bounds the write
//   - owner: person the budgets belong to
//   - month: month that receives the limits
//   - categories: categories that may still have a budget
//
// The error is [planning.ErrNothingToCopy] when there is no new limit.
func (s *Store) CopyBudgets(
	ctx context.Context,
	owner planning.OwnerID,
	month calendar.Month,
	categories []category.ID,
) error {
	codes := make([]string, len(categories))
	for index, id := range categories {
		codes[index] = id.String()
	}
	err := s.write(ctx, owner, func(tx pgx.Tx) error {
		copied, err := tx.Exec(ctx, copyBudgets, uuid.UUID(owner), month.Day(1).Time(), codes)
		if err == nil && copied.RowsAffected() == 0 {
			return planning.ErrNothingToCopy
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("copy budgets: %w", err)
	}
	return nil
}

func setBudget(
	ctx context.Context,
	tx pgx.Tx,
	owner planning.OwnerID,
	budget planning.Budget,
) error {
	first := budget.Month.Day(1).Time()
	if budget.Limit == 0 {
		_, err := tx.Exec(ctx, deleteBudget, uuid.UUID(owner), first, budget.Category.String())
		return err
	}
	_, err := tx.Exec(ctx, upsertBudget, uuid.UUID(owner), first, budget.Category.String(), int64(budget.Limit))
	return err
}

func scanBudget(row pgx.CollectableRow) (planning.Budget, error) {
	var (
		stored       planning.Budget
		month        time.Time
		categoryCode string
	)
	if err := row.Scan(&month, &categoryCode, &stored.Limit); err != nil {
		return planning.Budget{}, err
	}
	id, err := category.Parse(categoryCode)
	if err != nil {
		return planning.Budget{}, err
	}
	stored.Month, stored.Category = calendar.MonthOf(month), id
	return stored, nil
}
