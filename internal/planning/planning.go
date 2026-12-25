// Package planning holds the rules of what a person intends to do with money:
// goals to reach and budgets to respect. It does no I/O and reads no clock.
package planning

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/AF2B/fintrack-domain/money"
)

// nul is the only character that the database cannot keep in a text.
const nul = "\x00"

// Errors a caller can compare.
var (
	ErrNotFound      = errors.New("not found")
	ErrInvalid       = errors.New("invalid value")
	ErrGoalCompleted = errors.New("goal is completed")
	ErrGoalChanged   = errors.New("goal changed since it was read")
	ErrNothingToCopy = errors.New("no new budget to copy")
	// ErrAlreadySent reports a request that was recorded before with other values.
	ErrAlreadySent = errors.New("request already recorded with other values")
)

// OwnerID identifies the person the data belongs to.
type OwnerID uuid.UUID

// FieldError reports the invalid field of an input. It matches [ErrInvalid].
type FieldError struct {
	Field string
}

// Error names the field, never its value: it may be personal.
func (e *FieldError) Error() string {
	return fmt.Sprintf("%v: %s", ErrInvalid, e.Field)
}

// Unwrap makes the error match [ErrInvalid].
func (*FieldError) Unwrap() error { return ErrInvalid }

// InvalidFields returns the field of every joined [FieldError].
func InvalidFields(cause error) []string {
	if joined, isJoined := cause.(interface{ Unwrap() []error }); isJoined { //nolint:errorlint // walks the tree
		members := joined.Unwrap()
		fields := make([]string, 0, len(members))
		for _, member := range members {
			fields = append(fields, InvalidFields(member)...)
		}
		return fields
	}
	if invalid, isField := errors.AsType[*FieldError](cause); isField {
		return []string{invalid.Field}
	}
	return nil
}

func checkText(field, text string, limit int) error {
	return check(text != "" && !strings.Contains(text, nul) && utf8.RuneCountInString(text) <= limit, field)
}

func checkAmount(field string, amount money.Cents) error {
	return check(amount > 0 && amount <= money.MaxAmount, field)
}

func check(valid bool, field string) error {
	if valid {
		return nil
	}
	return &FieldError{Field: field}
}
