package planning

import (
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/AF2B/fintrack-domain/calendar"
	"github.com/AF2B/fintrack-domain/money"
)

const (
	maxNameLength = 100
	// warningMonths is when a deadline starts to ask for attention.
	warningMonths = 3
	// maxProjectedMonths is 50 years: beyond it a projection means nothing.
	maxProjectedMonths = 600
	// lastPayment is the one that the month of the deadline still takes.
	lastPayment int64 = 1
	// maxUnfinished is 99,9%, the largest share below the whole that the pages, with
	// one decimal, do not write as 100%.
	maxUnfinished money.BasisPoints = 9_990
)

// GoalStatus tells how a goal is going, as the API writes it.
type GoalStatus string

// Every status of a goal.
const (
	Completed      GoalStatus = "completed"
	Overdue        GoalStatus = "overdue"
	AtRisk         GoalStatus = "at_risk"
	NeedsAttention GoalStatus = "attention"
	InProgress     GoalStatus = "in_progress"
)

// GoalInput is what a person writes about a goal.
type GoalInput struct {
	Name     string          `json:"name"`
	Kind     Kind            `json:"kind"`
	Target   money.Cents     `json:"target_cents"`
	Saved    money.Cents     `json:"saved_cents"`
	Monthly  money.Cents     `json:"monthly_cents"`
	Deadline *calendar.Month `json:"deadline"`
}

// GoalEdit is the new content of a goal that exists.
type GoalEdit struct {
	GoalInput

	// SeenSaved is the saved amount when the person started to edit. Without it
	// the new amount replaces whatever is stored.
	SeenSaved *money.Cents
}

// Goal is a stored goal.
type Goal struct {
	GoalInput

	ID        uuid.UUID     `json:"id"`
	CreatedOn calendar.Date `json:"created_on"`
}

// Contribution is money a person puts in a goal.
type Contribution struct {
	// ID is chosen by the caller: repeating it changes nothing.
	ID     uuid.UUID     `json:"id"`
	GoalID uuid.UUID     `json:"goal_id"`
	Amount money.Cents   `json:"amount_cents"`
	Date   calendar.Date `json:"date"`
}

// GoalView is a goal with everything derived from it.
type GoalView struct {
	Goal

	Remaining money.Cents       `json:"remaining_cents"`
	Progress  money.BasisPoints `json:"progress_bp"`
	// MonthsLeft is negative after the deadline, and absent without one.
	MonthsLeft *int `json:"months_left"`
	// ProjectedMonth is when the monthly amount completes the goal. It is absent
	// without a monthly amount, or when that takes more than 50 years.
	ProjectedMonth *calendar.Month `json:"projected_month"`
	// RequiredMonthly is what completes the goal in time.
	RequiredMonthly money.Cents `json:"required_monthly_cents"`
	Status          GoalStatus  `json:"status"`
}

// GoalsSummary totals every goal.
type GoalsSummary struct {
	Count     int         `json:"count"`
	Completed int         `json:"completed"`
	AtRisk    int         `json:"at_risk"`
	Target    money.Cents `json:"target_cents"`
	Saved     money.Cents `json:"saved_cents"`
	Remaining money.Cents `json:"remaining_cents"`
	// Monthly leaves out the completed goals.
	Monthly  money.Cents       `json:"monthly_cents"`
	Progress money.BasisPoints `json:"progress_bp"`
}

// Goals is every goal and their totals.
type Goals struct {
	Goals   []GoalView   `json:"goals"`
	Summary GoalsSummary `json:"summary"`
}

// Normalized returns a copy without surrounding spaces, or an error that joins
// one [FieldError] per invalid field. It accepts a past deadline: see
// [GoalInput.CheckPlan].
func (g *GoalInput) Normalized() (*GoalInput, error) {
	normalized := *g
	normalized.Name = strings.TrimSpace(g.Name)
	err := errors.Join(
		checkText("name", normalized.Name, maxNameLength),
		check(g.Kind != 0, "kind"),
		checkAmount("target_cents", g.Target),
		check(g.Saved >= 0 && g.Saved <= g.Target, "saved_cents"),
		check(g.Monthly >= 0 && g.Monthly <= money.MaxAmount, "monthly_cents"),
		check(g.Deadline == nil || !g.Deadline.IsZero(), "deadline"),
	)
	if err != nil {
		return nil, err
	}
	return &normalized, nil
}

// CheckPlan refuses a deadline that is already past and a monthly amount above
// what the deadline asks for. A person who only changes another field of a late
// goal is not asked to move the deadline.
//
// Parameters:
//   - current: month the change is made in
//   - previous: goal before the change, or nil for a new one
func (g *GoalInput) CheckPlan(current calendar.Month, previous *GoalInput) error {
	if g.Deadline == nil || (previous != nil && previous.hasSamePlan(g)) {
		return nil
	}
	left := current.Until(*g.Deadline)
	if left < 0 {
		return &FieldError{Field: "deadline"}
	}
	return check(left == 0 || g.Monthly <= divideUp(g.Target, left), "monthly_cents")
}

