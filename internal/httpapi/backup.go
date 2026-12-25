package httpapi

import (
	"context"
	"net/http"
	"strconv"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

const dryRunQuery = "dry_run"

// BackupStore reads and replaces everything an owner has.
type BackupStore interface {
	Backup(ctx context.Context, owner planning.OwnerID) (*planning.Backup, error)
	Restore(ctx context.Context, owner planning.OwnerID, backup *planning.Backup, dryRun bool) error
}

func (a *api) backupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /backup", a.owned(a.handleBackup))
	mux.HandleFunc("PUT "+backupPath, a.owned(a.handleRestore))
}

func (a *api) handleBackup(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	backup, err := a.store.Backup(r.Context(), owner)
	if err != nil {
		return err
	}
	a.writeJSON(w, r, http.StatusOK, backup)
	return nil
}

func (a *api) handleRestore(w http.ResponseWriter, r *http.Request, owner planning.OwnerID) error {
	dryRun, err := optionalQuery(r, dryRunQuery, strconv.ParseBool)
	if err != nil {
		return err
	}
	backup, err := decode[planning.Backup](r)
	if err != nil {
		return err
	}
	if err := backup.Validate(); err != nil {
		return err
	}
	if err := a.store.Restore(r.Context(), owner, &backup, dryRun); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
