package ledger_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/category"

	"github.com/AF2B/fintrack-goals/internal/ledger"
	"github.com/AF2B/fintrack-goals/internal/planning"
)

func TestSpending(t *testing.T) {
	owner := uuid.New()
	client := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, owner.String(), r.Header.Get("X-Owner-ID"))
		assert.Equal(t, "/transactions?month=2026-04", r.URL.String())
		reply(t, w, `{"spending":[{"category":"outro","total_cents":123,"share_bp":1}],"count":1}`)
	})
	month, err := calendar.ParseMonth("2026-04")
	require.NoError(t, err)

	spending, err := client.Spending(t.Context(), planning.OwnerID(owner), month)

	require.NoError(t, err)
	require.Equal(t, planning.Spending{category.Other: 123}, spending)
}

func TestCategories(t *testing.T) {
	client := newClient(t, func(w http.ResponseWriter, _ *http.Request) {
		reply(t, w, `[{"id":"outro","label":"Outro","icon":"x","removed":false}]`)
	})

	categories, err := client.Categories(t.Context(), planning.OwnerID(uuid.New()))

	require.NoError(t, err)
	require.Equal(t, "Outro", categories[0].Label)
}

func TestUnusableAnswers(t *testing.T) {
	answers := map[string]http.HandlerFunc{
		"failure":  func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"not JSON": func(w http.ResponseWriter, _ *http.Request) { reply(t, w, "x") },
	}
	for name, answer := range answers {
		t.Run(name, func(t *testing.T) {
			_, err := newClient(t, answer).Categories(t.Context(), planning.OwnerID(uuid.New()))
			require.ErrorIs(t, err, ledger.ErrUnavailable)
		})
	}
}

func newClient(t *testing.T, handler http.HandlerFunc) *ledger.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	base, err := url.Parse(server.URL)
	require.NoError(t, err)
	return ledger.New(base)
}

func reply(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	_, err := io.WriteString(w, body)
	assert.NoError(t, err)
}