// Check refuses what [GoalInput.CheckPlan] refuses, and an edit made without
// seeing a contribution, which it would undo.
//
// The error is [ErrGoalChanged] in the second case.
func (e *GoalEdit) Check(current calendar.Month, previous *GoalInput) error {
	if e.SeenSaved != nil && *e.SeenSaved != previous.Saved {
		return ErrGoalChanged
	}
	return e.CheckPlan(current, previous)
}

// CheckRepeated accepts the content of a request that already recorded the goal.
//
// The error is [ErrAlreadySent] when the content is another one.
func (g *Goal) CheckRepeated(input *GoalInput) error {
	stored, sent := g.GoalInput, *input
	// A pointer only compares addresses, so the deadlines compare by value.
	hasSameDeadline := (stored.Deadline == nil) == (sent.Deadline == nil) &&
		(stored.Deadline == nil || *stored.Deadline == *sent.Deadline)
	stored.Deadline, sent.Deadline = nil, nil
	if stored != sent || !hasSameDeadline {
		return ErrAlreadySent
	}
	return nil
}

// Contribute returns how much of an amount the goal still takes.
//
// The error is [ErrGoalCompleted] when it takes nothing.
func (g *GoalInput) Contribute(amount money.Cents) (money.Cents, error) {
	if err := checkAmount("amount_cents", amount); err != nil {
		return 0, err
	}
	accepted := min(amount, g.Target-g.Saved)
	if accepted == 0 {
		return 0, ErrGoalCompleted
	}
	return accepted, nil
}

func (g *GoalInput) hasSamePlan(other *GoalInput) bool {
	return g.Deadline != nil && *g.Deadline == *other.Deadline &&
		g.Monthly == other.Monthly && g.Target == other.Target
}

// ViewGoals derives the progress of every goal in a month.
func ViewGoals(goals []Goal, current calendar.Month) Goals {
	view := Goals{Goals: make([]GoalView, 0, len(goals))}
	for index := range goals {
		goal := viewGoal(&goals[index], current)
		view.Goals = append(view.Goals, goal)
		view.Summary.add(&goal)
	}
	view.Summary.Progress = progressOf(view.Summary.Saved, view.Summary.Target)
	return view
}

func viewGoal(goal *Goal, current calendar.Month) GoalView {
	view := GoalView{
		Goal:      *goal,
		Remaining: goal.Target - goal.Saved,
		Progress:  progressOf(goal.Saved, goal.Target),
	}
	view.RequiredMonthly = view.Remaining
	if goal.Deadline != nil {
		left := current.Until(*goal.Deadline)
		view.MonthsLeft = &left
		if left > 0 {
			view.RequiredMonthly = divideUp(view.Remaining, left)
		}
	}
	projected := goal.projectedMonths()
	if goal.Monthly > 0 && projected <= maxProjectedMonths {
		month := current.AddMonths(int(projected))
		if view.isDue() && projected <= lastPayment {
			month = current // the payment that completes it is the one of this month
		}
		view.ProjectedMonth = &month
	}
	view.Status = view.status(projected)
	return view
}

// progressOf returns how much of the target is saved. Only what is complete reaches
// the whole: the rounding of the share must not hide what is missing.
func progressOf(saved, target money.Cents) money.BasisPoints {
	progress := money.Share(saved, target)
	if saved < target {
		return min(progress, maxUnfinished)
	}
	return progress
}

// projectedMonths is how long the monthly amount takes. It is zero without one.
func (g *GoalInput) projectedMonths() int64 {
	if g.Monthly == 0 {
		return 0
	}
	return int64(divideUp(g.Target-g.Saved, int(g.Monthly)))
}

// isDue tells whether this is the month of the deadline.
func (v *GoalView) isDue() bool { return v.MonthsLeft != nil && *v.MonthsLeft == 0 }

// status compares months, not days: a goal has until the end of the month of
// its deadline, which takes a last payment.
func (v *GoalView) status(projected int64) GoalStatus {
	switch {
	case v.Remaining == 0:
		return Completed
	case v.MonthsLeft == nil:
		return InProgress
	case *v.MonthsLeft < 0:
		return Overdue
	case projected > max(int64(*v.MonthsLeft), lastPayment):
		return AtRisk
	case *v.MonthsLeft <= warningMonths:
		return NeedsAttention
	default:
		return InProgress
	}
}

func (s *GoalsSummary) add(goal *GoalView) {
	s.Count++
	s.Target += goal.Target
	s.Saved += goal.Saved
	s.Remaining += goal.Remaining
	switch goal.Status {
	case Completed:
		s.Completed++
		return // it takes no more money, whatever its monthly amount is
	case AtRisk, Overdue:
		s.AtRisk++
	case NeedsAttention, InProgress:
	}
	s.Monthly += goal.Monthly
}

// divideUp rounds up: rounding down would leave the last cents behind.
func divideUp(amount money.Cents, parts int) money.Cents {
	divisor := money.Cents(parts)
	return (amount + divisor - 1) / divisor
}
