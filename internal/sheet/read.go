package sheet

import (
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/category"
	"github.com/AF2B/fintrack-domain/money"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

const (
	// maxUnzippedBytes stops a small file that expands without limit.
	maxUnzippedBytes = 64 << 20
	maxLines         = 20_000
	// centTolerance accepts the noise a float64 adds to a decimal amount.
	centTolerance = 1e-3
)

// goalColumns tells the column of each field of a goal.
var goalColumns = map[string]string{
	"name":          headerName,
	"kind":          headerKind,
	"target_cents":  headerTarget,
	"saved_cents":   headerSaved,
	"monthly_cents": headerMonthly,
	"deadline":      headerDeadline,
}

// line is one line of a sheet, with its cells found by header.
type line struct {
	sheet   string
	number  int
	columns map[string]int
	cells   []string
	// from1904 tells that the file counts the days from 1904, not from 1900.
	from1904 bool
}

// Read returns the content of a file. Either sheet may be absent.
//
// Parameters:
//   - input: content of the file
//   - categories: categories of the owner, removed ones included; a budget must have
//     one of them
//   - today: day given to a goal that does not say when it was created
//
// The file is refused as a whole: the error joins one [LineError] per problem.
func Read(
	input io.Reader,
	categories []planning.Category,
	today calendar.Date,
) (content *Content, err error) {
	file, err := excelize.OpenReader(input, excelize.Options{
		RawCellValue:   true,
		UnzipSizeLimit: maxUnzippedBytes,
	})
	if err != nil {
		return nil, &LineError{Column: goalsSheet}
	}
	defer func() { err = errors.Join(err, file.Close()) }()

	goals, goalsErr := readSheet(file, goalsSheet,
		[]string{headerName, headerKind, headerTarget},
		func(l *line) (planning.Goal, error) { return l.goal(today) })
	budgets, budgetsErr := readSheet(file, budgetsSheet,
		[]string{headerCategory, headerMonth, headerLimit},
		func(l *line) (planning.Budget, error) { return l.budget(categories) })
	if err := errors.Join(goalsErr, budgetsErr); err != nil {
		return nil, err
	}
	if len(goals)+len(budgets) == 0 {
		return nil, &LineError{Sheet: goalsSheet, Line: firstLine, Column: goalsSheet}
	}
	return &Content{Goals: goals, Budgets: budgets}, nil
}

// readSheet parses every line that is not blank.
func readSheet[T any](
	file *excelize.File,
	name string,
	required []string,
	parse func(l *line) (T, error),
) ([]T, error) {
	if !slices.Contains(file.GetSheetList(), name) {
		return nil, nil
	}
	rows, err := file.GetRows(name)
	if err != nil {
		return nil, fmt.Errorf("read sheet %s: %w", name, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	if len(rows) > maxLines {
		return nil, &LineError{Sheet: name, Line: maxLines, Column: name}
	}
	columns, err := readHeader(name, rows[0], required)
	if err != nil {
		return nil, err
	}
	properties, err := file.GetWorkbookProps()
	if err != nil {
		return nil, fmt.Errorf("read workbook properties: %w", err)
	}
	from1904 := properties.Date1904 != nil && *properties.Date1904

	items := make([]T, 0, len(rows))
	var problems []error // nil on purpose: almost always empty
	for index, cells := range rows[1:] {
		current := &line{
			sheet: name, number: index + firstLine + 1, columns: columns, cells: cells, from1904: from1904,
		}
		if current.isBlank(required) {
			continue
		}
		item, err := parse(current)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		items = append(items, item)
	}
	return items, errors.Join(problems...)
}

func readHeader(sheet string, cells, required []string) (map[string]int, error) {
	columns := make(map[string]int, len(cells))
	for index, cell := range cells {
		columns[headerKey(cell)] = index
	}
	var missing []error // nil on purpose: almost always empty
	for _, header := range required {
		if _, exists := columns[headerKey(header)]; !exists {
			missing = append(missing, &LineError{Sheet: sheet, Line: firstLine, Column: header})
		}
	}
	return columns, errors.Join(missing...)
}

func headerKey(header string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(header), unit)))
}

