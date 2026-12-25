package sheet

import (
	"errors"
	"fmt"
	"io"

	"github.com/xuri/excelize/v2"

	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/money"
)

const (
	defaultSheet = "Sheet1" // the one a new file is born with
	amountFormat = 4        // built-in format of Excel: #,##0.00

	columnWidth = 22.0
	lastColumn  = 8
)

// styles are the identifiers a file gives to each look of a cell.
type styles struct {
	header, amount int
}

// Write creates a file with a sheet of goals and a sheet of budgets.
func Write(output io.Writer, content *Content) (err error) {
	file := excelize.NewFile()
	defer func() { err = errors.Join(err, file.Close()) }()

	header, headerErr := file.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	amount, amountErr := file.NewStyle(&excelize.Style{NumFmt: amountFormat})
	if err := errors.Join(headerErr, amountErr, file.SetSheetName(defaultSheet, goalsSheet)); err != nil {
		return fmt.Errorf("prepare file: %w", err)
	}
	if _, err := file.NewSheet(budgetsSheet); err != nil {
		return fmt.Errorf("prepare file: %w", err)
	}
	looks := styles{header: header, amount: amount}
	if err := writeRows(file, goalsSheet, goalRows(looks, content)); err != nil {
		return fmt.Errorf("write goals: %w", err)
	}
	if err := writeRows(file, budgetsSheet, budgetRows(looks, content)); err != nil {
		return fmt.Errorf("write budgets: %w", err)
	}
	if err := file.Write(output); err != nil {
		return fmt.Errorf("write file: %w", err)
	}
	return nil
}

func goalRows(looks styles, content *Content) [][]any {
	rows := make([][]any, 0, len(content.Goals)+1)
	rows = append(rows, headerRow(looks, headerNumber, headerName, headerKind,
		headerTarget+unit, headerSaved+unit, headerMonthly+unit, headerDeadline, headerCreated))
	for index := range content.Goals {
		goal := &content.Goals[index]
		rows = append(rows, []any{
			index + 1,
			goal.Name,
			goal.Kind.String(),
			amountCell(looks, goal.Target),
			amountCell(looks, goal.Saved),
			amountCell(looks, goal.Monthly),
			monthText(goal.Deadline),
			goal.CreatedOn.String(),
		})
	}
	return rows
}

func budgetRows(looks styles, content *Content) [][]any {
	rows := make([][]any, 0, len(content.Budgets)+1)
	rows = append(rows, headerRow(looks, headerNumber, headerCategory, headerMonth, headerLimit+unit))
	for index, budget := range content.Budgets {
		rows = append(rows, []any{
			index + 1,
			budget.Category.String(),
			budget.Month.String(),
			amountCell(looks, budget.Limit),
		})
	}
	return rows
}

func writeRows(file *excelize.File, name string, rows [][]any) error {
	stream, err := file.NewStreamWriter(name)
	if err != nil {
		return err
	}
	if err := stream.SetColWidth(1, lastColumn, columnWidth); err != nil {
		return err
	}
	for index, row := range rows {
		cell, err := excelize.CoordinatesToCellName(1, index+firstLine)
		if err != nil {
			return err
		}
		if err := stream.SetRow(cell, row); err != nil {
			return err
		}
	}
	return stream.Flush()
}

func headerRow(looks styles, names ...string) []any {
	row := make([]any, len(names))
	for index, name := range names {
		row[index] = excelize.Cell{StyleID: looks.header, Value: name}
	}
	return row
}

// amountCell writes a number, so that Excel can sum it. Up to [money.MaxAmount]
// a float64 holds every cent.
func amountCell(looks styles, amount money.Cents) excelize.Cell {
	return excelize.Cell{StyleID: looks.amount, Value: float64(amount) / centsPerReal}
}

func monthText(month *calendar.Month) string {
	if month == nil {
		return ""
	}
	return month.String()
}
