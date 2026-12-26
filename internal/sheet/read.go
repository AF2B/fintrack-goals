package sheet

import (
	"errors"
	"strings"

	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/category"
	"github.com/AF2B/fintrack-domain/money"
	"github.com/AF2B/fintrack-domain/table"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

// What can be wrong with a whole file, as the person reads it.
const (
	problemUnreadable = "não é uma planilha que o FinTrack consiga abrir"
	problemProtected  = "a planilha tem senha: salve uma cópia sem senha"
	problemTooLong    = "a planilha é longa demais: divida em arquivos menores"
	problemNoHeader   = "nenhuma aba tem metas (nome e valor alvo) nem envelopes (categoria, mês e limite)"
	problemNoContent  = "a planilha não tem metas nem envelopes"
)

// invalidAmount is what nothing accepts.
const invalidAmount = money.Cents(-1)

// Read returns the goals and the budgets of a spreadsheet of any format that
// [table.Read] accepts. The columns are found by their names, on any sheet.
//
// Parameters:
//   - content: content of the file
//   - categories: categories of the owner, removed ones included; a budget must
//     have one of them, by name or by identifier
//   - today: day given to a goal that does not say when it was created
//
// The file is refused as a whole: the error joins one [LineError] per problem.
func Read(
	content []byte,
	categories []planning.Category,
	today calendar.Date,
) (*Content, error) {
	sheets, err := table.Read(content)
	if err != nil {
		return nil, &LineError{Column: fileProblem(err)}
	}
	ids := categoryIDs(categories)
	read := &Content{}
	isKnown := false
	problems := make([]error, 0, len(sheets))
	for index := range sheets {
		// A budget has a month, which no goal has, so it is looked for first.
		if found, exists := findLayout(&sheets[index], categoryColumn, monthColumn, limitColumn); exists {
			isKnown = true
			budgets, err := readBudgets(found, ids)
			read.Budgets = append(read.Budgets, budgets...)
			problems = append(problems, err)
		} else if found, exists := findLayout(&sheets[index], nameColumn, targetColumn); exists {
			isKnown = true
			goals, err := readGoals(found, today)
			read.Goals = append(read.Goals, goals...)
			problems = append(problems, err)
		}
	}

	switch err := errors.Join(problems...); {
	case err != nil:
		return nil, err
	case !isKnown:
		return nil, &LineError{Column: problemNoHeader}
	case len(read.Goals)+len(read.Budgets) == 0:
		return nil, &LineError{Column: problemNoContent}
	default:
		return read, nil
	}
}

func fileProblem(err error) string {
	switch {
	case errors.Is(err, table.ErrProtected):
		return problemProtected
	case errors.Is(err, table.ErrTooLong):
		return problemTooLong
	default:
		return problemUnreadable
	}
}

// categoryIDs finds a category by its identifier, which exported files have, and
// by its name. A removed one gives way to a current one with the same name.
func categoryIDs(categories []planning.Category) map[string]category.ID {
	const keysPerCategory = 2
	ids := make(map[string]category.ID, keysPerCategory*len(categories))
	for _, isRemoved := range []bool{true, false} {
		for _, known := range categories {
			if known.Removed == isRemoved && known.Label != "" {
				ids[categoryKey(known.Label)] = known.ID
			}
		}
	}
	for _, known := range categories {
		ids[known.ID.String()] = known.ID
	}
	return ids
}

// categoryKey keeps a name that has only symbols, such as an emoji.
func categoryKey(label string) string {
	if folded := table.Fold(label); folded != "" {
		return folded
	}
	return strings.TrimSpace(label)
}

// line is one line of a sheet.
type line struct {
	*layout

	row *table.Row
}

func (l *line) cell(wanted column) table.Cell { return l.row.Cell(l.position(wanted)) }

// problem names the column as the file does, or by its usual name when the file
// does not have it.
func (l *line) problem(wanted column, usual string) error {
	name := l.header.Cell(l.position(wanted)).Text
	if name == "" {
		name = usual
	}
	return &LineError{Sheet: l.sheet.Name, Line: l.row.Number, Column: name}
}

func (l *line) isBlank(columns ...column) bool {
	for _, wanted := range columns {
		if l.cell(wanted).Text != "" {
			return false
		}
	}
	return true
}

// isTotal recognizes the line that sums the others: it has a word for that, and
// nothing else that a goal or a budget has.
//
// Parameters:
//   - named: column that has the word
//   - others: columns that a sum leaves blank
func (l *line) isTotal(named column, others ...column) bool {
	return totalWords[table.Fold(l.cell(named).Text)] && l.isBlank(others...)
}

func readGoals(found *layout, today calendar.Date) ([]planning.Goal, error) {
	amounts := found.sheet.AmountsOf(
		found.position(targetColumn), found.position(savedColumn), found.position(monthlyColumn))
	reader := goalReader{
		amounts:   amounts,
		deadlines: found.sheet.DatesOf(found.position(deadlineColumn)),
		creations: found.sheet.DatesOf(found.position(createdColumn)),
		today:     today,
	}
	goals := make([]planning.Goal, 0, len(found.rows))
	var problems []error // nil on purpose: almost always empty
	for index := range found.rows {
		current := &line{layout: found, row: &found.rows[index]}
		if current.isBlank(nameColumn, kindColumn) || current.isTotal(nameColumn, kindColumn, deadlineColumn) {
			continue // nothing, or the sum of the others
		}
		goal, err := reader.read(current)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		goals = append(goals, goal)
	}
	return goals, errors.Join(problems...)
}

// goalReader holds what the lines of the goals share.
type goalReader struct {
	amounts              table.Amounts
	deadlines, creations table.Dates
	today                calendar.Date
}

// read leaves an invalid value for the rules of a goal to report.
func (g *goalReader) read(current *line) (planning.Goal, error) {
	input := &planning.GoalInput{
		Name:    current.cell(nameColumn).Text,
		Kind:    kindOf(current),
		Target:  amountOf(g.amounts, current.cell(targetColumn)),
		Saved:   amountOf(g.amounts, current.cell(savedColumn)),
		Monthly: amountOf(g.amounts, current.cell(monthlyColumn)),
	}
	hasDeadline := true
	if cell := current.cell(deadlineColumn); cell.Text != "" {
		var deadline calendar.Month
		deadline, hasDeadline = g.deadlines.ParseMonth(cell)
		input.Deadline = &deadline
	}
	createdOn, hasCreation := g.today, true
	if cell := current.cell(createdColumn); cell.Text != "" {
		createdOn, hasCreation = g.creations.Parse(cell)
	}

	normalized, err := input.Normalized()
	fields := planning.InvalidFields(err)
	problems := make([]error, 0, len(fields)+1)
	for _, field := range fields {
		problems = append(problems, goalProblem(current, field))
	}
	if !hasDeadline && len(problems) == 0 {
		problems = append(problems, current.problem(deadlineColumn, headerDeadline))
	}
	if !hasCreation {
		problems = append(problems, current.problem(createdColumn, headerCreated))
	}
	if len(problems) > 0 {
		return planning.Goal{}, errors.Join(problems...)
	}
	return planning.Goal{GoalInput: *normalized, CreatedOn: createdOn}, nil
}

// kindOf reads the kind of a goal. In a file without that column, every goal is
// something to buy: the person can change it later.
func kindOf(current *line) planning.Kind {
	if !current.has(kindColumn) {
		return planning.Purchase
	}
	return kindWords[table.Fold(current.cell(kindColumn).Text)]
}

// goalProblem names the column of a field of a goal.
func goalProblem(current *line, field string) error {
	switch field {
	case "name":
		return current.problem(nameColumn, headerName)
	case "kind":
		return current.problem(kindColumn, headerKind)
	case "saved_cents":
		return current.problem(savedColumn, headerSaved)
	case "monthly_cents":
		return current.problem(monthlyColumn, headerMonthly)
	case "deadline":
		return current.problem(deadlineColumn, headerDeadline)
	default:
		return current.problem(targetColumn, headerTarget)
	}
}

func readBudgets(found *layout, ids map[string]category.ID) ([]planning.Budget, error) {
	amounts := found.sheet.AmountsOf(found.position(limitColumn))
	months := found.sheet.DatesOf(found.position(monthColumn))
	budgets := make([]planning.Budget, 0, len(found.rows))
	var problems []error // nil on purpose: almost always empty
	for index := range found.rows {
		current := &line{layout: found, row: &found.rows[index]}
		if current.isBlank(categoryColumn, monthColumn) || current.isTotal(categoryColumn, monthColumn) {
			continue // nothing, or the sum of the others
		}
		month, hasMonth := months.ParseMonth(current.cell(monthColumn))
		if !hasMonth {
			problems = append(problems, current.problem(monthColumn, headerMonth))
		}
		name := current.cell(categoryColumn).Text
		id, isKnown := ids[name]
		if !isKnown {
			id, isKnown = ids[categoryKey(name)]
		}
		if !isKnown {
			problems = append(problems, current.problem(categoryColumn, headerCategory))
		}
		limit := amountOf(amounts, current.cell(limitColumn))
		if limit <= 0 {
			problems = append(problems, current.problem(limitColumn, headerLimit))
		}
		budgets = append(budgets, planning.Budget{Category: id, Month: month, Limit: limit})
	}
	return budgets, errors.Join(problems...)
}

// amountOf returns [invalidAmount] for what is not a whole number of cents. An
// empty cell is zero.
func amountOf(amounts table.Amounts, cell table.Cell) money.Cents {
	if cell.Text == "" {
		return 0
	}
	amount, valid := amounts.Parse(cell)
	if !valid || amount < 0 {
		return invalidAmount
	}
	return amount
}
