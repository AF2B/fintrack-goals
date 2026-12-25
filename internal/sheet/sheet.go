// Package sheet reads and writes the Excel files a person exchanges with the
// goals service.
package sheet

import (
	"fmt"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

const (
	goalsSheet   = "Metas"
	budgetsSheet = "Envelopes"
)

// Headers, without the unit that written files add. Reading finds them by name,
// in any order and case, with or without the unit.
const (
	headerNumber   = "#"
	headerName     = "Nome"
	headerKind     = "Tipo"
	headerTarget   = "Valor Alvo"
	headerSaved    = "Saldo Atual"
	headerMonthly  = "Aporte Mensal"
	headerDeadline = "Prazo"
	headerCreated  = "Criada em"
	headerCategory = "Categoria"
	headerMonth    = "Mês"
	headerLimit    = "Alocado"

	unit = " (R$)"
)

// centsPerReal converts to and from the unit shown in a cell.
const centsPerReal = 100

// firstLine is the number Excel gives to the first line.
const firstLine = 1

// Content is what a file holds.
type Content struct {
	Goals   []planning.Goal
	Budgets []planning.Budget
}

// LineError reports what a line of a file has wrong. It matches
// [planning.ErrInvalid] and never carries the value, which may be personal.
type LineError struct {
	Sheet  string `json:"sheet"`
	Line   int    `json:"line"`
	Column string `json:"column"`
}

// Error tells the place of the problem.
func (e *LineError) Error() string {
	return fmt.Sprintf("%v: %s line %d: %s", planning.ErrInvalid, e.Sheet, e.Line, e.Column)
}

// Unwrap makes the error match [planning.ErrInvalid].
func (*LineError) Unwrap() error { return planning.ErrInvalid }
