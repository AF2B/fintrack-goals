package planning_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AF2B/fintrack-domain/category"

	"github.com/AF2B/fintrack-goals/internal/planning"
)

func TestBackupValidates(t *testing.T) {
	require.NoError(t, validBackup(t).Validate())
	require.NoError(t, (&planning.Backup{}).Validate())
}

func TestBackupRefusesBrokenItems(t *testing.T) {
	tests := map[string]struct {
		change func(backup *planning.Backup)
		want   string
	}{
		"goal without target":  {func(b *planning.Backup) { b.Goals[0].Target = 0 }, "goals[0]"},
		"repeated goal":        {func(b *planning.Backup) { b.Goals = append(b.Goals, b.Goals[0]) }, "goals[1]"},
		"contribution to none": {func(b *planning.Backup) { b.Contributions[0].GoalID = uuid.New() }, "contributions[0]"},
		"budget without limit": {func(b *planning.Backup) { b.Budgets[0].Limit = 0 }, "budgets[0]"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			backup := validBackup(t)
			test.change(backup)
			err := backup.Validate()
			require.ErrorIs(t, err, planning.ErrInvalid)
			require.ErrorContains(t, err, test.want)
		})
	}
}

func validBackup(t *testing.T) *planning.Backup {
	t.Helper()
	day := month(t, currentMonth).Day(1)
	stored := planning.Goal{GoalInput: *goal(t, 1000, 100, 0, ""), ID: uuid.New(), CreatedOn: day}
	return &planning.Backup{
		Goals:         []planning.Goal{stored},
		Contributions: []planning.Contribution{{ID: uuid.New(), GoalID: stored.ID, Amount: 100, Date: day}},
		Budgets:       []planning.Budget{{Month: month(t, currentMonth), Category: category.Other, Limit: 1}},
	}
}
