package hosted

import (
	"context"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
)

// What a round lets in for many organizations is noted first, as each letting in is, so that a
// program that ends right after knows whom to tell (limits.Coming). Visitors wait for the same
// turn to write to the main database, so the notes of many are written at once.

// ahead is what a round did about the note of steps of one before it lets in for it.
type ahead struct{ err error } // why there is none, so that nobody is let in; nil: it is there

// toLetIn says whether somebody waits there who has room. Where that can't be read it says no,
// and the letting in, which reads the same, says why.
func (b *Background) toLetIn(o *orgs.Org) bool {
	may, err := b.o.Main.InForce(o.ID)
	if err != nil {
		return false
	}
	limits := NewLimits(b.o.Main, o.ID, o.Store, o.Work, b.o.Now)
	found := false
	_, err = o.Store.ReleaseWaiting(limits.allows(limits.now(), may).Asking(&found))
	return err == nil && found
}

// noted has the notes of steps of these written, talliesAtOnce in one write, and then does each
// of them, which are those with somebody to let in. From before its note is written until do
// has returned, nobody takes it away. done hears of each how it went. After a stop none is begun.
func (b *Background) noted(ctx context.Context, ids []string, do func(*orgs.Org, *ahead) error, done func(id string, err error)) {
	for some := range slices.Chunk(ids, talliesAtOnce) {
		if ctx.Err() != nil {
			return
		}
		over := make([]func(), len(some))
		for i, id := range some {
			over[i] = b.holdNote(id, func(n *dueNote) *int { return &n.coming })
		}
		refused := b.o.Main.StepsDueOfMany(some, b.now().Add(time.Minute))
		for i, id := range some {
			held := true
			if ctx.Err() == nil {
				err := b.o.Orgs.UseBehind(ctx, id, func(o *orgs.Org) error {
					// A note too many goes here: where nothing waits after all.
					defer func() {
						over[i]()
						held = false
						b.stepsOver(id, o.Store)
					}()
					return do(o, &ahead{refused[id]})
				})
				done(id, err)
			}
			if held {
				over[i]()
			}
		}
	}
}
