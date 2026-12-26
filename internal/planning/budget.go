package planning

import (
	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/category"
	"github.com/AF2B/fintrack-domain/money"
)

// warningShare is how much of a budget may go before it asks for attention: 85%.
const warningShare = money.BasisPoints(8500)

// BudgetStatus tells how a budget is going, as the API writes it.
type BudgetStatus string

// Every status of a budget.
const (
	WithoutBudget BudgetStatus = "none"
	WithinBudget  BudgetStatus = "ok"
	NearLimit     BudgetStatus = "warning"
	OverBudget    BudgetStatus = "over"
)

// Budget is how much a person intends to spend in a category during a month.
type Budget struct {
	Month    calendar.Month `json:"month"`
	Category category.ID    `json:"category"`
	Limit    money.Cents    `json:"limit_cents"`
}

// Category is a category of the owner, as the ledger knows it.
type Category struct {
	category.Info

	Removed bool `json:"removed"`
}

// Spending is how much went to each category in a month.
type Spending map[category.ID]money.Cents

// BudgetView is a category with its budget and what was spent.
type BudgetView struct {
	Category  category.Info     `json:"category"`
	Limit     money.Cents       `json:"limit_cents"`
	Spent     money.Cents       `json:"spent_cents"`
	Remaining money.Cents       `json:"remaining_cents"`
	Used      money.BasisPoints `json:"used_bp"`
	Status    BudgetStatus      `json:"status"`
}

// ViewBudgets compares the budgets of a month with what was spent.
//
// Parameters:
//   - budgets: budgets of the month
//   - categories: categories of the owner, in the order to show
//   - spending: what was spent in the month
//
// A category that was removed, or that is only for income, is shown only while it
// has a budget.
func ViewBudgets(
	budgets []Budget,
	categories []Category,
	spending Spending,
) []BudgetView {
	limits := make(map[category.ID]money.Cents, len(budgets))
	for _, budget := range budgets {
		limits[budget.Category] = budget.Limit
	}
	views := make([]BudgetView, 0, len(categories))
	for _, known := range categories {
		limit := limits[known.ID]
		if (known.Removed || known.Income) && limit == 0 {
			continue
		}
		views = append(views, newBudgetView(known.Info, limit, spending[known.ID]))
	}
	return views
}

func newBudgetView(info category.Info, limit, spent money.Cents) BudgetView {
	view := BudgetView{Category: info, Limit: limit, Spent: spent, Status: WithoutBudget}
	if limit == 0 {
		return view
	}
	view.Remaining = limit - spent
	view.Used = money.Share(spent, limit)
	switch {
	case spent > limit:
		view.Status = OverBudget
	case view.Used > warningShare:
		view.Status = NearLimit
	default:
		view.Status = WithinBudget
	}
	return view
}

// BudgetSummary adds up the budgets of a month.
type BudgetSummary struct {
	Limit     money.Cents       `json:"limit_cents"`
	Spent     money.Cents       `json:"spent_cents"`
	Remaining money.Cents       `json:"remaining_cents"`
	Used      money.BasisPoints `json:"used_bp"`
	// Unplanned is what went to categories without a budget: with Spent, it is all
	// that was spent in the month.
	Unplanned money.Cents `json:"unplanned_cents"`
}

// SumBudgets adds up the budgets of a month.
//
// Parameters:
//   - budgets: budgets of the month
//   - spending: what was spent in the month
func SumBudgets(budgets []Budget, spending Spending) BudgetSummary {
	var summary BudgetSummary
	for _, budget := range budgets {
		summary.Limit += budget.Limit
		summary.Spent += spending[budget.Category]
	}
	for _, spent := range spending {
		summary.Unplanned += spent
	}
	summary.Unplanned -= summary.Spent
	summary.Remaining = summary.Limit - summary.Spent
	if summary.Limit > 0 {
		summary.Used = money.Share(summary.Spent, summary.Limit)
	}
	return summary
}

// CheckLimit accepts a limit, or zero to remove the budget.
func CheckLimit(limit money.Cents) error {
	return check(limit >= 0 && limit <= money.MaxAmount, "limit_cents")
}

// CheckCategory refuses a category the owner does not have, or removed.
func CheckCategory(id category.ID, categories []Category) error {
	for _, known := range categories {
		if known.ID == id {
			return check(!known.Removed, "category")
		}
	}
	return &FieldError{Field: "category"}
}

// InUse returns the categories that a new budget may have.
func InUse(categories []Category) []category.ID {
	ids := make([]category.ID, 0, len(categories))
	for _, known := range categories {
		if !known.Removed {
			ids = append(ids, known.ID)
		}
	}
	return ids
}
