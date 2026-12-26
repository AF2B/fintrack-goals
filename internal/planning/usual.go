package planning

import (
	"cmp"
	"slices"

	"github.com/AF2B/fintrack-domain/category"
	"github.com/AF2B/fintrack-domain/money"
)

// UsualMonths is how many months tell what a person usually spends: enough to
// soften an odd one, and few enough to follow a change of habits.
const UsualMonths = 3

// Usual is what a person spends in a common month.
type Usual struct {
	// Months is how many months the averages come from.
	Months     int             `json:"months"`
	Categories []UsualSpending `json:"categories"`
}

// UsualSpending is the average of a category.
type UsualSpending struct {
	Category category.ID `json:"category"`
	Average  money.Cents `json:"average_cents"`
}

// NewUsual averages the spending of some months. A month without any spending is
// from before the person used the ledger, and does not count. Cents that do not
// divide are left out.
func NewUsual(months []Spending) Usual {
	totals := make(Spending)
	usual := Usual{}
	for _, spending := range months {
		if len(spending) == 0 {
			continue
		}
		usual.Months++
		for id, spent := range spending {
			totals[id] += spent
		}
	}
	usual.Categories = make([]UsualSpending, 0, len(totals))
	for id, total := range totals {
		usual.Categories = append(usual.Categories, UsualSpending{
			Category: id, Average: total / money.Cents(usual.Months),
		})
	}
	slices.SortFunc(usual.Categories, func(left, right UsualSpending) int {
		return cmp.Compare(left.Category.String(), right.Category.String())
	})
	return usual
}
