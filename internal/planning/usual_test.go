package planning_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AF2B/fintrack-domain/category"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

func TestUsualSpendingIsTheAverageOfTheMonthsInUse(t *testing.T) {
	trips := category.Custom(uuid.New())
	months := []planning.Spending{{category.Other: 1000}, {}, {category.Other: 2001, trips: 500}}

	usual := planning.NewUsual(months)

	require.Equal(t, 2, usual.Months, "the empty month does not count")
	require.ElementsMatch(t, []planning.UsualSpending{
		{Category: category.Other, Average: 1500}, {Category: trips, Average: 250},
	}, usual.Categories)
	for range 20 {
		require.Equal(t, usual, planning.NewUsual(months), "the order never changes")
	}
}

func TestUsualSpendingWithoutAnyMonth(t *testing.T) {
	require.Equal(t, planning.Usual{Categories: []planning.UsualSpending{}}, planning.NewUsual(nil))
}
