package sheet_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/category"
	"github.com/AF2B/fintrack-domain/money"

	"github.com/AF2B/fintrack-goals/internal/planning"
	"github.com/AF2B/fintrack-goals/internal/sheet"
)

var categories = []planning.Category{{ID: category.Other}}

func FuzzWrittenFileReadsBack(f *testing.F) {
	f.Add(int64(100000), int64(5), int64(12345), uint16(9))
	f.Add(int64(money.MaxAmount), int64(money.MaxAmount), int64(1), uint16(0))
	f.Fuzz(func(t *testing.T, target, saved, limit int64, months uint16) {
		deadline := today(t).Month().AddMonths(int(months) % 1000)
		goal := planning.Goal{
			CreatedOn: today(t), Name: "Viagem", Kind: planning.Purchase,
			Target: money.Cents(target), Saved: money.Cents(saved), Deadline: &deadline,
		}
		if _, err := goal.Normalized(); err != nil || limit <= 0 || planning.CheckLimit(money.Cents(limit)) != nil {
			return
		}
		content := &sheet.Content{
			Goals:   []planning.Goal{goal},
			Budgets: []planning.Budget{{Month: deadline, Category: category.Other, Limit: money.Cents(limit)}},
		}

		var file bytes.Buffer
		require.NoError(t, sheet.Write(&file, content))
		read, err := sheet.Read(file.Bytes(), categories, today(t))

		require.NoError(t, err)
		require.Equal(t, content, read)
	})
}

func TestReadAcceptsFilesTypedByHand(t *testing.T) {
	file := newFile(
		t, "Metas",
		[]any{"tipo", "NOME", "Valor alvo", "Prazo"},
		[]any{"Reserva", "Emergência", 1000.5, 46357},
		[]any{},
	)

	content, err := sheet.Read(file.Bytes(), categories, today(t))

	require.NoError(t, err)
	require.Equal(t, money.Cents(100050), content.Goals[0].Target)
	require.Equal(t, "2026-12", content.Goals[0].Deadline.String())
	require.Equal(t, today(t), content.Goals[0].CreatedOn)
	require.Empty(t, content.Budgets)
}

// Excel keeps a date as a number of days, which old versions for Mac count from
// 1904.
func TestReadAcceptsTheDatesOfExcel(t *testing.T) {
	for _, from1904 := range []bool{false, true} {
		file := excelize.NewFile()
		require.NoError(t, file.SetWorkbookProps(&excelize.WorkbookPropsOptions{Date1904: &from1904}))
		require.NoError(t, file.SetSheetName("Sheet1", "Metas"))
		require.NoError(t, file.SetSheetRow("Metas", "A1", &[]any{"Nome", "Tipo", "Valor Alvo", "Prazo", "Criada em"}))
		require.NoError(t, file.SetSheetRow("Metas", "A2", &[]any{
			"Viagem", "Compra", 10,
			time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC),
			time.Date(2025, time.December, 31, 0, 0, 0, 0, time.UTC),
		}))
		written, err := file.WriteToBuffer()
		require.NoError(t, err)

		content, err := sheet.Read(written.Bytes(), categories, today(t))

		require.NoError(t, err)
		require.Equal(t, "2027-03", content.Goals[0].Deadline.String())
		require.Equal(t, "2025-12-31", content.Goals[0].CreatedOn.String())
	}
}

func TestReadReportsEveryProblem(t *testing.T) {
	goals := newFile(
		t, "Metas",
		[]any{"Nome", "Tipo", "Valor Alvo", "Prazo", "Criada em"},
		[]any{"", "x", "y", "z", "w"},
	)
	_, err := sheet.Read(goals.Bytes(), categories, today(t))
	for _, column := range []string{"Nome", "Tipo", "Valor Alvo", "Prazo", "Criada em"} {
		require.ErrorContains(t, err, "Metas line 2: "+column)
	}

	budgets := newFile(
		t, "Envelopes",
		[]any{"Categoria", "Mês", "Alocado"},
		[]any{"moradia", "2026-13", 0},
	)
	_, err = sheet.Read(budgets.Bytes(), categories, today(t))
	for _, column := range []string{"Categoria", "Mês", "Alocado"} {
		require.ErrorContains(t, err, "Envelopes line 2: "+column)
	}
}

