package hosted

// The emails that go to many, each once: new terms and another text about privacy to everybody
// with an account, a company that newly helps to run the service and a text of whoever runs it
// to owners. internal/service keeps who is left; the program that runs sends them, one after
// another and beside all else it does, since thousands take hours.

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/date"
	"github.com/barancezayirli/formward/internal/legal"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

const (
	day = 24 * time.Hour
	// Somebody is told of new terms or another text this long before its day at the most, as
	// the terms say, and legal.NoticeDays before at the least.
	toldAhead = 60 * day
	notice    = legal.NoticeDays * day
	// A company that newly helps begins this long after it is noted: the same day for every
	// owner, and the notice also for whom an email reaches some nights later.
	helperAhead = 35 * day
)

// holdsFrom is the day from which something holds for somebody who was told at told: its own
// day, and never less than the notice after the email, in whole days.
func holdsFrom(from, told time.Time) time.Time {
	soonest := told.UTC().Add(notice + day - time.Nanosecond).Truncate(day)
	if soonest.After(from) {
		return soonest
	}
	return from
}

// noteAnnouncements notes what the program is started with that is new to somebody. A text about
// privacy that comes sooner than the notice is said in the log, as it is noted.
func (b *Background) noteAnnouncements() error {
	main, now := b.o.Main, b.now()
	due := func(p legal.Page) bool { return !p.From.After(now.Add(toldAhead)) }
	var failed []error
	// The terms stand first, and the text about privacy after them.
	if len(b.o.Texts) > 1 {
		terms, privacy := b.o.Texts[0], b.o.Texts[1]
		noted := false
		failed = append(failed, main.NoteTerms(terms.Version, due(terms)),
			main.NotePrivacy(service.Seen{Name: privacy.Version, Begins: privacy.From, Noted: &noted,
				Text: "It holds from " + date.WithYear(privacy.From) + ". In short: " + privacy.Changed}, due(privacy)))
		if noted && privacy.From.Before(holdsFrom(time.Time{}, now)) {
			log.Printf("telling: the text about privacy holds from %s, which is less than %d days ahead: whoever has an account is told too late",
				date.WithYear(privacy.From), legal.NoticeDays)
		}
	}
	if b.o.Helpers != nil {
		helpers := make([]service.Seen, len(b.o.Helpers))
		begins := now.Add(helperAhead)
		for i, one := range b.o.Helpers {
			helpers[i] = service.Seen{Name: one.Name, Begins: begins, Text: one.Name + " (" + one.Place + "): " + one.For +
				". It begins on " + date.WithYear(begins) + "."}
		}
		failed = append(failed, main.NoteHelpers(helpers))
	}
	return errors.Join(failed...)
}

// tellMany sends, beside whoever asks for it, the emails to many that are due and were not tried
// more than tried times. Only one such pass of a kind goes on at a time.
func (b *Background) tellMany(ctx context.Context, tried int) {
	if b.o.Accounts == nil {
		return
	}
	busy := &b.telling[0]
	if tried > 0 {
		busy = &b.telling[1]
	}
	if !busy.CompareAndSwap(false, true) {
		return
	}
	b.o.Work.Go("", func() {
		defer busy.Store(false)
		if err := b.noteAnnouncements(); err != nil {
			log.Printf("telling: %v", err)
		}
		told := pass{late: map[string]bool{}, unreached: map[string]bool{}}
		defer told.say()
		var after service.Announcement
		for ctx.Err() == nil {
			due, err := b.o.Main.AnnouncementsDue(tried, after)
			if err != nil {
				log.Printf("telling: %v", err)
			}
			if len(due) == 0 {
				return
			}
			for _, one := range due {
				if ctx.Err() != nil {
					return
				}
				if err := b.tellOneOfMany(one, tried, told); err != nil {
					log.Printf("telling: user %s: %v", one.User, err)
				}
				after = one
			}
		}
	})
}

// pass is what one pass of the emails to many has to say at its end: the ids of the people whom
// something was told too late, and of those whose address was given up.
type pass struct{ late, unreached map[string]bool }

