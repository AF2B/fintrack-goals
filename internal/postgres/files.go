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
//   - goals: goals already normalized; one replaces the goal with the same name,
//     and goals that share a name replace each other in order, the oldest first
//   - budgets: budgets; one replaces the budget of the same month and category
func (s *Store) Import(
	ctx context.Context,
	owner planning.OwnerID,
	goals []planning.Goal,
	budgets []planning.Budget,
) error {
	err := s.write(ctx, owner, func(tx pgx.Tx) error {
		if err := importGoals(ctx, tx, owner, goals); err != nil {
			return err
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

func importGoals(
	ctx context.Context,
	tx pgx.Tx,
	owner planning.OwnerID,
	goals []planning.Goal,
) error {
	stored, err := goalsByName(ctx, tx, owner)
	if err != nil {
		return err
	}
	for index := range goals {
		goal := &goals[index]
		statement, arguments := insertGoal, goalArguments(&goal.GoalInput, uuid.UUID(owner), goal.CreatedOn.Time())
		if sameName := stored[goal.Name]; len(sameName) > 0 {
			statement, arguments = updateGoal, goalArguments(&goal.GoalInput, uuid.UUID(owner), sameName[0])
			stored[goal.Name] = sameName[1:] // each goal is replaced once
		}
		if _, err := tx.Exec(ctx, statement, arguments...); err != nil {
			return err
		}
	}
	return nil
}

// goalsByName returns the goals of the owner under each name, the oldest first.
func goalsByName(ctx context.Context, tx pgx.Tx, owner planning.OwnerID) (map[string][]uuid.UUID, error) {
	rows, err := tx.Query(ctx, selectGoals, uuid.UUID(owner))
	if err != nil {
		return nil, err
	}
	goals, err := pgx.CollectRows(rows, scanGoal)
	if err != nil {
		return nil, err
	}
	byName := make(map[string][]uuid.UUID, len(goals))
	for index := range goals {
		byName[goals[index].Name] = append(byName[goals[index].Name], goals[index].ID)
	}
	return byName, nil
}
