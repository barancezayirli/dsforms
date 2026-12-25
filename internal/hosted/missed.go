package hosted

import (
	"slices"
	"strconv"
	"strings"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// What is told of a turn that was missed: Stripe turned the month before it could be told what
// an owner had chosen. What was wanted is held against what began, and all that differs stands
// in one email: what is noted for the next 1st instead, and what could not be brought back.

// tellMissed tells of a ChangeLate: whoever runs the service, and each owner, each once. done is
// false while an email is still to go out.
func (b *Background) tellMissed(change service.PaidChange, organization string, sub pay.Subscription) (done bool, err error) {
	if b.o.Accounts == nil {
		return true, nil
	}
	of, err := b.o.Main.Organization(organization)
	if err != nil {
		return false, err
	}
	plans, err := b.o.Main.Plans()
	if err != nil {
		return false, err
	}
	extras, err := b.o.Main.Extras()
	if err != nil {
		return false, err
	}
	members, err := b.o.Main.Members(organization)
	if err != nil {
		return false, err
	}
	root, ok := urlsafe.Root(organization)
	if !ok {
		return false, service.ErrNotFound
	}
	t := terms{plans: plans}
	wish, had, next := change.Before, change.Held, change.After
	if next == nil {
		next = had
	}
	was, is, wanted := t.planOf(had), t.planOf(next), t.planOf(wish)
	var stopping, gone []string
	for _, x := range extras {
		if hasProduct(had, x.Product) && !hasProduct(next, x.Product) {
			stopping = append(stopping, handler.Unmarked(x.Name))
		}
		if hasProduct(wish, x.Product) && !hasProduct(next, x.Product) && !hasProduct(had, x.Product) {
			gone = append(gone, handler.Unmarked(x.Name))
		}
	}
	lower, lost := is.ID != was.ID, wanted.ID != is.ID
	late := lower || len(stopping) > 0
	name := handler.Isolate(letter.NameInASentence(of.Name))
	missed := change.Turn.UTC()
	const couldNotReach = "We could not reach our payment provider in time, so "

	var says []string
	var named string // what was wanted, for whoever runs the service
	if late {
		following := sub.PaidUntil.UTC()
		var first, then string
		switch stops := sqlfile.List(stopping); {
		case lower && len(stopping) > 0:
			named = handler.Unmarked(wanted.Name) + ", without " + stops
			first, then = name+" was to go down to "+handler.Unmarked(is.Name)+" and "+stops+" was to stop on "+handler.Day(missed), "It changes on "
		case lower:
			named = handler.Unmarked(is.Name)
			first, then = name+" was to go down to "+named+" on "+handler.Day(missed), "It goes down on "
		default:
			named = stops
			first, then = stops+" was to stop for "+name+" on "+handler.Day(missed), "It stops on "
		}
		says = []string{first + ".", couldNotReach + missed.Format("January") + " was charged as before.", then + handler.Day(following) + " now."}
	}
	ended := ""
	if sub.State == pay.Ended {
		ended = "your plan has ended and "
	}
	switch {
	case lost && late:
		says = append(says, "The plan that was chosen last could not be put back: it is on the "+handler.Unmarked(is.Name)+" plan now.")
	case lost:
		says = []string{name + " chose before " + handler.Day(missed) + " to go on with a plan.",
			couldNotReach + ended + "it is on the " + handler.Unmarked(is.Name) + " plan now."}
	}
	stopped := sqlfile.List(gone)
	switch {
	case len(gone) > 0 && !late && !lost:
		says = []string{handler.Isolate(sender.OneLine(of.Name, sender.BreaksOrTurns)) + " chose before " + handler.Day(missed) + " to keep " + stopped + ".",
			couldNotReach + "it stopped as was noted before, and nothing is charged for it.", "You can add it again on the page of your plan."}
	case len(gone) > 0:
		says = append(says, stopped+" stopped as was noted before, and nothing is charged for it.")
	}

	key := "formward.late/" + organization + "/" + strconv.FormatInt(change.Turn.Unix(), 10)
	var runner, owner email
	switch {
	case late:
		var charged pay.Money
		for _, one := range had {
			charged.Amount, charged.Currency = charged.Amount+one.Sum.Amount, one.Sum.Currency
		}
		if lost || len(gone) > 0 {
			named += "; not brought back: " + strings.Join(slices.Concat(lostPlan(lost, wanted.Name), gone), ", ")
		}
		says = append(says, "Write to "+b.o.Accounts.Contact+" and we will put this right.")
		const title = "Your plan changes a month later"
		runner, owner = lateRunnerEmail(organization, of.Name, named, missed, charged), written(title, title, strings.Join(says, " "), "", "", "")
	default:
		title := "Your plan could not be kept"
		if lost {
			says = append(says, "You can choose a plan again on the page of your plan.")
			note := ""
			if ended != "" {
				note = " The plan has ended."
			}
			runner = lostRunnerEmail(organization, of.Name, missed, note)
		} else {
			title, runner = stopped+" could not be kept", goneRunnerEmail(organization, of.Name, stopped, missed)
		}
		owner = written(title, title, strings.Join(says, " "), "See your plan", b.o.Accounts.at(root+"/admin/plan"), "")
	}
	return b.tellOfATurn(key, "a choice that came too late", runner, owner, members), nil
}

func lostPlan(lost bool, name string) []string {
	if !lost {
		return nil
	}
	return []string{"the " + handler.Unmarked(name) + " plan"}
}
