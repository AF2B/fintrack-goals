package planning

import (
	"errors"
	"fmt"
)

// Stored code of every kind: the single source of each one.
const (
	codeReserve    = "reserva"
	codePurchase   = "compra"
	codeDebt       = "divida"
	codeInvestment = "investimento"
	codeInvalid    = "invalid"
)

// ErrUnknownKind reports a code that matches no kind of goal.
var ErrUnknownKind = errors.New("unknown goal kind")

// Kind is the closed set of reasons to save money.
type Kind uint8

// Every kind. The zero value is invalid on purpose.
const (
	Reserve Kind = iota + 1
	Purchase
	Debt
	Investment
)

// ParseKind reads the stored code of a kind. The error is [ErrUnknownKind].
func ParseKind(code string) (Kind, error) {
	switch code {
	case codeReserve:
		return Reserve, nil
	case codePurchase:
		return Purchase, nil
	case codeDebt:
		return Debt, nil
	case codeInvestment:
		return Investment, nil
	default:
		return 0, fmt.Errorf("%w: %q", ErrUnknownKind, code)
	}
}

// String returns the stored code of the kind.
func (k Kind) String() string {
	switch k {
	case Reserve:
		return codeReserve
	case Purchase:
		return codePurchase
	case Debt:
		return codeDebt
	case Investment:
		return codeInvestment
	}
	return codeInvalid
}

// MarshalText writes the kind as [Kind.String] does.
func (k Kind) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

// UnmarshalText reads the kind as [ParseKind] does.
func (k *Kind) UnmarshalText(text []byte) error {
	parsed, err := ParseKind(string(text))
	if err != nil {
		return err
	}
	*k = parsed
	return nil
}
