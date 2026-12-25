package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"

	"github.com/AF2B/fintrack-goals/internal/planning"
	"github.com/AF2B/fintrack-goals/internal/sheet"
)

const (
	exportName     = "metas.xlsx"
	sheetMediaType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	attachment     = "attachment"
)

// FileStore reads and writes everything a file holds.
type FileStore interface {
	Goals(ctx context.Context, owner planning.OwnerID) ([]planning.Goal, error)
	AllBudgets(ctx context.Context, owner planning.OwnerID) ([]planning.Budget, error)
	Import(ctx context.Context, owner planning.OwnerID, goals []planning.Goal, budgets []planning.Budget) error
}

func (a *api) fileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+filesPath, a.owned(a.handleExport))
	mux.HandleFunc("POST "+filesPath, a.owned(a.handleImport))
}

// handleExport builds the file in memory first: a failure still becomes an error.
func (a *api) handleExport(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	goals, err := a.store.Goals(r.Context(), owner)
	if err != nil {
		return err
	}
	budgets, err := a.store.AllBudgets(r.Context(), owner)
	if err != nil {
		return err
	}
	var file bytes.Buffer
	if err := sheet.Write(&file, &sheet.Content{Goals: goals, Budgets: budgets}); err != nil {
		return err
	}
	w.Header().Set(contentTypeHeader, sheetMediaType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(attachment, map[string]string{"filename": exportName}))
	if _, err := file.WriteTo(w); err != nil {
		a.logger.WithContext(r.Context()).WithError(err).Warn("file not delivered")
	}
	return nil
}

// handleImport takes the file as the body of the request.
func (a *api) handleImport(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	categories, err := a.ledger.Categories(r.Context(), owner)
	if err != nil {
		return err
	}
	file, err := io.ReadAll(r.Body) // already limited, see limitBody
	if err != nil {
		return fmt.Errorf("read file: %w", err)
	}
	content, err := sheet.Read(file, categories, a.today())
	if err != nil {
		return err
	}
	if err := a.store.Import(r.Context(), owner, content.Goals, content.Budgets); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
