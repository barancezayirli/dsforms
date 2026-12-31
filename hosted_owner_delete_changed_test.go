package main

import (
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The page of a deletion that is open while something changes (T68 of phase 6): the reason, the clock of the computer, and
// who runs the service. What is expected comes from LCH-R12, LCH-R13 and the design's E10 and E11, with what was decided
// at the review of the task. The driver is in hosted_owner_delete_test.go.

const (
	// reasonChanged is over the question where the page that was answered showed another reason.
	reasonChanged = "The reason was changed while this page was open. Read it again before you decide."
	newerReason   = "It sent spam again."
)

// ofEach does the same for an organization, which is Acme, and for an account, which is Mia's.
func ofEach(t *testing.T, do func(t *testing.T, h *hosted, box *postbox.Box, what, id string)) {
	t.Helper()
	for _, what := range []string{anOrganization, anAccount} {
		t.Run("of an "+what, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			do(t, h, box, what, map[string]string{anOrganization: h.acme, anAccount: h.mia.ID}[what])
		})
	}
}

// yesOf is what the yes of a page would send, with the right password.
func (v *visitor) yesOf(page answer) (path string, form url.Values) {
	v.t.Helper()
	button := yesAll
	if page.buttonOf(button) == nil {
		button = yesAccount
	}
	return v.fills(page, button, typing{herPassword: theirPassphrase})
}

// answersAs sends what a page would have sent, and gives the page after it.
func (v *visitor) answersAs(path string, form url.Values) answer {
	v.t.Helper()
	return plainly(v.lands(v.post(path, maps.Clone(form))))
}

// isAskedAnew fails unless a yes came to nothing because the reason is another one: all is there, nobody is told, the log
// has it as refused, and the question stands there again with the reason of now.
func (h *hosted) isAskedAnew(t *testing.T, how, id, was string, from int, box *postbox.Box, a answer) {
	t.Helper()
	must(t, a, http.StatusOK).saysAll(t, "LCH-R12 "+how, reasonChanged, newerReason, herPassword, "The question is open until ")
	a.saysNone(t, "LCH-R12 "+how, theyAsked, "You can close this page.", handler.NotCurrentPassword)
	if a.buttonOf(toKeepIt) == nil || a.buttonOf(yesAll) == nil && a.buttonOf(yesAccount) == nil {
		t.Errorf("LCH-R12 %s the question can't be answered: %.400s", how, a.reads())
	}
	h.looksAtOwed()
	if now := h.everybody(); now != was {
		t.Fatalf("LCH-R12 %s there is\n%s\nof\n%s", how, now, was)
	}
	if lines := h.linesOf(from, id); !slices.Equal(lines, []string{didDelete + "|" + service.EndRefused}) {
		t.Errorf("LCH-R13 %s the log has %q, want one yes that was refused", how, lines)
	}
	if told := toldOfDeletions(t, box); len(told) > 0 {
		t.Errorf("LCH-R12 %s these are told that it is deleted: %q", how, told)
	}
}

