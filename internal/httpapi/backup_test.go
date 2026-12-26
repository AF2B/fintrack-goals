package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestBackupBringsEverythingBack(t *testing.T) {
	person := newPerson(t)
	person.call(http.MethodPost, "/goals", goalInput(1000, 0, "2026-12"), http.StatusCreated)
	path := "/goals/" + person.goals().Goals[0].ID + "/contributions/" + uuid.NewString()
	unnamed := "/goals/" + person.goals().Goals[0].ID + "/contributions/" + uuid.Nil.String()
	person.call(http.MethodPut, unnamed, object{"amount_cents": 1}, http.StatusNotFound)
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

// The gateway reads a part of up to 64 MB from here, so that size must come back.
func TestABackupMayBeLargerThanAnyOtherFile(t *testing.T) {
	person := newPerson(t)
	const largestFile, largestBackup = 32 << 20, 64 << 20
	send := func(size int) int {
		content := "{" + strings.Repeat(" ", size-2) + "}"
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/backup", strings.NewReader(content))
		request.Header.Set("X-Owner-ID", person.owner)
		recorder := httptest.NewRecorder()
		person.handler.ServeHTTP(recorder, request)
		return recorder.Code
	}

	require.Equal(t, http.StatusNoContent, send(largestFile+1))
	require.Equal(t, http.StatusRequestEntityTooLarge, send(largestBackup+1))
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
