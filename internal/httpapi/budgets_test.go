package httpapi_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/category"

	"github.com/AF2B/fintrack-goals/internal/ledger"
	"github.com/AF2B/fintrack-goals/internal/planning"
)

// brokenMonth is the month whose spending the fake ledger cannot tell.
const brokenMonth = "2026-12"

// fakeLedger has the built-in categories and spends 9000 in one of them.
type fakeLedger struct{}

func (fakeLedger) Categories(context.Context, planning.OwnerID) ([]planning.Category, error) {
	builtins := category.Builtins()
	categories := make([]planning.Category, len(builtins))
	for index, builtin := range builtins {
		categories[index].Info = builtin
	}
	return categories, nil
}

func (fakeLedger) Spending(_ context.Context, _ planning.OwnerID, month calendar.Month) (planning.Spending, error) {
	if month.String() == brokenMonth || month.Year() < calendar.MinYear {
		return nil, ledger.ErrUnavailable
	}
	return planning.Spending{category.Other: 9000}, nil
}

type budgetBody struct {
	Category struct{ ID string }
	Limit    int `json:"limit_cents"`
	Spent    int `json:"spent_cents"`
	Status   string
}

// budget returns the one budget these tests change.
func (p person) budget(month string) budgetBody {
	p.t.Helper()
	body := read[struct{ Budgets []budgetBody }](p.t, p.call(http.MethodGet, "/budgets/"+month, nil, http.StatusOK))
	require.NotEmpty(p.t, body.Budgets)
	for _, budget := range body.Budgets {
		if budget.Category.ID == category.Other.String() {
			return budget
		}
	}
	require.Fail(p.t, "category not listed")
	return budgetBody{}
}

func TestBudgetLifeCycle(t *testing.T) {
	person := newPerson(t)
	const path = "/budgets/2026-04/outro"
	require.Equal(t, "none", person.budget("2026-04").Status)

	person.call(http.MethodPut, path, object{"limit_cents": 10000}, http.StatusNoContent)
	require.Equal(t, "warning", person.budget("2026-04").Status)
	person.call(http.MethodPut, path, object{"limit_cents": 5000}, http.StatusNoContent)
	require.Equal(t, "over", person.budget("2026-04").Status)
	require.Equal(t, "none", person.budget("2026-05").Status)
	require.Zero(t, person.another().budget("2026-04").Limit)

	person.call(http.MethodPut, path, object{"limit_cents": 0}, http.StatusNoContent)
	require.Equal(t, "none", person.budget("2026-04").Status)
}

func TestBudgetsAreCopiedFromTheLastMonthThatHasAny(t *testing.T) {
	person := newPerson(t)
	set := func(path string, limit int) {
		person.call(http.MethodPut, "/budgets/"+path, object{"limit_cents": limit}, http.StatusNoContent)
	}
	refused := func(month string) {
		body := read[struct{ Code string }](t, person.call(
			http.MethodPost, "/budgets/"+month+"/copy", nil, http.StatusConflict))
		require.Equal(t, "nothing_to_copy", body.Code)
	}
	refused("2026-04")

	set("2026-01/outro", 100)
	set("2026-02/outro", 200)
	set("2026-02/lazer", 300)
	set("2026-04/lazer", 400)
	set("2026-05/outro", 500)
	person.call(http.MethodPost, "/budgets/2026-04/copy", nil, http.StatusNoContent)

	require.Equal(t, map[string]int{"outro": 200, "lazer": 400}, person.limits("2026-04"))
	require.Equal(t, map[string]int{"outro": 200, "lazer": 300}, person.limits("2026-02"), "the source stays")
	require.Equal(t, map[string]int{"outro": 500}, person.limits("2026-05"))
	refused("2026-04")
	person.call(http.MethodPost, "/budgets/x/copy", nil, http.StatusNotFound)
	person = person.another()
	refused("2026-04")
}

// limits returns the limit of each category that has one.
func (p person) limits(month string) map[string]int {
	p.t.Helper()
	body := read[struct{ Budgets []budgetBody }](p.t, p.call(http.MethodGet, "/budgets/"+month, nil, http.StatusOK))
	limits := make(map[string]int, len(body.Budgets))
	for _, budget := range body.Budgets {
		if budget.Limit != 0 {
			limits[budget.Category.ID] = budget.Limit
		}
	}
	return limits
}

func TestInvalidBudgets(t *testing.T) {
	person := newPerson(t)
	unknown := "/budgets/2026-04/custom-0199a000-0000-7000-8000-000000000000"

	person.call(http.MethodPut, "/budgets/2026-04/outro", object{"limit_cents": -1}, http.StatusUnprocessableEntity)
	person.call(http.MethodPut, unknown, object{"limit_cents": 1}, http.StatusUnprocessableEntity)
	person.call(http.MethodPut, unknown, object{"limit_cents": 0}, http.StatusNoContent)
	person.call(http.MethodPut, "/budgets/2026-04/x", object{"limit_cents": 1}, http.StatusNotFound)
	person.call(http.MethodGet, "/budgets/x", nil, http.StatusNotFound)
	person.call(http.MethodGet, "/budgets/"+brokenMonth, nil, http.StatusBadGateway)
}

func TestUsualSpendingComesFromTheMonthsBefore(t *testing.T) {
	person := newPerson(t)
	usual := read[struct {
		Months     int
		Categories []struct {
			Category string
			Average  int `json:"average_cents"`
		}
	}](t, person.call(http.MethodGet, "/budgets/2026-04/usual", nil, http.StatusOK))

	require.Equal(t, 3, usual.Months)
	require.Len(t, usual.Categories, 1)
	require.Equal(t, 9000, usual.Categories[0].Average)
	person.call(http.MethodGet, "/budgets/1900-01/usual", nil, http.StatusOK)
	person.call(http.MethodGet, "/budgets/x/usual", nil, http.StatusNotFound)
	person.call(http.MethodGet, "/budgets/2027-01/usual", nil, http.StatusBadGateway)
}
