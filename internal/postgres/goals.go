package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AF2B/fintrack-domain/calendar"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

const (
	goalColumns = `id, name, kind, target_cents, saved_cents, monthly_cents, deadline, created_on`

	selectGoals = `
SELECT ` + goalColumns + `
FROM goals
WHERE owner_id = $1
ORDER BY created_on, id`

	selectGoal = `SELECT ` + goalColumns + ` FROM goals WHERE owner_id = $1 AND id = $2`

	selectRequested = `SELECT ` + goalColumns + ` FROM goals WHERE owner_id = $1 AND request_id = $2`

	nameRequest = `UPDATE goals SET request_id = $3 WHERE owner_id = $1 AND id = $2`

	insertGoal = `
INSERT INTO goals (owner_id, created_on, name, kind, target_cents, saved_cents, monthly_cents, deadline)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id`

	updateGoal = `
UPDATE goals
SET name = $3, kind = $4, target_cents = $5, saved_cents = $6, monthly_cents = $7, deadline = $8
WHERE owner_id = $1 AND id = $2`

	deleteGoal = `DELETE FROM goals WHERE owner_id = $1 AND id = $2 RETURNING id`

	insertContribution = `
INSERT INTO contributions (owner_id, goal_id, id, amount_cents, made_on)
VALUES ($1, $2, $3, $4, $5)`

	contributionExists = `
SELECT EXISTS (SELECT 1 FROM contributions WHERE owner_id = $1 AND goal_id = $2 AND id = $3)`

	goalExists = `SELECT id FROM goals WHERE owner_id = $1 AND id = $2`

	selectGoalContributions = `
SELECT id, goal_id, amount_cents, made_on
FROM contributions
WHERE owner_id = $1 AND goal_id = $2
ORDER BY made_on DESC, id`

	deleteContribution = `
DELETE FROM contributions WHERE owner_id = $1 AND goal_id = $2 AND id = $3
RETURNING amount_cents`

	// takeBack stops at zero: a person may have lowered the saved amount by hand.
	takeBack = `
UPDATE goals SET saved_cents = greatest(saved_cents - $3, 0) WHERE owner_id = $1 AND id = $2`

	saveMore = `UPDATE goals SET saved_cents = saved_cents + $3 WHERE owner_id = $1 AND id = $2`
)

// Goals returns every goal of the owner, the oldest first.
func (s *Store) Goals(ctx context.Context, owner planning.OwnerID) ([]planning.Goal, error) {
	rows, err := s.pool.Query(ctx, selectGoals, uuid.UUID(owner))
	if err != nil {
		return nil, fmt.Errorf("query goals: %w", err)
	}
	goals, err := pgx.CollectRows(rows, scanGoal)
	if err != nil {
		return nil, fmt.Errorf("read goals: %w", err)
	}
	return goals, nil
}

// CreateGoal records a goal that starts today, and returns it. A repeated request
// returns what the first one recorded.
//
// Parameters:
//   - ctx: bounds the write
//   - owner: person the goal belongs to
//   - requestID: names the request, or nil when the client cannot repeat it
//   - input: content, already normalized
//   - today: first day of the goal
//
// The error is [planning.ErrAlreadySent] when the first request had another
// content, and matches [planning.ErrInvalid] when the plan is not possible.
func (s *Store) CreateGoal(
	ctx context.Context,
	owner planning.OwnerID,
	requestID *uuid.UUID,
	input *planning.GoalInput,
	today calendar.Date,
) (planning.Goal, error) {
	if err := input.CheckPlan(today.Month(), nil); err != nil {
		return planning.Goal{}, err
	}
	created := planning.Goal{GoalInput: *input, CreatedOn: today}
	err := s.write(ctx, owner, func(tx pgx.Tx) error {
		recorded, err := recordedBefore(ctx, tx, owner, requestID)
		if err != nil {
			return err
		}
		if recorded != nil {
			created = *recorded
			return recorded.CheckRepeated(input)
		}
		err = tx.QueryRow(ctx, insertGoal, goalArguments(input, uuid.UUID(owner), today.Time())...).Scan(&created.ID)
		if err != nil || requestID == nil {
			return err
		}
		_, err = tx.Exec(ctx, nameRequest, uuid.UUID(owner), created.ID, *requestID)
		return err
	})
	if err != nil {
		return planning.Goal{}, fmt.Errorf("create goal: %w", err)
	}
	return created, nil
}

// UpdateGoal replaces the content of a goal.
//
// Parameters:
//   - ctx: bounds the write
//   - owner: person the goal belongs to
//   - id: goal to change
//   - edit: new content, already normalized
//   - today: decides whether a new deadline is past
//
// The error is [planning.ErrNotFound] when the owner has no such goal,
// [planning.ErrGoalChanged] when the edit would undo a contribution, and matches
// [planning.ErrInvalid] when the new plan is not possible.
func (s *Store) UpdateGoal(
	ctx context.Context,
	owner planning.OwnerID,
	id uuid.UUID,
	edit *planning.GoalEdit,
	today calendar.Date,
) error {
	err := s.changeGoal(ctx, owner, id, func(tx pgx.Tx, previous *planning.Goal) error {
		if err := edit.Check(today.Month(), &previous.GoalInput); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, updateGoal, goalArguments(&edit.GoalInput, uuid.UUID(owner), id)...)
		return err
	})
	if err != nil {
		return fmt.Errorf("update goal: %w", err)
	}
	return nil
}

// DeleteGoal removes a goal with its contributions.
func (s *Store) DeleteGoal(
	ctx context.Context,
	owner planning.OwnerID,
	id uuid.UUID,
) error {
	err := s.write(ctx, owner, func(tx pgx.Tx) error {
		return notFound(tx.QueryRow(ctx, deleteGoal, uuid.UUID(owner), id).Scan(&id))
	})
	if err != nil {
		return fmt.Errorf("delete goal: %w", err)
	}
	return nil
}

