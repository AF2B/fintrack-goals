package planning_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AF2B/fintrack-domain/category"
	"github.com/AF2B/fintrack-domain/money"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

func TestBudgetStatus(t *testing.T) {
	tests := []struct {
		name         string
		limit, spent money.Cents
		want         planning.BudgetStatus
	}{
		{"without a limit", 0, 5000, planning.WithoutBudget},
		{"nothing spent", 10000, 0, planning.WithinBudget},
		{"at 85%", 10000, 8500, planning.WithinBudget},
		{"above 85%", 10000, 8501, planning.NearLimit},
		{"all of it", 10000, 10000, planning.NearLimit},
		{"one cent over", 10000, 10001, planning.OverBudget},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			views := planning.ViewBudgets(
				[]planning.Budget{{Category: category.Other, Limit: test.limit}},
				[]planning.Category{{ID: category.Other}},
				planning.Spending{category.Other: test.spent},
			)
			require.Equal(t, test.want, views[0].Status)
			require.Equal(t, test.spent, views[0].Spent)
		})
	}
}

// Nobody limits how much salary may come in.
func TestIncomeCategoriesHaveNoBudget(t *testing.T) {
	builtins := category.Builtins()
	categories := make([]planning.Category, len(builtins))
	for index, info := range builtins {
		categories[index] = planning.Category{Info: info}
	}

	for _, view := range planning.ViewBudgets(nil, categories, nil) {
		require.False(t, view.Category.Income, view.Category.Label)
	}
}

func TestRemovedCategoryIsShownOnlyWithABudget(t *testing.T) {
	kept, gone := category.Custom(uuid.New()), category.Custom(uuid.New())
	categories := []planning.Category{{ID: kept, Removed: true}, {ID: gone, Removed: true}}

	views := planning.ViewBudgets([]planning.Budget{{Category: kept, Limit: 1}}, categories, nil)

	require.Len(t, views, 1)
	require.Equal(t, kept, views[0].Category.ID)
	require.ErrorIs(t, planning.CheckCategory(kept, categories), planning.ErrInvalid)
	require.ErrorIs(t, planning.CheckCategory(category.Other, categories), planning.ErrInvalid)
	require.ErrorIs(t, planning.CheckLimit(-1), planning.ErrInvalid)
}

func TestBudgetTotalsAddUpToAllThatWasSpent(t *testing.T) {
	food, rent, trips := category.Custom(uuid.New()), category.Custom(uuid.New()), category.Custom(uuid.New())
	budgets := []planning.Budget{{Category: food, Limit: 10000}, {Category: rent, Limit: 30000}}
	spending := planning.Spending{food: 12000, trips: 500}

	require.Equal(t, planning.BudgetSummary{
		Limit: 40000, Spent: 12000, Remaining: 28000, Used: 3000, Unplanned: 500,
	}, planning.SumBudgets(budgets, spending))
	require.Equal(t, planning.BudgetSummary{Unplanned: 12500}, planning.SumBudgets(nil, spending))
	require.Zero(t, planning.SumBudgets(nil, nil))
}
