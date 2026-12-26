package planning_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/money"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

const currentMonth = "2026-04"

func TestKindRoundTrip(t *testing.T) {
	for kind := planning.Reserve; kind <= planning.Investment; kind++ {
		parsed, err := planning.ParseKind(kind.String())
		require.NoError(t, err)
		require.Equal(t, kind, parsed)
	}
	_, err := planning.ParseKind("x")
	require.ErrorIs(t, err, planning.ErrUnknownKind)
}

func TestGoalStatus(t *testing.T) {
	tests := []struct {
		name     string
		saved    money.Cents
		monthly  money.Cents
		deadline string
		want     planning.GoalStatus
	}{
		{"completed", 100000, 0, "2026-01", planning.Completed},
		{"without deadline", 0, 100, "", planning.InProgress},
		{"after the deadline month", 0, 100000, "2026-03", planning.Overdue},
		{"in the deadline month", 0, 0, "2026-04", planning.NeedsAttention},
		{"in the deadline month, with enough", 0, 100000, "2026-04", planning.NeedsAttention},
		{"in the deadline month, one cent short", 0, 99999, "2026-04", planning.AtRisk},
		{"in the month before, with enough", 0, 100000, "2026-05", planning.NeedsAttention},
		{"too slow", 0, 1000, "2026-12", planning.AtRisk},
		{"close and in time", 0, 50000, "2026-06", planning.NeedsAttention},
		{"far and in time", 0, 50000, "2026-12", planning.InProgress},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := goal(t, 100000, test.saved, test.monthly, test.deadline)
			view := planning.ViewGoals([]planning.Goal{{GoalInput: *input}}, month(t, currentMonth))
			require.Equal(t, test.want, view.Goals[0].Status)
		})
	}
}

func TestGoalProjection(t *testing.T) {
	input := goal(t, 100000, 25000, 20000, "2026-07")

	view := planning.ViewGoals([]planning.Goal{{GoalInput: *input}}, month(t, currentMonth))

	got := view.Goals[0]
	require.Equal(t, money.Cents(75000), got.Remaining)
	require.Equal(t, money.BasisPoints(2500), got.Progress)
	require.Equal(t, 3, *got.MonthsLeft)
	require.Equal(t, "2026-08", got.ProjectedMonth.String())
	require.Equal(t, money.Cents(25000), got.RequiredMonthly)
	require.Equal(t, planning.GoalsSummary{
		Count: 1, AtRisk: 1, Target: 100000, Saved: 25000, Remaining: 75000, Monthly: 20000, Progress: 2500,
	}, view.Summary)
}

// A goal that still completes in time must not show a projection after its deadline.
func TestTheDeadlineMonthTakesItsOwnPayment(t *testing.T) {
	for _, test := range []struct {
		monthly money.Cents
		want    string
	}{{100000, "2026-04"}, {150000, "2026-04"}, {99999, "2026-06"}} {
		input := goal(t, 100000, 0, test.monthly, currentMonth)
		view := planning.ViewGoals([]planning.Goal{{GoalInput: *input}}, month(t, currentMonth))
		require.Equal(t, test.want, view.Goals[0].ProjectedMonth.String(), "%d", test.monthly)
	}
}

// The pages write one decimal: 99,96% would be read as 100%, with money still missing.
func TestOnlyACompletedGoalReachesTheWhole(t *testing.T) {
	progress := func(saved money.Cents) (single, all money.BasisPoints) {
		input := goal(t, 1_000_000, saved, 0, "")
		view := planning.ViewGoals([]planning.Goal{{GoalInput: *input}}, month(t, currentMonth))
		return view.Goals[0].Progress, view.Summary.Progress
	}
	for _, test := range []struct {
		saved money.Cents
		want  money.BasisPoints
	}{{1_000_000, 10_000}, {999_960, 9_990}, {999_600, 9_990}, {998_000, 9_980}, {0, 0}} {
		single, all := progress(test.saved)
		require.Equal(t, test.want, single, "%d", test.saved)
		require.Equal(t, test.want, all, "%d", test.saved)
	}
}