// A budget outlives its category, and the file that a person exports has both.
func TestReadAcceptsTheBudgetOfARemovedCategory(t *testing.T) {
	removed := category.Custom(uuid.New())
	budgets := []planning.Budget{{Month: today(t).Month(), Category: removed, Limit: 100}}
	var file bytes.Buffer
	require.NoError(t, sheet.Write(&file, &sheet.Content{Budgets: budgets}))

	read, err := sheet.Read(file.Bytes(), []planning.Category{{ID: removed, Removed: true}}, today(t))

	require.NoError(t, err)
	require.Equal(t, budgets, read.Budgets)
}

func TestReadSkipsTheLineOfTheTotal(t *testing.T) {
	for _, file := range []string{
		"Meta;Valor;Prazo\nViagem;5.000,00;dez/2026\nTotal;5.000,00;\n",
		"Meta;Tipo;Valor\nViagem;Compra;5.000,00\nTOTAL GERAL;;5.000,00\n",
	} {
		content, err := sheet.Read([]byte(file), categories, today(t))
		require.NoError(t, err)
		require.Len(t, content.Goals, 1)
	}

	content, err := sheet.Read([]byte("Categoria;Mês;Limite\noutro;2026-04;100,00\nTotal;;100,00\n"), categories, today(t))
	require.NoError(t, err)
	require.Len(t, content.Budgets, 1)

	content, err = sheet.Read([]byte("Meta;Tipo;Valor\nTotal;Reserva;5.000,00\n"), categories, today(t))
	require.NoError(t, err)
	require.Len(t, content.Goals, 1, "a goal may have that name")
}

// Whoever made the file gives other names to the columns.
func TestReadFilesOfOthers(t *testing.T) {
	const goals = "Minhas metas\nObjetivo;Valor;Guardado;Prazo\n" +
		"Viagem;R$ 5.000,00;1.200,50;dez/2026\n;5.000,00;;\n"
	content, err := sheet.Read([]byte(goals), categories, today(t))
	require.NoError(t, err)
	require.Len(t, content.Goals, 1)
	require.Equal(t, planning.Purchase, content.Goals[0].Kind)
	require.Equal(t, money.Cents(500000), content.Goals[0].Target)
	require.Equal(t, money.Cents(120050), content.Goals[0].Saved)
	require.Equal(t, "2026-12", content.Goals[0].Deadline.String())

	builtins := []planning.Category{{Info: category.Builtins()[0]}}
	content, err = sheet.Read([]byte("month,category,limit\n2026-04,MORADIA,1500.00\n"), builtins, today(t))
	require.NoError(t, err)
	require.Equal(t, []planning.Budget{{
		Month: today(t).Month(), Category: builtins[0].ID, Limit: 150000,
	}}, content.Budgets)
}

func TestReadRefusesOtherFiles(t *testing.T) {
	tests := map[string]*bytes.Buffer{
		"not a file":     bytes.NewBufferString("x"),
		"other sheet":    newFile(t, "Plan1", []any{"Nome"}),
		"missing column": newFile(t, "Metas", []any{"Nome"}),
	}
	for name, file := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := sheet.Read(file.Bytes(), categories, today(t))
			require.ErrorIs(t, err, planning.ErrInvalid)
		})
	}
}

func today(t *testing.T) calendar.Date {
	t.Helper()
	day, err := calendar.ParseDate("2026-04-15")
	require.NoError(t, err)
	return day
}

func newFile(t *testing.T, name string, rows ...[]any) *bytes.Buffer {
	t.Helper()
	file := excelize.NewFile()
	require.NoError(t, file.SetSheetName("Sheet1", name))
	for index, row := range rows {
		cell, err := excelize.CoordinatesToCellName(1, index+1)
		require.NoError(t, err)
		require.NoError(t, file.SetSheetRow(name, cell, &row))
	}
	content, err := file.WriteToBuffer()
	require.NoError(t, err)
	return content
}
