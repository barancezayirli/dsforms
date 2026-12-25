package hosted

import (
	"context"
	"log"
	"strconv"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/safe"
)

// What has waited for a month is deleted for good, and a payment could have kept it. For an
// organization that may have paid it is therefore deleted only once this night's comparison with
// Stripe has said how it stands, and else in a later night, however long that takes.

const (
	// heldKind is the warning that nothing is deleted for some, and heldNight that of one night,
	// by its day: they are what counts the nights in a row, also over a start.
	heldKind  = "formward.held"
	heldNight = heldKind + "/"
	// toldAfter is after how many such nights in a row whoever runs the service is told.
	toldAfter = 7
)

// compared is what a night's comparison found out.
type compared struct {
	// whole says that all that had a reason to be asked about were.
	whole bool
	// unsettled are those of which it isn't known how they stand all the same.
	unsettled map[string]bool
}

// mayHavePaid says whether there is anything of Stripe about an organization: a customer, a
// subscription, or news that wasn't looked at. Where that can't be read it may have.
func (b *Background) mayHavePaid(organization string) bool {
	if b.o.Till == nil {
		return false
	}
	// The news first: what is looked at meanwhile has left a customer behind.
	news, err := b.o.Main.NewsToLookAt(pay.ACustomer)
	if err != nil {
		return true
	}
	kept, err := b.o.Main.Standing(organization)
	if err != nil || kept.Customer != "" || kept.Subscription != "" {
		return true
	}
	for _, one := range news {
		if one.Organization == organization {
			return true
		}
	}
	return false
}

// settled says whether it is known by tonight's comparison how an organization stands.
func (b *Background) settled(found compared, organization string) (bool, error) {
	if !found.whole || found.unsettled[organization] {
		return false, nil
	}
	news, err := b.o.Main.NewsToLookAt(pay.ACustomer)
	if err != nil {
		return false, err
	}
	kept, err := b.o.Main.Standing(organization)
	if err != nil {
		return false, err
	}
	for _, one := range news {
		if one.Organization == organization || kept.Customer != "" && one.Customer == kept.Customer {
			return false, nil
		}
	}
	return true, nil
}

// dropPutOff deletes what waited too long in those of which it is known now, after what has room
// by now was let in. The others are for another night.
func (b *Background) dropPutOff(ctx context.Context, now time.Time, found compared, putOff []string, sum *night) {
	held := 0
	for _, id := range putOff {
		if ctx.Err() != nil {
			return
		}
		known, err := b.settled(found, id)
		if known {
			err = b.o.Orgs.UseBehind(ctx, id, func(o *orgs.Org) error {
				return safe.Error(func() error {
					limits := NewLimits(b.o.Main, o.ID, o.Store, o.Work, b.o.Now)
					n, err := b.letIn(ctx, limits, limits.copyTally)
					sum.letIn += n
					if err != nil {
						return err
					}
					n, err = o.Store.DropWaiting(now)
					sum.deleted += n
					return err
				})
			})
		} else {
			held++
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("night: organization %s: %v", id, err)
		}
	}
	b.countHeld(now, held > 0)
}

// countHeld keeps in how many nights in a row something was put off, and tells whoever runs the
// service once after a week of them.
func (b *Background) countHeld(now time.Time, held bool) {
	day := now.Unix() / int64(24*60*60)
	night := func(ago int64) string { return heldNight + strconv.FormatInt(day-ago, 10) }
	if !held {
		for ago := range int64(toldAfter) {
			b.mended(night(ago))
		}
		b.mended(heldKind)
		return
	}
	err := b.o.Main.NoteWarned(night(0))
	row := err == nil
	for ago := int64(1); ago < toldAfter && row; ago++ {
		row, err = b.o.Main.Warned(night(ago))
	}
	b.say("the count of the nights that put deleting off", "", err)
	b.mended(night(toldAfter))
	if row {
		b.warn(heldKind, heldEmail())
	}
}

func heldEmail() email {
	return written("Stripe hasn't said how some organizations stand", "Stripe hasn't said how some organizations stand",
		"For a week Stripe could not say each night how some organizations stand. Messages and sign-ups that have waited for a month are not deleted for them meanwhile, since a payment could have kept them.",
		"", "", "See that Stripe can be reached and that STRIPE_KEY is right. The log says what is wrong.")
}
