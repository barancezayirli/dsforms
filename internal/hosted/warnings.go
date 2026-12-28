package hosted

import (
	"errors"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
)

// toRunner writes to whoever runs the service, and says whether it is done with: one that may
// have arrived is not sent again.
func (b *Background) toRunner(what string, e email) bool {
	if b.o.Accounts == nil {
		return true
	}
	return b.send(what, b.o.Accounts.Contact, e, "whoever runs the service")
}

// send writes to one address, as toRunner does.
func (b *Background) send(what, to string, e email, whose string) bool {
	done := b.o.Work.Begin("email")
	defer done()
	err := b.o.Accounts.mail(to, e, whose)
	if handler.Unsure(err) {
		err = nil
	}
	b.say(what, "", err)
	return err == nil
}

// warn tells whoever runs the service of a trouble, once until it is mended.
func (b *Background) warn(kind string, e email) {
	b.warnOfNew([]string{kind}, func([]int) email { return e })
}

// warnOfNew is one email about those of the troubles that they weren't told of, by their places.
func (b *Background) warnOfNew(kinds []string, write func(untold []int) email) {
	b.onceOfNew(kinds, func(untold []int) bool {
		return b.toRunner("the email about a trouble with Stripe", write(untold))
	})
}

// once sends an email under a name of its own that is noted when it has gone, so that it goes
// out once until the name is forgotten. It says whether it has gone.
func (b *Background) once(kind string, send func() bool) bool {
	return b.onceOfNew([]string{kind}, func([]int) bool { return send() })
}

// onceOfNew sends one email about those of the names that nothing went out under yet, by their
// places, and notes them when it has gone. It says whether all of them are told of.
func (b *Background) onceOfNew(kinds []string, send func(untold []int) bool) bool {
	b.till.warning <- struct{}{}
	defer func() { <-b.till.warning }()
	var untold []int
	var err error
	for n, kind := range kinds {
		var warned bool
		if warned, err = b.o.Main.Warned(kind); err != nil {
			break
		}
		if !warned {
			untold = append(untold, n)
		}
	}
	if err == nil && len(untold) > 0 {
		if !send(untold) {
			return false
		}
		for _, n := range untold {
			err = errors.Join(err, b.o.Main.NoteWarned(kinds[n]))
		}
	}
	b.say("the note of a trouble with Stripe", "", err)
	return err == nil
}

// mended forgets that whoever runs the service was told of a trouble.
func (b *Background) mended(kind string) {
	b.say("the note of a trouble with Stripe", "", b.o.Main.WarningOver(kind))
}

// warningNotes are the troubles that were told of and aren't over, read once for all of a night.
func (b *Background) warningNotes() map[string]time.Time {
	notes, err := b.o.Main.Warnings()
	b.say("the notes of troubles with Stripe", "", err)
	return notes
}

// mendedOf is mended where there is such a note: there is none to take away else.
func (b *Background) mendedOf(notes map[string]time.Time, kind string) {
	if _, told := notes[kind]; told {
		b.mended(kind)
	}
}
