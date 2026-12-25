// Package ledger asks the ledger service what a person spent.
package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/category"
	"github.com/AF2B/fintrack-domain/money"

	"github.com/AF2B/fintrack-goals/internal/logging"
	"github.com/AF2B/fintrack-goals/internal/planning"
)

const (
	ownerHeader     = "X-Owner-ID"
	requestIDHeader = "X-Request-ID"

	requestTimeout   = 5 * time.Second
	maxResponseBytes = 32 << 20
)

// ErrUnavailable reports that the ledger did not give a usable answer.
var ErrUnavailable = errors.New("ledger is unavailable")

// Client talks to the ledger; build it with [New].
type Client struct {
	base *url.URL
	http *http.Client
}

// New builds a client for the ledger at an address, such as
// "http://ledger:8081".
func New(base *url.URL) *Client {
	return &Client{base: base, http: &http.Client{Timeout: requestTimeout}}
}

// Categories returns every category of the owner.
func (c *Client) Categories(ctx context.Context, owner planning.OwnerID) ([]planning.Category, error) {
	return get[[]planning.Category](ctx, c, owner, c.base.JoinPath("categories"))
}

// Spending returns what the owner spent in a month, by category.
func (c *Client) Spending(
	ctx context.Context,
	owner planning.OwnerID,
	month calendar.Month,
) (planning.Spending, error) {
	address := c.base.JoinPath("transactions")
	address.RawQuery = url.Values{"month": {month.String()}}.Encode()
	view, err := get[struct {
		Spending []struct {
			Category category.ID `json:"category"`
			Total    money.Cents `json:"total_cents"`
		} `json:"spending"`
	}](ctx, c, owner, address)
	if err != nil {
		return nil, err
	}
	spending := make(planning.Spending, len(view.Spending))
	for _, spent := range view.Spending {
		spending[spent.Category] = spent.Total
	}
	return spending, nil
}

func get[T any](
	ctx context.Context,
	c *Client,
	owner planning.OwnerID,
	address *url.URL,
) (body T, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), http.NoBody)
	if err != nil {
		return body, fmt.Errorf("build request: %w", err)
	}
	request.Header.Set(ownerHeader, uuid.UUID(owner).String())
	request.Header.Set(requestIDHeader, logging.RequestID(ctx))

	response, err := c.http.Do(request)
	if err != nil {
		return body, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	if response.StatusCode != http.StatusOK {
		return body, fmt.Errorf("%w: status %d", ErrUnavailable, response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxResponseBytes)).Decode(&body); err != nil {
		return body, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return body, nil
}