// TestAYesIsToTheReasonThatWasRead: the agent gave another one while the page was open, and the customer would be told what
// nobody read. The question is asked again, and a yes to what stands there now deletes.
func TestAYesIsToTheReasonThatWasRead(t *testing.T) { // LCH-R12, LCH-R13, design E10
	t.Parallel()
	ofEach(t, func(t *testing.T, h *hosted, box *postbox.Box, what, id string) {
		g, ben := h.asker(), h.as(h.ben, h.box)
		q := g.asksFor(what, id, theyAsked)
		page := ben.opensIt(q)
		page.saysNone(t, "LCH-R12 before anything changed", reasonChanged)
		if again := g.asksFor(what, id, newerReason); again.Page != q.Page {
			t.Fatalf("LCH-R12 E10 asked again it is on another page: %+v", again)
		}
		ben.opensIt(q).saysNone(t, "LCH-R12 opened with the newer reason", reasonChanged) // it is the first that he reads
		was := h.everybody()
		from := len(h.lines(0))
		asked := ben.saysYes(page, theirPassphrase)
		h.isAskedAnew(t, "a yes to the reason of before:", id, was, from, box, asked)
		// What has to be read first is said before the password is looked at.
		from = len(h.lines(0))
		h.isAskedAnew(t, "with a wrong password, too:", id, was, from, box, ben.saysYes(page, theirs))

		ben.saysYes(asked, theirPassphrase).saysAll(t, "service.delete.done", " is deleted")
		h.looksAtOwed()
		told := 0
		for _, one := range newLetters(box) {
			if e := one.Open(t); isDeletedMail(e.Subject) {
				told++
				e.Says(t, newerReason)
				e.NeverSays(t, theyAsked)
			}
		}
		if told != 1 {
			t.Errorf("LCH-R12 deleted for the newer reason, %d are told, want one", told)
		}
	})
}

// TestOnlyAPageThatShowedTheReasonDeletes: a press that doesn't say which reason it is about, or that names none there is, is
// a press on another one. To keep it needs none of that.
func TestOnlyAPageThatShowedTheReasonDeletes(t *testing.T) { // LCH-R12, LCH-R13, design E10
	t.Parallel()
	ofEach(t, func(t *testing.T, h *hosted, box *postbox.Box, what, id string) {
		g, ben := h.asker(), h.as(h.ben, h.box)
		q := g.asksFor(what, id, theyAsked)
		path, first := ben.yesOf(ben.opensIt(q))
		_, same := ben.yesOf(ben.opensIt(q))
		g.asksFor(what, id, newerReason)
		_, now := ben.yesOf(ben.opensIt(q))
		// Whatever it is called: one reason has one, on every page, and another reason has another.
		mark := ""
		for name := range now {
			if first.Get(name) == same.Get(name) && first.Get(name) != now.Get(name) {
				mark = name
			}
		}
		if mark == "" {
			t.Fatalf("LCH-R12 two reasons are answered with the same: %v and %v", slices.Sorted(maps.Keys(first)), slices.Sorted(maps.Keys(now)))
		}
		if strings.Contains(now.Get(mark), "spam") {
			t.Errorf("LCH-R12 the mark of a reason is the reason: %q", now.Get(mark))
		}
		was := h.everybody()
		for how, change := range map[string]func(url.Values){
			"without the mark":                        func(f url.Values) { f.Del(mark) },
			"with an empty mark":                      func(f url.Values) { f.Set(mark, "") },
			"with a made-up mark":                     func(f url.Values) { f.Set(mark, "zz-made-up") },
			"with the mark cut short":                 func(f url.Values) { f.Set(mark, now.Get(mark)[:len(now.Get(mark))/2]) },
			"with the reason as its mark":             func(f url.Values) { f.Set(mark, newerReason) },
			"with the mark of before":                 func(f url.Values) { f.Set(mark, first.Get(mark)) },
			"with a made-up one before the right one": func(f url.Values) { f[mark] = []string{"zz", now.Get(mark)} },
		} {
			form := maps.Clone(now)
			change(form)
			from := len(h.lines(0))
			h.isAskedAnew(t, how, id, was, from, box, ben.answersAs(path, form))
		}
		// No needs neither the reason nor its mark.
		for how, change := range map[string]func(url.Values){
			"with the mark of before": func(f url.Values) { f.Set(mark, first.Get(mark)) },
			"with a made-up mark":     func(f url.Values) { f.Set(mark, "zz-made-up") },
			"without a mark":          func(f url.Values) { f.Del(mark) },
		} {
			g.asksFor(what, id, theyAsked)
			next := ben.opensIt(g.asksFor(what, id, newerReason))
			to, form := ben.fills(next, toKeepIt, nil)
			change(form)
			from := len(h.lines(0))
			ben.answersAs(to, form).saysAll(t, "LCH-R12 to keep it "+how, wasKept)
			if lines := h.linesOf(from, id); !slices.Equal(lines, []string{didKeep + "|" + service.EndDone}) {
				t.Errorf("LCH-R13 to keep it %s: the log has %q", how, lines)
			}
		}
	})
}