// goal leaves an invalid value for the rules of a goal to report.
func (l *line) goal(today calendar.Date) (planning.Goal, error) {
	kind, _ := planning.ParseKind(strings.ToLower(l.cell(headerKind))) //nolint:errcheck // zero is reported below
	input := &planning.GoalInput{
		Name:    l.cell(headerName),
		Kind:    kind,
		Target:  parseAmount(l.cell(headerTarget)),
		Saved:   parseAmount(l.cell(headerSaved)),
		Monthly: parseAmount(l.cell(headerMonthly)),
	}
	if text := l.cell(headerDeadline); text != "" {
		deadline := parseMonth(text, l.from1904)
		input.Deadline = &deadline
	}
	createdOn := today
	if text := l.cell(headerCreated); text != "" {
		createdOn = parseDate(text, l.from1904)
	}
	normalized, err := input.Normalized()
	fields := planning.InvalidFields(err)
	problems := make([]error, 0, len(fields)+1)
	for _, field := range fields {
		problems = append(problems, l.problem(goalColumns[field]))
	}
	if createdOn.IsZero() {
		problems = append(problems, l.problem(headerCreated))
	}
	if len(problems) > 0 {
		return planning.Goal{}, errors.Join(problems...)
	}
	return planning.Goal{GoalInput: *normalized, CreatedOn: createdOn}, nil
}

func (l *line) budget(categories []planning.Category) (planning.Budget, error) {
	id, err := category.Parse(l.cell(headerCategory))
	// A removed category is accepted: the exported file has the budgets it kept.
	isKnown := err == nil &&
		slices.ContainsFunc(categories, func(known planning.Category) bool { return known.ID == id })
	budget := planning.Budget{
		Category: id,
		Month:    parseMonth(l.cell(headerMonth), l.from1904),
		Limit:    parseAmount(l.cell(headerLimit)),
	}
	var problems []error // nil on purpose: almost always empty
	if !isKnown {
		problems = append(problems, l.problem(headerCategory))
	}
	if budget.Month.IsZero() {
		problems = append(problems, l.problem(headerMonth))
	}
	if budget.Limit <= 0 {
		problems = append(problems, l.problem(headerLimit))
	}
	return budget, errors.Join(problems...)
}

func (l *line) problem(column string) error {
	return &LineError{Sheet: l.sheet, Line: l.number, Column: column}
}

// cell returns a trimmed cell. Trailing empty cells are absent from a line.
func (l *line) cell(header string) string {
	index, exists := l.columns[headerKey(header)]
	if !exists || index >= len(l.cells) {
		return ""
	}
	return strings.TrimSpace(l.cells[index])
}

func (l *line) isBlank(headers []string) bool {
	return !slices.ContainsFunc(headers, func(header string) bool { return l.cell(header) != "" })
}

// parseAmount returns -1, which nothing accepts, for what is not a whole number
// of cents. An empty cell is zero.
func parseAmount(text string) money.Cents {
	const invalid = money.Cents(-1)
	if text == "" {
		return 0
	}
	reais, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return invalid
	}
	cents := math.Round(reais * centsPerReal)
	if math.IsNaN(cents) || cents < 0 || cents > float64(money.MaxAmount) ||
		math.Abs(reais*centsPerReal-cents) > centTolerance {
		return invalid
	}
	return money.Cents(cents)
}

// parseMonth accepts "2026-04" and the date Excel turns it into. It returns
// zero, which nothing accepts, for anything else.
//
// Parameters:
//   - text: content of the cell
//   - from1904: date system of the file, which only a date of Excel follows
func parseMonth(text string, from1904 bool) calendar.Month {
	if month, err := calendar.ParseMonth(text); err == nil {
		return month
	}
	return parseDate(text, from1904).Month()
}

// parseDate accepts "2026-04-15" and a date of Excel. It returns zero, which
// nothing accepts, for anything else. The parameters are those of [parseMonth].
func parseDate(text string, from1904 bool) calendar.Date {
	if date, err := calendar.ParseDate(text); err == nil {
		return date
	}
	serial, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return calendar.Date{}
	}
	instant, err := excelize.ExcelDateToTime(serial, from1904)
	if err != nil {
		return calendar.Date{}
	}
	date, err := calendar.ParseDate(calendar.DateOf(instant).String())
	if err != nil {
		return calendar.Date{}
	}
	return date
}
