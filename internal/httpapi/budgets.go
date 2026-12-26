package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"golang.org/x/sync/errgroup"

	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/category"
	"github.com/AF2B/fintrack-domain/money"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

const (
	monthParameter    = "month"
	categoryParameter = "category"
)

// BudgetStore keeps the budgets of every owner.
type BudgetStore interface {
	Budgets(ctx context.Context, owner planning.OwnerID, month calendar.Month) ([]planning.Budget, error)
	SetBudget(ctx context.Context, owner planning.OwnerID, budget planning.Budget) error
	CopyBudgets(
		ctx context.Context,
		owner planning.OwnerID,
		month calendar.Month,
		categories []category.ID,
	) error
}

// Ledger tells what a person has and spends.
type Ledger interface {
	Categories(ctx context.Context, owner planning.OwnerID) ([]planning.Category, error)
	Spending(ctx context.Context, owner planning.OwnerID, month calendar.Month) (planning.Spending, error)
}

func (a *api) budgetRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /budgets/{month}", a.owned(a.handleBudgets))
	mux.HandleFunc("GET /budgets/{month}/usual", a.owned(a.handleUsual))
	mux.HandleFunc("PUT /budgets/{month}/{category}", a.owned(a.handleSetBudget))
	mux.HandleFunc("POST /budgets/{month}/copy", a.owned(a.handleCopyBudgets))
}

// handleUsual tells what the owner spent in a common month before this one, to help
// to choose a limit.
func (a *api) handleUsual(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	month, err := pathMonth(r)
	if err != nil {
		return err
	}
	months := make([]planning.Spending, planning.UsualMonths)
	group, ctx := errgroup.WithContext(r.Context())
	for index := range months {
		before := month.AddMonths(-index - 1)
		if before.Year() < calendar.MinYear {
			break // the ledger has nothing there, and refuses to look
		}
		group.Go(func() (err error) {
			months[index], err = a.ledger.Spending(ctx, owner, before)
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	a.writeJSON(w, r, http.StatusOK, planning.NewUsual(months))
	return nil
}

func (a *api) handleBudgets(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	month, err := pathMonth(r)
	if err != nil {
		return err
	}
	var (
		budgets    []planning.Budget
		categories []planning.Category
		spending   planning.Spending
	)
	group, ctx := errgroup.WithContext(r.Context())
	group.Go(func() (err error) { budgets, err = a.store.Budgets(ctx, owner, month); return err })
	group.Go(func() (err error) { categories, err = a.ledger.Categories(ctx, owner); return err })
	group.Go(func() (err error) { spending, err = a.ledger.Spending(ctx, owner, month); return err })
	if err := group.Wait(); err != nil {
		return err
	}
	a.writeJSON(w, r, http.StatusOK, struct {
		Month   calendar.Month         `json:"month"`
		Budgets []planning.BudgetView  `json:"budgets"`
		Summary planning.BudgetSummary `json:"summary"`
	}{month, planning.ViewBudgets(budgets, categories, spending), planning.SumBudgets(budgets, spending)})
	return nil
}

func (a *api) handleSetBudget(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	month, err := pathMonth(r)
	if err != nil {
		return err
	}
	id, err := category.Parse(r.PathValue(categoryParameter))
	if err != nil {
		return fmt.Errorf("%w: %w", planning.ErrNotFound, err)
	}
	input, err := decode[struct {
		Limit money.Cents `json:"limit_cents"`
	}](r)
	if err != nil {
		return err
	}
	if err := a.checkBudget(r.Context(), owner, id, input.Limit); err != nil {
		return err
	}
	budget := planning.Budget{Month: month, Category: id, Limit: input.Limit}
	if err := a.store.SetBudget(r.Context(), owner, budget); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// handleCopyBudgets repeats the limits of the last month that has any.
func (a *api) handleCopyBudgets(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	month, err := pathMonth(r)
	if err != nil {
		return err
	}
	categories, err := a.ledger.Categories(r.Context(), owner)
	if err != nil {
		return err
	}
	if err := a.store.CopyBudgets(r.Context(), owner, month, planning.InUse(categories)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// checkBudget lets a person remove the budget of a category that is gone.
func (a *api) checkBudget(
	ctx context.Context,
	owner planning.OwnerID,
	id category.ID,
	limit money.Cents,
) error {
	if err := planning.CheckLimit(limit); err != nil || limit == 0 {
		return err
	}
	categories, err := a.ledger.Categories(ctx, owner)
	if err != nil {
		return err
	}
	return planning.CheckCategory(id, categories)
}

func pathMonth(r *http.Request) (calendar.Month, error) {
	month, err := calendar.ParseMonth(r.PathValue(monthParameter))
	if err != nil {
		return calendar.Month{}, fmt.Errorf("%w: %w", planning.ErrNotFound, err)
	}
	return month, nil
}