// TestAReasonThatChangesAtThePress: the agent's newer one is written after the page's was compared, and before anything is
// deleted. It counts, as if it had come before.
func TestAReasonThatChangesAtThePress(t *testing.T) { // LCH-R12, LCH-R13, design E10
	t.Parallel()
	ofEach(t, func(t *testing.T, h *hosted, box *postbox.Box, what, id string) {
		g, ben := h.asker(), h.as(h.ben, h.box)
		q := g.asksFor(what, id, theyAsked)
		page := ben.opensIt(q)
		h.settled()
		was, from := h.everybody(), len(h.lines(0))
		// Another program is writing it: whoever reads finds the one of before, and whoever writes waits.
		commits := dbfail.CommitsOf(t, filepath.Join(h.dir, "service.db"))
		other, err := service.Open(h.dir) // whose connections are counted
		h.must(err)
		defer other.Close()
		other.Now = h.now
		written := make(chan error, 1)
		letGo := commits.HoldWith(func() {
			go func() {
				_, err := other.AskDeletion(what, id, newerReason, service.By{Person: h.ben.ID, Agent: "zz-agent"})
				written <- err
			}()
		})
		said := make(chan answer, 1)
		go func() { said <- ben.saysYes(page, theirPassphrase) }()
		// It has compared the reason once it does nothing but wait for its turn. A press that is not there yet finds the
		// newer reason, which is right as well.
		waits := 0
		support.Comes(t, "the press to wait for its turn to write", func() (any, bool) {
			if h.main.DB().Stats().InUse > 0 {
				waits++
			} else {
				waits = 0
			}
			return waits, waits >= 25 || len(said) > 0
		})
		letGo()
		h.must(support.Within(t, answersSoon, written, "the newer reason"))
		a := support.Within(t, answersSoon, said, "the answer to the yes")
		h.isAskedAnew(t, "changed at the press:", id, was, from+1, box, a) // after the line of the one who asked
	})
}

// TestTheSameReasonIsNoOther: asked for again in the same words, after a wrong password and over a start of the program, the
// page that is open still deletes.
func TestTheSameReasonIsNoOther(t *testing.T) { // LCH-R12, design E10
	t.Parallel()
	ofEach(t, func(t *testing.T, h *hosted, _ *postbox.Box, what, id string) {
		g, ben := h.asker(), h.as(h.ben, h.box)
		q := g.asksFor(what, id, theyAsked)
		page := ben.saysYes(ben.opensIt(q), theirs)
		page.saysAll(t, "LCH-R12 with a wrong password", handler.NotCurrentPassword)
		g.asksFor(what, id, theyAsked)
		path, form := ben.yesOf(page)
		h.startsAgain(withApps)
		h.as(h.ben, h.box).answersAs(path, form).saysAll(t, "LCH-R12 with the same reason still", " is deleted")
	})
}

// ---- a second press ----

