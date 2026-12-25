package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestBackupBringsEverythingBack(t *testing.T) {
	person := newPerson(t)
	person.call(http.MethodPost, "/goals", goalInput(1000, 0, "2026-12"), http.StatusCreated)
	path := "/goals/" + person.goals().Goals[0].ID + "/contributions/" + uuid.NewString()
	person.call(http.MethodPut, path, object{"amount_cents": 400}, http.StatusNoContent)
	person.call(http.MethodPut, "/budgets/2026-04/outro", object{"limit_cents": 5000}, http.StatusNoContent)
	backup := person.call(http.MethodGet, "/backup", nil, http.StatusOK)

	other := person.another()
	other.call(http.MethodPut, "/backup?dry_run=true", json.RawMessage(backup), http.StatusNoContent)
	require.Empty(t, other.goals().Goals)
	other.call(http.MethodPut, "/backup", json.RawMessage(backup), http.StatusNoContent)
	require.JSONEq(t, string(backup), string(other.call(http.MethodGet, "/backup", nil, http.StatusOK)))

	other.call(http.MethodPut, path, object{"amount_cents": 400}, http.StatusNoContent)
	require.Equal(t, 400, other.goals().Goals[0].Saved)
}

func TestRefusedBackupChangesNothing(t *testing.T) {
	person := newPerson(t)
	person.call(http.MethodPut, "/budgets/2026-04/outro", object{"limit_cents": 5000}, http.StatusNoContent)
	backup := read[map[string][]object](t, person.call(http.MethodGet, "/backup", nil, http.StatusOK))
	backup["budgets"] = append(backup["budgets"], backup["budgets"][0])

	person.call(http.MethodPut, "/backup", backup, http.StatusUnprocessableEntity)
	person.call(http.MethodPut, "/backup?dry_run=x", backup, http.StatusBadRequest)
	require.Equal(t, 5000, person.budget("2026-04").Limit)
}
