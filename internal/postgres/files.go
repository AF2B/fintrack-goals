package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

const (
	selectAllBudgets = `
SELECT month, category, limit_cents
FROM budgets
WHERE owner_id = $1
ORDER BY month, category`

	updateGoalByName = `
UPDATE goals
SET kind = $3, target_cents = $4, saved_cents = $5, monthly_cents = $6, deadline = $7
WHERE owner_id = $1 AND name = $2`
)

// AllBudgets returns the budgets of every month.
func (s *Store) AllBudgets(ctx context.Context, owner planning.OwnerID) ([]planning.Budget, error) {
	rows, err := s.pool.Query(ctx, selectAllBudgets, uuid.UUID(owner))
	if err != nil {
		return nil, fmt.Errorf("query budgets: %w", err)
	}
	budgets, err := pgx.CollectRows(rows, scanBudget)
	if err != nil {
		return nil, fmt.Errorf("read budgets: %w", err)
	}
	return budgets, nil
}

// Import records goals and budgets, all of them or none.
//
// Parameters:
//   - ctx: bounds the write
//   - owner: person the data belongs to
//   - goals: goals already normalized; one replaces the goal with the same name
//   - budgets: budgets; one replaces the budget of the same month and category
func (s *Store) Import(
	ctx context.Context,
	owner planning.OwnerID,
	goals []planning.Goal,
	budgets []planning.Budget,
) error {
	err := s.write(ctx, owner, func(tx pgx.Tx) error {
		for index := range goals {
			if err := importGoal(ctx, tx, owner, &goals[index]); err != nil {
				return err
			}
		}
		for _, budget := range budgets {
			if err := setBudget(ctx, tx, owner, budget); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("import: %w", err)
	}
	return nil
}

func importGoal(
	ctx context.Context,
	tx pgx.Tx,
	owner planning.OwnerID,
	goal *planning.Goal,
) error {
	updated, err := tx.Exec(ctx, updateGoalByName, goalArguments(&goal.GoalInput, uuid.UUID(owner))...)
	if err != nil || updated.RowsAffected() > 0 {
		return err
	}
	_, err = tx.Exec(ctx, insertGoal, goalArguments(&goal.GoalInput, uuid.UUID(owner), goal.CreatedOn.Time())...)
	return err
}