// say writes it into the log, without an address.
func (p pass) say() {
	if n := len(p.late); n > 0 {
		log.Printf("telling: %s told less than %d days before what the email says begins", sender.Counted(n, "person was", "people were"), legal.NoticeDays)
	}
	if n := len(p.unreached); n > 0 {
		log.Printf("telling: %s could not be told, since the mail server refused the address %d times; whoever has something to accept is asked in the app all the same",
			sender.Counted(n, "person", "people"), store.SendTries)
	}
}

// tellOneOfMany sends one of them, as any email that goes out by itself once.
func (b *Background) tellOneOfMany(one service.Announcement, tried int, told pass) error {
	return b.tellOnce(b.o.Work, "an announcement", onceEmail{
		claim: func() (bool, error) { return b.o.Main.ClaimAnnouncement(one, b.now().Add(store.SendingFor), tried) },
		write: func() (string, email, bool, error) {
			// In whole seconds, as it is kept: the email, the page and the asking go by one moment.
			one.Written = b.now().Truncate(time.Second)
			to, so, err := b.o.Main.AnnouncedTo(one)
			return to, b.announcementEmail(one), so, err
		},
		settle:  func() error { return b.o.Main.SettleAnnouncement(one) },
		unclaim: func() error { return b.o.Main.UnclaimAnnouncement(one) },
		sent: func() error {
			// Of what has a day of its own, the subject keeps it.
			if begins, err := time.Parse(time.DateOnly, one.Subject); err == nil && one.Kind != service.NewText && one.Written.Add(notice).After(begins) {
				told.late[one.User] = true
			}
			return b.o.Main.AnnouncementSent(one)
		},
		failed: func() (int, error) {
			givenUp, err := b.o.Main.AnnouncementFailed(one)
			if givenUp > 0 {
				told.unreached[one.User] = true
			}
			return givenUp, err
		},
	}, "user "+one.User)
}

// announcementEmail is the email of one announcement, as it is written at n.Written. Of a kind
// that isn't known there is none, and nobody is sent one (AnnouncedTo).
func (b *Background) announcementEmail(n service.Announcement) email {
	a := b.o.Accounts
	switch n.Kind {
	case service.NewTerms:
		terms := b.o.Texts[0]
		from := holdsFrom(terms.From, n.Written)
		return withTexts(written("Our terms change on "+date.Day(from), "Our terms change",
			"The new terms hold for you from "+date.WithYear(from)+". In short: "+terms.Changed, "Read them", a.at("/terms"),
			"You don't agree? You can leave free of charge, before that day or after it."), legal.WithTerms(b.o.Texts, n.Accepted)...)
	case service.NewPrivacy:
		return written("Our page about privacy changes", "Our page about privacy changes", n.Text, "Read it", a.at("/privacy"), "")
	case service.NewHelper:
		return written("Another company will help us", "Another company will help us", n.Text, "See all of them", a.at("/data"), "")
	case service.NewText:
		// What whoever runs the service wrote, as it was written: nothing in it becomes a link.
		e := written(n.Subject, n.Subject, "", "", "", "")
		e.subject, e.Theirs = n.Subject, true
		e.Body = []letter.Span{{Text: n.Text}}
		return e
	}
	return email{}
}

// withTexts is an email that has legal texts in full after all else it says, so that its button
// stands before the long text: their plain texts, with it known which paragraphs are headings.
func withTexts(e email, pages ...legal.Page) email {
	var parts []string
	for _, page := range pages {
		if page.Text == "" {
			continue
		}
		headings := append(page.Headings(), page.Title)
		for _, one := range strings.Split(strings.TrimSpace(page.Text), "\n\n") {
			if slices.Contains(headings, one) {
				e.LongHeadings = append(e.LongHeadings, len(parts))
			}
			parts = append(parts, one)
		}
	}
	e.Long, e.LongOwn = strings.Join(parts, "\n\n"), true
	return e
}

// mailTerms sends somebody who is new, and gets no email to confirm their address, the terms
// that they accepted, so that they have a copy.
func (a *Accounts) mailTerms(u access.User) {
	a.Work.Go("email", func() {
		e := withTexts(written("Our terms, as you accepted them", "Our terms", "Here is your copy of the terms you accepted.", "", "", ""), a.terms())
		if err := a.mail(u.Username, e, "user "+u.ID); err != nil {
			log.Printf("an email of an account was not sent: %v", err)
		}
	})
}