// Contribute adds to a goal what it still takes of the amount.
func (s *Store) Contribute(
	ctx context.Context,
	owner planning.OwnerID,
	contribution planning.Contribution,
) error {
	err := s.changeGoal(ctx, owner, contribution.GoalID, func(tx pgx.Tx, goal *planning.Goal) error {
		var repeated bool
		err := tx.QueryRow(ctx, contributionExists, uuid.UUID(owner), goal.ID, contribution.ID).Scan(&repeated)
		if err != nil || repeated {
			return err
		}
		accepted, err := goal.Contribute(contribution.Amount)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, insertContribution,
			uuid.UUID(owner), goal.ID, contribution.ID, int64(accepted), contribution.Date.Time())
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, saveMore, uuid.UUID(owner), goal.ID, int64(accepted))
		return err
	})
	if err != nil {
		return fmt.Errorf("contribute: %w", err)
	}
	return nil
}

// Contributions returns the money put in a goal, the latest first. The error is
// [planning.ErrNotFound] when the owner has no such goal.
func (s *Store) Contributions(
	ctx context.Context,
	owner planning.OwnerID,
	goalID uuid.UUID,
) ([]planning.Contribution, error) {
	if err := s.pool.QueryRow(ctx, goalExists, uuid.UUID(owner), goalID).Scan(&goalID); err != nil {
		return nil, fmt.Errorf("look for goal: %w", notFound(err))
	}
	rows, err := s.pool.Query(ctx, selectGoalContributions, uuid.UUID(owner), goalID)
	if err != nil {
		return nil, fmt.Errorf("query contributions: %w", err)
	}
	contributions, err := pgx.CollectRows(rows, scanContribution)
	if err != nil {
		return nil, fmt.Errorf("read contributions: %w", err)
	}
	return contributions, nil
}

// DeleteContribution removes a contribution, and its money from the goal.
//
// Parameters:
//   - ctx: bounds the write
//   - owner: person the goal belongs to
//   - goalID: goal that has the contribution
//   - id: contribution to remove
//
// The error is [planning.ErrNotFound] when the goal has no such contribution.
func (s *Store) DeleteContribution(
	ctx context.Context,
	owner planning.OwnerID,
	goalID uuid.UUID,
	id uuid.UUID,
) error {
	err := s.changeGoal(ctx, owner, goalID, func(tx pgx.Tx, _ *planning.Goal) error {
		var amount int64
		err := tx.QueryRow(ctx, deleteContribution, uuid.UUID(owner), goalID, id).Scan(&amount)
		if err != nil {
			return notFound(err)
		}
		_, err = tx.Exec(ctx, takeBack, uuid.UUID(owner), goalID, amount)
		return err
	})
	if err != nil {
		return fmt.Errorf("delete contribution: %w", err)
	}
	return nil
}

// recordedBefore returns the goal that an earlier request with the same ID
// recorded, or nil when this is the first.
func recordedBefore(
	ctx context.Context,
	tx pgx.Tx,
	owner planning.OwnerID,
	requestID *uuid.UUID,
) (*planning.Goal, error) {
	if requestID == nil {
		return nil, nil //nolint:nilnil // nothing was recorded, and nothing failed
	}
	rows, err := tx.Query(ctx, selectRequested, uuid.UUID(owner), *requestID)
	if err != nil {
		return nil, fmt.Errorf("query repeated request: %w", err)
	}
	goal, err := pgx.CollectExactlyOneRow(rows, scanGoal)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // nothing was recorded, and nothing failed
	}
	if err != nil {
		return nil, fmt.Errorf("read repeated request: %w", err)
	}
	return &goal, nil
}

// changeGoal reads a goal and changes it in the same transaction.
func (s *Store) changeGoal(
	ctx context.Context,
	owner planning.OwnerID,
	id uuid.UUID,
	change func(tx pgx.Tx, goal *planning.Goal) error,
) error {
	return s.write(ctx, owner, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, selectGoal, uuid.UUID(owner), id)
		if err != nil {
			return err
		}
		goal, err := pgx.CollectExactlyOneRow(rows, scanGoal)
		if err != nil {
			return notFound(err)
		}
		return change(tx, &goal)
	})
}

// goalArguments appends the columns of a goal to the keys of a statement.
func goalArguments(input *planning.GoalInput, keys ...any) []any {
	return append(keys,
		input.Name,
		input.Kind.String(),
		int64(input.Target),
		int64(input.Saved),
		int64(input.Monthly),
		firstDay(input.Deadline),
	)
}

func scanGoal(row pgx.CollectableRow) (planning.Goal, error) {
	var (
		stored    planning.Goal
		kindCode  string
		deadline  *time.Time
		createdOn time.Time
	)
	err := row.Scan(
		&stored.ID, &stored.Name, &kindCode, &stored.Target,
		&stored.Saved, &stored.Monthly, &deadline, &createdOn,
	)
	if err != nil {
		return planning.Goal{}, err
	}
	if stored.Kind, err = planning.ParseKind(kindCode); err != nil {
		return planning.Goal{}, err
	}
	if deadline != nil {
		month := calendar.MonthOf(*deadline)
		stored.Deadline = &month
	}
	stored.CreatedOn = calendar.DateOf(createdOn)
	return stored, nil
}

// firstDay is how a month is stored; nil stays nil.
func firstDay(month *calendar.Month) *time.Time {
	if month == nil {
		return nil
	}
	first := month.Day(1).Time()
	return &first
}