// TestAClosedQuestionSaysHowItEnded: Enter twice, two quick clicks or the page loaded again come to a question that is
// answered. Whoever answered it reads what their first press did, without a name, for as long as the question is kept.
func TestAClosedQuestionSaysHowItEnded(t *testing.T) { // LCH-R12, design E10, service.delete.old
	t.Parallel()
	const older, again = "It was answered already, or it is older than a day.", "Ask your agent to prepare it again."
	ofEach(t, func(t *testing.T, h *hosted, _ *postbox.Box, what, id string) {
		g, ben := h.asker(), h.as(h.ben, h.box)
		name := map[string]string{anOrganization: acmeName, anAccount: h.mia.Username}[what]
		says := func(when string, q toAnswer, page answer, ended, other string, advice bool) {
			t.Helper()
			for how, a := range map[string]answer{"loaded again": ben.opensIt(q), "yes once more": ben.saysYes(page, theirPassphrase), "yes with a wrong password": ben.saysYes(page, theirs), "no once more": ben.keepsIt(page)} {
				must(t, a, http.StatusOK)
				inThisOrder(t, "service.delete.old "+when+how, a, questionClosed, ended)
				a.saysNone(t, "service.delete.old "+when+how, other, "answered already", "older than a day", name, theyAsked)
				if strings.Contains(a.reads(), again) != advice {
					t.Errorf("service.delete.old %s%s it advises to ask again: %v, want %v", when, how, !advice, advice)
				}
				asksNoMore(t, when+how+",", a)
			}
		}
		const deleted, kept = "It was deleted.", "Nothing was deleted."
		first := g.asksFor(what, id, theyAsked)
		page := ben.opensIt(first)
		ben.keepsIt(page).saysAll(t, "service.delete.kept", wasKept)
		says("after a no, ", first, page, kept, deleted, true)

		// One that nobody answered says neither.
		late := g.asksFor(what, id, theyAsked)
		h.later(25 * time.Hour)
		over := ben.opensIt(late)
		over.saysAll(t, "service.delete.old too late", questionClosed, older+" "+again)
		over.saysNone(t, "service.delete.old too late", kept, deleted)

		next := h.asker().asksFor(what, id, theyAsked)
		page = ben.opensIt(next)
		ben.saysYes(page, theirPassphrase).saysAll(t, "service.delete.done", " is deleted")
		says("after a yes, ", next, page, deleted, kept, false)
		ben.opensIt(first).saysAll(t, "service.delete.old the one before it", questionClosed, kept)
		h.looksAtOwed()
		h.later(40 * 24 * time.Hour)
		h.behind.Round(t.Context())
		h.settled()
		h.as(h.ben, h.box).opensIt(next).saysAll(t, "service.delete.old weeks later", questionClosed, deleted)
	})
}

// ---- a clock that was ahead ----

// TestAQuestionOfAClockThatWasAheadIsTooLate: either its reason is gone, which was taken as its day seemed over, or it would
// be open for longer than a day. Asked for again there is another page, and that one can be answered.
func TestAQuestionOfAClockThatWasAheadIsTooLate(t *testing.T) { // LCH-R12, LCH-R13, design E10, service.delete.old
	t.Parallel()
	const ahead = 72 * time.Hour
	for how, asked := range map[string]func(h *hosted, ben *visitor, asks func() toAnswer) (q toAnswer, page answer){
		"its reason is gone": func(h *hosted, ben *visitor, asks func() toAnswer) (toAnswer, answer) {
			q := asks()
			page := ben.opensIt(q)
			h.later(ahead)
			h.behind.Round(h.t.Context())
			h.settled()
			h.later(time.Hour - ahead)
			return q, page
		},
		"it ends in four days": func(h *hosted, ben *visitor, asks func() toAnswer) (toAnswer, answer) {
			h.later(ahead)
			q := asks()
			page := ben.opensIt(q)
			h.later(-ahead)
			return q, page
		},
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			ofEach(t, func(t *testing.T, h *hosted, box *postbox.Box, what, id string) {
				ben := h.as(h.ben, h.box)
				asks := func() toAnswer { return h.asker().asksFor(what, id, theyAsked) }
				q, page := asked(h, ben, asks)
				was, from := h.everybody(), len(h.lines(0))
				for press, a := range map[string]answer{"opened": ben.opensIt(q), "answered with yes": ben.saysYes(page, theirPassphrase), "kept": ben.keepsIt(page)} {
					a.saysAll(t, "service.delete.old "+press, questionClosed)
					asksNoMore(t, press+",", a)
				}
				h.looksAtOwed()
				if now := h.everybody(); now != was {
					t.Fatalf("LCH-R12 with the clock right again there is\n%s\nof\n%s", now, was)
				}
				lines := h.linesOf(from, id)
				slices.Sort(lines)
				if !slices.Equal(lines, []string{didDelete + "|" + service.EndRefused, didKeep + "|" + service.EndRefused}) {
					t.Errorf("LCH-R13 a yes and a no came too late, and the log has %q", lines)
				}
				next := asks()
				if next.Page == q.Page {
					t.Fatal("LCH-R12 asked for again it is on the page that can't be answered")
				}
				until, err := time.Parse(time.RFC3339, next.Until)
				if left := until.Sub(h.now()); err != nil || left > 24*time.Hour || left < 24*time.Hour-time.Minute {
					t.Errorf("LCH-R12 E10 asked for again it is open for %v (%v), want a day", left, err)
				}
				ben.saysYes(ben.opensIt(next), theirPassphrase).saysAll(t, "LCH-R12 asked for again", " is deleted")
				if h.looksAtOwed(); len(toldOfDeletions(t, box)) != 1 {
					t.Errorf("LCH-R12 asked for again and deleted, these are told: %q", toldOfDeletions(t, box))
				}
			})
		})
	}
}

