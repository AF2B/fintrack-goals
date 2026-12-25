package httpapi_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// upload sends a file as it is and checks the status.
func (p person) upload(file []byte, wantStatus int) []byte {
	p.t.Helper()
	request := httptest.NewRequestWithContext(p.t.Context(), http.MethodPost, "/goals/file", bytes.NewReader(file))
	request.Header.Set("X-Owner-ID", p.owner)
	recorder := httptest.NewRecorder()
	p.handler.ServeHTTP(recorder, request)
	require.Equal(p.t, wantStatus, recorder.Code, recorder.Body.String())
	return recorder.Body.Bytes()
}

func TestExportedFileCanBeImported(t *testing.T) {
	person := newPerson(t)
	person.call(http.MethodPost, "/goals", goalInput(1000, 100, "2026-12"), http.StatusCreated)
	person.call(http.MethodPut, "/budgets/2026-04/outro", object{"limit_cents": 5000}, http.StatusNoContent)
	file := person.call(http.MethodGet, "/goals/file", nil, http.StatusOK)

	other := person.another()
	other.call(http.MethodPost, "/goals", goalInput(9999, 0, nil), http.StatusCreated)
	other.upload(file, http.StatusNoContent)
	other.upload(file, http.StatusNoContent)

	require.Len(t, other.goals().Goals, 1, "the goal with the same name is replaced")
	require.Equal(t, 100, other.goals().Goals[0].Saved)
	require.Equal(t, 5000, other.budget("2026-04").Limit)

	body := read[struct{ Lines []struct{ Column string } }](t, other.upload([]byte("x"), http.StatusUnprocessableEntity))
	require.Len(t, body.Lines, 1)
}

func TestImportKeepsGoalsWithTheSameName(t *testing.T) {
	person := newPerson(t)
	person.call(http.MethodPost, "/goals", goalInput(1000, 100, nil), http.StatusCreated)
	person.call(http.MethodPost, "/goals", goalInput(2000, 200, nil), http.StatusCreated)
	before := person.goals()
	file := person.call(http.MethodGet, "/goals/file", nil, http.StatusOK)

	person.upload(file, http.StatusNoContent)
	require.Equal(t, before, person.goals(), "importing what was exported changes nothing")

	other := person.another()
	other.upload(file, http.StatusNoContent)
	require.Len(t, other.goals().Goals, 2)
}