func TestProjectionBeyondReasonIsAbsent(t *testing.T) {
	input := goal(t, money.MaxAmount, 0, 1, "2026-07")

	view := planning.ViewGoals([]planning.Goal{{GoalInput: *input}}, month(t, currentMonth))

	require.Nil(t, view.Goals[0].ProjectedMonth)
	require.Equal(t, planning.AtRisk, view.Goals[0].Status)
}

func TestNormalizedReportsEveryInvalidField(t *testing.T) {
	_, err := (&planning.GoalInput{Name: " ", Saved: -1, Monthly: -1}).Normalized()

	require.ErrorIs(t, err, planning.ErrInvalid)
	for _, field := range []string{"name", "kind", "target_cents", "saved_cents", "monthly_cents"} {
		require.ErrorContains(t, err, field)
	}
}

func TestCheckPlan(t *testing.T) {
	current := month(t, currentMonth)
	late := goal(t, 100000, 0, 1000, "2026-01")

	require.ErrorContains(t, late.CheckPlan(current, nil), "deadline")
	require.NoError(t, late.CheckPlan(current, late), "a late goal can still be renamed")
	require.NoError(t, goal(t, 100000, 0, 1000, "").CheckPlan(current, late))
	require.ErrorContains(t, late.CheckPlan(current, goal(t, 100000, 0, 1000, "")), "deadline")
	require.NoError(t, goal(t, 100000, 0, 33334, "2026-07").CheckPlan(current, nil))
	require.ErrorContains(t, goal(t, 100000, 0, 33335, "2026-07").CheckPlan(current, nil), "monthly_cents")
}

func FuzzContributionsNeverPassTheTarget(f *testing.F) {
	f.Add(uint32(1000), uint32(300), uint32(900))
	f.Fuzz(func(t *testing.T, target, saved, amount uint32) {
		if target == 0 || saved > target {
			return
		}
		input := goal(t, money.Cents(target), money.Cents(saved), 0, "")
		accepted, err := input.Contribute(money.Cents(amount))
		if err != nil {
			require.True(t, amount == 0 || saved == target)
			return
		}
		require.Positive(t, accepted)
		require.LessOrEqual(t, accepted, money.Cents(amount))
		require.LessOrEqual(t, input.Saved+accepted, input.Target)
	})
}

func FuzzRequiredMonthlyReachesTheTarget(f *testing.F) {
	f.Add(uint32(100000), uint8(3))
	f.Fuzz(func(t *testing.T, target uint32, months uint8) {
		if target == 0 || months == 0 {
			return
		}
		deadline := month(t, currentMonth).AddMonths(int(months))
		input := goal(t, money.Cents(target), 0, 0, deadline.String())
		view := planning.ViewGoals([]planning.Goal{{GoalInput: *input}}, month(t, currentMonth))

		required := view.Goals[0].RequiredMonthly
		require.GreaterOrEqual(t, required*money.Cents(months), money.Cents(target))
		require.Less(t, (required-1)*money.Cents(months), money.Cents(target))
	})
}

func goal(
	t *testing.T,
	target, saved, monthly money.Cents,
	deadline string,
) *planning.GoalInput {
	t.Helper()
	input := &planning.GoalInput{
		Name: "Viagem", Kind: planning.Purchase, Target: target, Saved: saved, Monthly: monthly,
	}
	if deadline != "" {
		parsed := month(t, deadline)
		input.Deadline = &parsed
	}
	return input
}

func month(t *testing.T, text string) calendar.Month {
	t.Helper()
	parsed, err := calendar.ParseMonth(text)
	require.NoError(t, err)
	return parsed
}

func TestACompletedGoalAsksForNoMoreMoney(t *testing.T) {
	current, err := calendar.ParseMonth("2026-04")
	require.NoError(t, err)
	goals := []planning.Goal{
		{Target: 1000, Saved: 1000, Monthly: 300},
		{Target: 1000, Saved: 400, Monthly: 50},
	}

	summary := planning.ViewGoals(goals, current).Summary

	require.EqualValues(t, 50, summary.Monthly)
	require.EqualValues(t, 600, summary.Remaining)
	require.Equal(t, 1, summary.Completed)
}
