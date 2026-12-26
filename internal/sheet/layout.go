package sheet

import (
	"slices"

	"github.com/AF2B/fintrack-domain/table"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

const (
	// maxHeaderSearch is how many lines may come before the header, such as a
	// title.
	maxHeaderSearch = 40
	// absent is the position of a column that the file does not have.
	absent = -1
)

// column is what a column is for: the names it may have, as [table.Fold] writes
// them. When a file has two of them, the first here wins.
type column []string

// Columns of a goal.
var (
	nameColumn     = column{"nome", "meta", "objetivo", "name", "goal", "titulo", "descricao"}
	kindColumn     = column{"tipo", "type", "tipo da meta"}
	targetColumn   = column{"valor alvo", "alvo", "valor da meta", "valor do objetivo", "target", "valor total", "valor"}
	savedColumn    = column{"saldo atual", "guardado", "valor guardado", "valor atual", "acumulado", "economizado", "saved", "saldo"}
	monthlyColumn  = column{"aporte mensal", "aporte", "valor mensal", "por mes", "mensal", "monthly"}
	deadlineColumn = column{"prazo", "data limite", "data alvo", "data final", "ate", "vencimento", "deadline"}
	createdColumn  = column{"criada em", "criado em", "data de criacao", "inicio", "created"}
)

// Columns of a budget.
var (
	categoryColumn = column{"categoria", "envelope", "category"}
	monthColumn    = column{"mes", "competencia", "month", "periodo", "mes ano"}
	limitColumn    = column{"alocado", "limite", "orcamento", "orcado", "previsto", "limit", "budget", "valor"}
)

// kindWords tells the kind of a goal by what people call it.
var kindWords = map[string]planning.Kind{
	"reserva": planning.Reserve, "reserva de emergencia": planning.Reserve, "emergencia": planning.Reserve,
	"compra": planning.Purchase, "viagem": planning.Purchase, "sonho": planning.Purchase,
	"divida": planning.Debt, "dividas": planning.Debt, "quitar divida": planning.Debt,
	"investimento": planning.Investment, "investimentos": planning.Investment, "aposentadoria": planning.Investment,
}

// totalWords name the line that sums the others.
var totalWords = map[string]bool{"total": true, "totais": true, "total geral": true, "soma": true}

// layout tells where a sheet keeps each thing.
type layout struct {
	sheet  *table.Sheet
	header table.Row
	rows   []table.Row // after the header
}

// findLayout looks for the first line that has every required column. False
// means that the sheet is about something else.
func findLayout(sheet *table.Sheet, required ...column) (*layout, bool) {
	for index := range sheet.Rows[:min(len(sheet.Rows), maxHeaderSearch)] {
		found := &layout{sheet: sheet, header: sheet.Rows[index], rows: sheet.Rows[index+1:]}
		if !slices.ContainsFunc(required, func(wanted column) bool { return !found.has(wanted) }) {
			return found, true
		}
	}
	return nil, false
}

func (l *layout) has(wanted column) bool { return l.position(wanted) != absent }

func (l *layout) position(wanted column) int {
	for _, name := range wanted {
		position := slices.IndexFunc(l.header.Cells, func(cell table.Cell) bool {
			return table.Fold(cell.Text) == name
		})
		if position != absent {
			return position
		}
	}
	return absent
}
