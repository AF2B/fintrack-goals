package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/AF2B/fintrack-domain/calendar"

	"github.com/AF2B/fintrack-goals/internal/httpapi"
	"github.com/AF2B/fintrack-goals/internal/logging"
	"github.com/AF2B/fintrack-goals/internal/postgres"
)

const (
	testDatabaseKey = "TEST_DATABASE_URL"
	today           = "2026-04-15"
)

// person talks to the whole service, database included, as one owner.
type person struct {
	t       *testing.T
	handler http.Handler
	owner   string
}

// newPerson skips the test without a database: see make test-integration.
func newPerson(t *testing.T) person {
	t.Helper()
	url := os.Getenv(testDatabaseKey)
	if url == "" {
		t.Skipf("%s is not set: run make test-integration", testDatabaseKey)
	}
	pool, err := pgxpool.New(t.Context(), url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	require.NoError(t, postgres.Migrate(pool))

	day, err := calendar.ParseDate(today)
	require.NoError(t, err)
	return person{
		t: t,
		handler: httpapi.New(&httpapi.Dependencies{
			Logger:   logging.New(io.Discard, logrus.ErrorLevel),
			Observer: &fakeObserver{},
			Database: pool,
			Store:    postgres.NewStore(pool),
			Ledger:   fakeLedger{},
			Today:    func() calendar.Date { return day },
		}),
		owner: uuid.NewString(),
	}
}

// another returns a second owner of the same service.
func (p person) another() person {
	p.owner = uuid.NewString()
	return p
}

// call sends a request and checks the status. A nil body sends none.
func (p person) call(method, path string, body any, wantStatus int) []byte {
	p.t.Helper()
	return p.callOnce(method, path, "", body, wantStatus)
}

// callOnce is call with a key that names the request. An empty one sends none.
func (p person) callOnce(method, path, key string, body any, wantStatus int) []byte {
	p.t.Helper()
	var content bytes.Buffer
	if body != nil {
		require.NoError(p.t, json.NewEncoder(&content).Encode(body))
	}
	request := httptest.NewRequestWithContext(p.t.Context(), method, path, &content)
	request.Header.Set("X-Owner-ID", p.owner)
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	recorder := httptest.NewRecorder()
	p.handler.ServeHTTP(recorder, request)
	require.Equal(p.t, wantStatus, recorder.Code, recorder.Body.String())
	return recorder.Body.Bytes()
}

type object = map[string]any

func read[T any](t *testing.T, content []byte) T {
	t.Helper()
	var body T
	require.NoError(t, json.Unmarshal(content, &body))
	return body
}

func goalInput(target, saved int, deadline any) object {
	return object{
		"name": " Viagem ", "kind": "compra", "target_cents": target, "saved_cents": saved,
		"monthly_cents": 0, "deadline": deadline,
	}
}

type goalsBody struct {
	Goals []struct {
		ID     string
		Name   string
		Saved  int `json:"saved_cents"`
		Status string
	}
	Summary struct {
		Count int
		Saved int `json:"saved_cents"`
	}
}

func (p person) goals() goalsBody {
	p.t.Helper()
	return read[goalsBody](p.t, p.call(http.MethodGet, "/goals", nil, http.StatusOK))
}

func TestGoalLifeCycle(t *testing.T) {
	person := newPerson(t)
	person.call(http.MethodPost, "/goals", goalInput(100000, 20000, "2026-06"), http.StatusCreated)
	person.call(http.MethodPost, "/goals", goalInput(100000, 0, "2026-03"), http.StatusUnprocessableEntity)
	person.call(http.MethodPost, "/goals", goalInput(0, 0, nil), http.StatusUnprocessableEntity)

	goals := person.goals()
	require.Len(t, goals.Goals, 1)
	require.Equal(t, "Viagem", goals.Goals[0].Name)
	require.Equal(t, "attention", goals.Goals[0].Status)
	path := "/goals/" + goals.Goals[0].ID

	person.call(http.MethodPut, path, goalInput(50000, 20000, nil), http.StatusNoContent)
	require.Equal(t, "in_progress", person.goals().Goals[0].Status)
	person.another().call(http.MethodPut, path, goalInput(1, 0, nil), http.StatusNotFound)
	person.another().call(http.MethodDelete, path, nil, http.StatusNotFound)
	person.call(http.MethodDelete, path, nil, http.StatusNoContent)
	person.call(http.MethodDelete, path, nil, http.StatusNotFound)
	require.Empty(t, person.goals().Goals)
}

// A person edits a goal that was open since before a contribution.
func TestEditKeepsAContributionItDidNotSee(t *testing.T) {
	person := newPerson(t)
	person.call(http.MethodPost, "/goals", goalInput(1000, 100, nil), http.StatusCreated)
	path := "/goals/" + person.goals().Goals[0].ID
	person.call(http.MethodPut, path+"/contributions/"+uuid.NewString(), object{"amount_cents": 50}, http.StatusNoContent)

	edit := goalInput(2000, 100, nil)
	edit["seen_saved_cents"] = 100
	refused := read[struct{ Code string }](t, person.call(http.MethodPut, path, edit, http.StatusConflict))
	require.Equal(t, "goal_changed", refused.Code)
	require.Equal(t, 150, person.goals().Goals[0].Saved)

	edit["saved_cents"], edit["seen_saved_cents"] = 150, 150
	person.call(http.MethodPut, path, edit, http.StatusNoContent)
	person.call(http.MethodPut, path, goalInput(2000, 0, nil), http.StatusNoContent)
	require.Zero(t, person.goals().Goals[0].Saved, "a client that does not tell what it saw replaces the amount")
}

// The database has no way to keep the NUL character.
func TestNULCharacterIsAnInvalidValue(t *testing.T) {
	person := newPerson(t)
	goal := goalInput(1000, 0, nil)
	goal["name"] = "a\x00b"

	refused := read[struct{ Fields []string }](t,
		person.call(http.MethodPost, "/goals", goal, http.StatusUnprocessableEntity))
	require.Equal(t, []string{"name"}, refused.Fields)
}

// A person sends again what got no answer, although it was recorded.
func TestRepeatedRequestCreatesOneGoal(t *testing.T) {
	person := newPerson(t)
	key := uuid.NewString()
	body := goalInput(1000, 0, "2026-12")

	first := person.callOnce(http.MethodPost, "/goals", key, body, http.StatusCreated)
	again := person.callOnce(http.MethodPost, "/goals", key, body, http.StatusCreated)
	require.Equal(t, string(first), string(again))
	require.Len(t, person.goals().Goals, 1)

	refused := read[struct{ Code string }](t,
		person.callOnce(http.MethodPost, "/goals", key, goalInput(2000, 0, "2026-12"), http.StatusConflict))
	require.Equal(t, "already_sent", refused.Code)
	person.callOnce(http.MethodPost, "/goals", key, goalInput(1000, 0, nil), http.StatusConflict)
	person.callOnce(http.MethodPost, "/goals", uuid.NewString(), body, http.StatusCreated)
	person.another().callOnce(http.MethodPost, "/goals", key, body, http.StatusCreated)
	person.callOnce(http.MethodPost, "/goals", "x", body, http.StatusBadRequest)
	require.Len(t, person.goals().Goals, 2)
}

func TestContributionsAreListedAndTakenBack(t *testing.T) {
	type contribution struct {
		ID     string
		Amount int `json:"amount_cents"`
		Date   string
	}
	person := newPerson(t)
	person.call(http.MethodPost, "/goals", goalInput(1000, 100, nil), http.StatusCreated)
	goal := "/goals/" + person.goals().Goals[0].ID
	path := goal + "/contributions"
	list := func() []contribution {
		return read[[]contribution](t, person.call(http.MethodGet, path, nil, http.StatusOK))
	}
	require.JSONEq(t, "[]", string(person.call(http.MethodGet, path, nil, http.StatusOK)))

	first, second := uuid.NewString(), uuid.NewString()
	person.call(http.MethodPut, path+"/"+first, object{"amount_cents": 400}, http.StatusNoContent)
	person.call(http.MethodPut, path+"/"+second, object{"amount_cents": 9999}, http.StatusNoContent)
	require.ElementsMatch(t, []contribution{{first, 400, today}, {second, 500, today}}, list(),
		"only what the goal took counts")

	person.another().call(http.MethodGet, path, nil, http.StatusNotFound)
	person.another().call(http.MethodDelete, path+"/"+first, nil, http.StatusNotFound)
	person.call(http.MethodDelete, path+"/"+second, nil, http.StatusNoContent)
	person.call(http.MethodDelete, path+"/"+second, nil, http.StatusNotFound)
	require.Equal(t, 500, person.goals().Goals[0].Saved)

	person.call(http.MethodPut, goal, goalInput(1000, 50, nil), http.StatusNoContent)
	person.call(http.MethodDelete, path+"/"+first, nil, http.StatusNoContent)
	require.Zero(t, person.goals().Goals[0].Saved, "never below zero")
	require.Empty(t, list())
}

func TestRepeatedContributionCountsOnce(t *testing.T) {
	person := newPerson(t)
	person.call(http.MethodPost, "/goals", goalInput(1000, 0, nil), http.StatusCreated)
	path := "/goals/" + person.goals().Goals[0].ID + "/contributions/"
	first := path + uuid.NewString()

	person.call(http.MethodPut, first, object{"amount_cents": 400}, http.StatusNoContent)
	person.call(http.MethodPut, first, object{"amount_cents": 400}, http.StatusNoContent)
	require.Equal(t, 400, person.goals().Goals[0].Saved)

	person.call(http.MethodPut, path+uuid.NewString(), object{"amount_cents": 0}, http.StatusUnprocessableEntity)
	person.call(http.MethodPut, path+uuid.NewString(), object{"amount_cents": 9999}, http.StatusNoContent)
	require.Equal(t, "completed", person.goals().Goals[0].Status)
	require.Equal(t, 1000, person.goals().Summary.Saved)
	person.call(http.MethodPut, path+uuid.NewString(), object{"amount_cents": 1}, http.StatusConflict)
	person.another().call(http.MethodPut, first, object{"amount_cents": 1}, http.StatusNotFound)
}
