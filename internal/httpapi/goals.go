package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/money"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

const contributionParameter = "contribution"

// GoalStore keeps the goals of every owner.
type GoalStore interface {
	Goals(ctx context.Context, owner planning.OwnerID) ([]planning.Goal, error)
	CreateGoal(ctx context.Context, owner planning.OwnerID, requestID *uuid.UUID, input *planning.GoalInput, today calendar.Date) (planning.Goal, error)
	UpdateGoal(ctx context.Context, owner planning.OwnerID, id uuid.UUID, edit *planning.GoalEdit, today calendar.Date) error
	DeleteGoal(ctx context.Context, owner planning.OwnerID, id uuid.UUID) error
	Contribute(ctx context.Context, owner planning.OwnerID, contribution planning.Contribution) error
	Contributions(ctx context.Context, owner planning.OwnerID, goalID uuid.UUID) ([]planning.Contribution, error)
	DeleteContribution(ctx context.Context, owner planning.OwnerID, goalID, id uuid.UUID) error
}

// goalChange is a goal with the saved amount that the person was looking at.
type goalChange struct {
	planning.GoalInput

	SeenSaved *money.Cents `json:"seen_saved_cents"`
}

func (a *api) goalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /goals", a.owned(a.handleGoals))
	mux.HandleFunc("POST /goals", a.owned(a.handleCreateGoal))
	mux.HandleFunc("PUT /goals/{id}", a.owned(a.handleUpdateGoal))
	mux.HandleFunc("DELETE /goals/{id}", a.owned(a.handleDeleteGoal))
	mux.HandleFunc("GET /goals/{id}/contributions", a.owned(a.handleContributions))
	mux.HandleFunc("PUT /goals/{id}/contributions/{contribution}", a.owned(a.handleContribute))
	mux.HandleFunc("DELETE /goals/{id}/contributions/{contribution}", a.owned(a.handleDeleteContribution))
}

func (a *api) handleGoals(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	goals, err := a.store.Goals(r.Context(), owner)
	if err != nil {
		return err
	}
	a.writeJSON(w, r, http.StatusOK, planning.ViewGoals(goals, a.today().Month()))
	return nil
}

func (a *api) handleCreateGoal(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	key, err := requestKey(r)
	if err != nil {
		return err
	}
	input, err := readGoal(r)
	if err != nil {
		return err
	}
	created, err := a.store.CreateGoal(r.Context(), owner, key, input, a.today())
	if err != nil {
		return err
	}
	a.writeJSON(w, r, http.StatusCreated, created)
	return nil
}

func (a *api) handleUpdateGoal(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	change, err := decode[goalChange](r)
	if err != nil {
		return err
	}
	input, err := change.Normalized()
	if err != nil {
		return err
	}
	edit := &planning.GoalEdit{GoalInput: *input, SeenSaved: change.SeenSaved}
	if err := a.store.UpdateGoal(r.Context(), owner, id, edit, a.today()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *api) handleDeleteGoal(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := a.store.DeleteGoal(r.Context(), owner, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// handleContribute takes the ID from the caller: sending it again after a lost
// answer never counts twice.
func (a *api) handleContribute(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	goalID, id, err := contributionIDs(r)
	if err != nil {
		return err
	}
	input, err := decode[struct {
		Amount money.Cents `json:"amount_cents"`
	}](r)
	if err != nil {
		return err
	}
	err = a.store.Contribute(r.Context(), owner, planning.Contribution{
		ID: id, GoalID: goalID, Amount: input.Amount, Date: a.today(),
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// handleContributions lists the money put in a goal, the latest first.
func (a *api) handleContributions(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	goalID, err := pathID(r)
	if err != nil {
		return err
	}
	contributions, err := a.store.Contributions(r.Context(), owner, goalID)
	if err != nil {
		return err
	}
	a.writeJSON(w, r, http.StatusOK, contributions)
	return nil
}

// handleDeleteContribution takes the money of a contribution out of the goal.
func (a *api) handleDeleteContribution(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	goalID, id, err := contributionIDs(r)
	if err != nil {
		return err
	}
	if err := a.store.DeleteContribution(r.Context(), owner, goalID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func contributionIDs(r *http.Request) (goalID, id uuid.UUID, err error) {
	goalID, err = pathID(r)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	id, err = uuid.Parse(r.PathValue(contributionParameter))
	if err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("%w: %w", planning.ErrNotFound, err)
	}
	if id == uuid.Nil { // a backup with it could not be restored
		return uuid.Nil, uuid.Nil, planning.ErrNotFound
	}
	return goalID, id, nil
}

func readGoal(r *http.Request) (*planning.GoalInput, error) {
	input, err := decode[planning.GoalInput](r)
	if err != nil {
		return nil, err
	}
	return input.Normalized()
}
