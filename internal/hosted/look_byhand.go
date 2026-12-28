package hosted

import (
	"errors"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// byHand tells whoever runs the service, once for each, of subscriptions of an organization that
// somebody made at Stripe by a mistake that only they can mend: one for nothing that was ever
// sold here, and one that names no organization, so that who pays for it gets nothing. named are
// those that name an organization. The organization's customers are the one that is kept and
// those that something of ours was bought on: another one that merely names it counts for
// nothing. unnamedOf are those of a customer that name none. Nothing is changed.
func (b *Background) byHand(organization, customer string, named []pay.Subscription,
	unnamedOf func(customer string) ([]pay.Subscription, error)) error {
	customers := []string{customer}
	var odd []madeByHand
	for _, one := range named {
		if one.Organization != organization {
			continue
		}
		some, _, err := b.o.Main.Sold(one.Prices)
		if err != nil {
			return err
		}
		if some {
			customers = append(customers, one.Customer)
		} else {
			odd = append(odd, madeByHand{one, false})
		}
	}
	slices.Sort(customers)
	customers = slices.DeleteFunc(slices.Compact(customers), func(c string) bool { return c == "" })
	for _, c := range customers {
		unnamed, err := unnamedOf(c)
		if err != nil {
			return err
		}
		for _, one := range unnamed {
			some, _, err := b.o.Main.Sold(one.Prices)
			if err != nil {
				return err
			}
			odd = append(odd, madeByHand{one, some})
		}
	}
	for _, one := range odd {
		if one.State != pay.Ended && slices.Contains(customers, one.Customer) {
			b.once("formward.byhand/"+one.ID, func() bool {
				return b.toRunner("the email about a subscription that was made by hand", byHandEmail(organization, one.sold))
			})
		}
	}
	return nil
}

// madeByHand is one of them, and whether it is for something that is sold here: else its
// product says nothing of what it gives.
type madeByHand struct {
	pay.Subscription
	sold bool
}

func byHandEmail(organization string, sold bool) email {
	title := "A subscription for nothing that is sold here"
	what := "An organization's customer at Stripe has a subscription for a product without the settings of this service. Nothing was changed, and it gives the organization nothing."
	then := "End it in Stripe, or give its product the settings. The organization:"
	if sold {
		title = "A subscription that names no organization"
		what = "An organization's customer at Stripe has a subscription that names no organization. Nothing was changed, and it gives the organization nothing."
		then = "End it in Stripe. The organization:"
	}
	e := written(title, title, what, "", "", then)
	e.Body = []letter.Span{{Text: organization}}
	return e
}

// sold are those that can be taken over: all they are for is or was sold here.
func (b *Background) sold(all []pay.Subscription) (out []pay.Subscription, err error) {
	for _, one := range all {
		_, whole, err := b.o.Main.Sold(one.Prices)
		if err != nil {
			return nil, err
		}
		if whole {
			out = append(out, one)
		}
	}
	return out, nil
}

// givenAway settles an organization as one without a plan where the subscription that it had is
// another one's by now, one that is here. Nothing is paid back, and whoever runs the service is
// told once: the email is noted as owed before anything is settled, since no look comes here
// again. Where it names one that nobody knows nothing changes.
func (b *Background) givenAway(organization string, s pay.Subscription, asked time.Time) error {
	if moved, err := b.another(organization, s); err != nil || !moved {
		return err
	}
	if err := b.noteForRunner(organization, s.ID, theGiven, theGiven); err != nil {
		return err
	}
	defer b.tellByHand() // after the settling, which doesn't wait for the mail
	ended := s
	ended.State, ended.EndedAt = pay.Ended, asked
	err := b.settleDue(organization, ended, service.PaidChange{}, asked)
	if errors.Is(err, service.ErrNotFound) {
		return nil // it is being deleted
	}
	if err == nil {
		b.letInNow(organization)
	}
	return err
}

// givenEmail names the two organizations by our ids of them.
func givenEmail(organization, subscription string) email {
	e := written("A subscription was given to another organization", "A subscription was given to another organization",
		"At Stripe, the subscription of an organization names another one now. The first one has no subscription any more and is on the first plan. Nothing at Stripe was changed, and nothing was paid back.",
		"", "", "The organization that had it, and its id at Stripe:")
	e.Body = []letter.Span{{Text: organization + "\n" + subscription}}
	return e
}