// ---- who runs the service by then ----

// What the page says of the account that runs the service, which the agent is told as it asks.
const runsIt, neverThisWay = "This account runs the service", "It is never deleted this way."

// TestWhoRunsTheServiceByNowIsNotDeleted, though somebody else did as it was asked for. Whoever it is can still end the
// question, and once somebody else runs it again the account can go.
func TestWhoRunsTheServiceByNowIsNotDeleted(t *testing.T) { // LCH-R12, LCH-R13, design E10, service.delete.runs
	t.Parallel()
	h, box := withMail(t)
	ben := h.as(h.ben, h.box)
	q := h.asker().asksFor(anAccount, h.mia.ID, theyAsked)
	page := ben.opensIt(q)
	path, yes := ben.yesOf(page)
	_, no := ben.fills(page, toKeepIt, nil)
	runs := func(name string) { h.startsAgain(func(d *hostedDeps) { withApps(d); d.cfg.Hosted.Owner = name }) }
	runs(h.mia.Username)
	mia := h.as(h.mia, h.box)
	was, from := h.everybody(), len(h.lines(0))
	for how, a := range map[string]answer{"opened": mia.opensIt(q), "answered with yes": mia.answersAs(path, yes)} {
		must(t, a, http.StatusOK).saysAll(t, "LCH-R12 "+how, runsIt, neverThisWay)
		a.saysNone(t, "LCH-R12 "+how, herPassword, " is deleted")
		asksNoMore(t, how+" by the one who runs it,", a)
		must(t, mia.lands(mia.get(a.link(t, "Back"))), http.StatusOK)
	}
	h.looksAtOwed()
	if now := h.everybody(); now != was {
		t.Fatalf("LCH-R12 whoever runs the service said yes to their own account, and there is\n%s\nof\n%s", now, was)
	}
	if lines := h.linesOf(from, h.mia.ID); !slices.Equal(lines, []string{didDelete + "|" + service.EndRefused}) {
		t.Errorf("LCH-R13 a yes to the account that runs the service, and the log has %q", lines)
	}
	if told := toldOfDeletions(t, box); len(told) > 0 {
		t.Errorf("LCH-R12 nothing is deleted, and these are told: %q", told)
	}
	runs(h.ben.Username)
	if h.as(h.ben, h.box).opensIt(q).buttonOf(yesAccount) == nil {
		t.Error("LCH-R12 she runs it no more, and her account can't be deleted")
	}
	runs(h.mia.Username)
	h.as(h.mia, h.box).answersAs(path, no).saysAll(t, "LCH-R12 to keep her own", wasKept)
	runs(h.ben.Username)
	h.as(h.ben, h.box).opensIt(q).saysAll(t, "LCH-R12 once she kept it", questionClosed)
}
