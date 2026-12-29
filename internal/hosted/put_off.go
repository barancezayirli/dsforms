package hosted

import (
	"context"
	"log"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/safe"
)

// What has waited for a month is deleted for good, and a payment could have kept it. What is kept
// here of who paid may be older than the payment, as after a folder was put back. So with Stripe
// nothing that waits is deleted before this night's list of Stripe was read, and else in a later
// night, however long that takes.

const (
	// heldKind is the warning that nothing could be deleted, and heldSince the note of since when.
	heldKind  = "formward.held"
	heldSince = heldKind + "/since"
	// toldAfter is after how many days of it whoever runs the service is told.
	toldAfter = 7
)

// compared is what a night's comparison found out.
type compared struct {
	// listed says that the list of Stripe's subscriptions was read whole.
	listed bool
	// notes are those of the troubles with Stripe, as they were when it began.
	notes map[string]time.Time
	// unsettled are those that the list names, or that are kept as paying, of which it isn't
	// known how they stand all the same.
	unsettled map[string]bool
}

// dropPutOff deletes what waited too long in those of which it is known now, after what has room
// by now was let in. The others are for another night.
func (b *Background) dropPutOff(ctx context.Context, now time.Time, found compared, putOff []string, sum *night) {
	for _, id := range putOff {
		if ctx.Err() != nil {
			return
		}
		var err error
		if found.listed && !found.unsettled[id] {
			err = b.dropWaiting(ctx, now, id, sum)
		}
		if err != nil && ctx.Err() == nil {
			var f failures // a panic here too is said by its type
			f.add("", err)
			log.Printf("night: organization %s: %v", id, f.err())
		}
	}
	b.countHeld(now, !found.listed, found.notes)
}

// dropWaiting deletes what waited too long in one, unless there is news of it that nobody has
// looked at: it may have paid since the list was read. The news is read first, so that what was
// looked at meanwhile is let in before anything is deleted.
func (b *Background) dropWaiting(ctx context.Context, now time.Time, organization string, sum *night) error {
	kept, err := b.o.Main.Standing(organization)
	if err != nil {
		return err
	}
	named, err := b.o.Main.NamedInNews(organization, kept.Customer, kept.Subscription)
	if err != nil || named {
		return err
	}
	return b.o.Orgs.UseBehind(ctx, organization, func(o *orgs.Org) error {
		return safe.Error(func() error {
			limits := NewLimits(b.o.Main, o.ID, o.Store, o.Work, b.o.Now)
			n, err := b.letIn(ctx, limits, limits.copyTally, nil)
			sum.letIn += n
			if err != nil {
				return err
			}
			n, err = o.Store.DropWaiting(now)
			sum.deleted += n
			return err
		})
	})
}

// countHeld keeps since when no night could delete what waits, and tells whoever runs the service
// once when that is a week. Days without a night are days all the same.
func (b *Background) countHeld(now time.Time, held bool, notes map[string]time.Time) {
	if !held {
		b.mendedOf(notes, heldSince)
		b.mendedOf(notes, heldKind)
		return
	}
	since, is := notes[heldSince]
	if !is {
		b.say("the note of since when nothing is deleted", "", b.o.Main.NoteWarned(heldSince))
		return
	}
	day := func(t time.Time) int64 { return t.Unix() / int64(24*60*60) }
	if _, told := notes[heldKind]; !told && day(now)-day(since) >= toldAfter {
		b.warn(heldKind, heldEmail())
	}
}

func heldEmail() email {
	return written("Stripe's list couldn't be read for a week", "Stripe's list couldn't be read for a week",
		"For seven days no night could read Stripe's list of subscriptions. Messages and sign-ups that have waited for a month are not deleted meanwhile, since a payment could have kept them.",
		"", "", "See that Stripe can be reached and that STRIPE_KEY is right. The log says what is wrong.")
}
