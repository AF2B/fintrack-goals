package planning

import (
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/AF2B/fintrack-domain/category"
)

// Backup is everything the service keeps about an owner. Restoring one brings
// back exactly the state it was taken from.
type Backup struct {
	Goals         []Goal         `json:"goals"`
	Contributions []Contribution `json:"contributions"`
	Budgets       []Budget       `json:"budgets"`
}

// Validate checks every item. The error joins one [FieldError] per invalid item,
// such as "goals[3]".
func (b *Backup) Validate() error {
	goals := make(map[uuid.UUID]bool, len(b.Goals))
	var problems []error // nil on purpose: almost always empty

	for index := range b.Goals {
		goal := &b.Goals[index]
		_, err := goal.Normalized()
		if err != nil || goal.ID == uuid.Nil || goals[goal.ID] || goal.CreatedOn.IsZero() {
			problems = append(problems, itemError("goals", index))
		}
		goals[goal.ID] = true
	}
	for index, contribution := range b.Contributions {
		if !goals[contribution.GoalID] || contribution.ID == uuid.Nil || contribution.Date.IsZero() ||
			checkAmount("", contribution.Amount) != nil {
			problems = append(problems, itemError("contributions", index))
		}
	}
	for index, budget := range b.Budgets {
		if budget.Month.IsZero() || budget.Category == (category.ID{}) || checkAmount("", budget.Limit) != nil {
			problems = append(problems, itemError("budgets", index))
		}
	}
	return errors.Join(problems...)
}

func itemError(list string, index int) error {
	return &FieldError{Field: fmt.Sprintf("%s[%d]", list, index)}
}
