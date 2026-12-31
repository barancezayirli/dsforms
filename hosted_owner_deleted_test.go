package main

import (
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
)

// What follows once whoever runs the service said yes on the page of a deletion (T68 of phase 6): all of it goes, as when
// its owner deletes it, once, and the customer is told why. The driver is in hosted_owner_delete_test.go.

// isDeletedMail is how our email of a deletion begins, for an organization and for an account.
func isDeletedMail(subject string) bool { return strings.HasSuffix(subject, " is deleted") }

// toldOfDeletions are those who have an email of a deletion, with its subject.
func toldOfDeletions(t *testing.T, box *postbox.Box) (all []string) {
	t.Helper()
	for _, one := range newLetters(box) {
		if e := one.Open(t); isDeletedMail(e.Subject) {
			all = append(all, strings.Join(one.To, ",")+": "+e.Subject)
		}
	}
	slices.Sort(all)
	return all
}

// looksAtOwed is the minute in which the service sees to what it owes.
func (h *hosted) looksAtOwed() { h.t.Helper(); h.behind.LookAtChanges(h.t.Context()); h.settled() }

// TestAYesDeletesAllOfAnOrganization, as its owner's own does: its file, its forms and who was in it. Nobody's account
// goes with it, and nothing of another organization.
func TestAYesDeletesAllOfAnOrganization(t *testing.T) { // LCH-R12, LCH-R13, PAY-AC37, service.delete.done
	t.Parallel()
	for _, suspended := range []bool{false, true} {
		t.Run(fmt.Sprint("suspended: ", suspended), func(t *testing.T) {
			t.Parallel()
			h, _ := withMail(t)
			if suspended {
				h.suspends(h.acme)
			}
			q, ben, others := h.asker().asksFor(anOrganization, h.acme, theyAsked), h.as(h.ben, h.box), h.holds(h.box)
			from := len(h.lines(0))
			done := ben.saysYes(ben.opensIt(q), theirPassphrase)
			done.saysAll(t, "service.delete.done", acmeName+" is deleted", "Its forms no longer accept messages. You can close this page.")
			asksNoMore(t, "deleted,", done)
			h.looksAtOwed()
			h.isLeft(t, "deleted,", h.acme, false)
			for _, end := range []string{"", "-wal", "-shm"} {
				if _, err := os.Stat(h.file(h.acme) + end); !os.IsNotExist(err) {
					t.Errorf("LCH-R12 of what is deleted %s is still there (%v)", h.file(h.acme)+end, err)
				}
			}
			if a := writes(t, h, 1, "/f/zz-acme-f", chrome, "message=zz-late"); a.status < 400 {
				t.Errorf("LCH-R12 a form of a deleted organization takes a message: %d", a.status)
			}
			if a := h.as(h.ada, h.acme).get(rootOf(h.acme) + "/admin"); a.status != http.StatusNotFound {
				t.Errorf("LCH-R12 its owner opens it once it is deleted and is answered %d", a.status)
			}
			for _, who := range []access.User{h.ada, h.mia, h.ben, h.jon} {
				if _, err := h.main.GetUserByUsername(who.Username); err != nil {
					t.Errorf("LCH-R12 an organization was deleted, and with it the account of %s: %v", who.Username, err)
				}
			}
			if h.isLeft(t, "beside it,", h.box, true); h.holds(h.box) != others {
				t.Error("LCH-R12 an organization was deleted, and another one holds something else")
			}
			if lines, want := h.lines(from), []string{h.ben.ID + "||" + didDelete + "|" + h.acme + "|" + service.EndDone}; !slices.Equal(lines, want) {
				t.Errorf("LCH-R13 it is deleted, and the log has %q, want %q", lines, want)
			}
		})
	}
}

// TestAYesDeletesAnAccount: every organization stays, without them, and none of their sessions and tokens opens anything.
func TestAYesDeletesAnAccount(t *testing.T) { // LCH-R12, LCH-R13, PAY-AC38
	t.Parallel()
	h, _ := withMail(t)
	h.tells(h.acme, "Hers", h.mia.Username)
	h.tells(h.acme, "Of Ada", h.ada.Username)
	h.tells(h.box, "At Boxworks", h.mia.Username)
	h.settled()
	mia := h.as(h.mia, h.acme)
	q, ben := h.asker().asksFor(anAccount, h.mia.ID, theyAsked), h.as(h.ben, h.box)
	held, from := h.has(h.acme, "submissions", "About zz-acme"), len(h.lines(0))
	done := ben.saysYes(ben.opensIt(q), theirPassphrase)
	done.saysAll(t, "service.delete.done", "The account of "+h.mia.Username+" is deleted", "You can close this page.")
	done.saysNone(t, "service.delete.done", "Its forms")
	asksNoMore(t, "deleted,", done)
	h.looksAtOwed()
	h.isGone("LCH-R12", h.mia.Username)
	for id, still := range map[string]string{h.acme: "Of Ada=" + h.ada.Username, h.box: ""} { // at once, and not first at night
		if told := h.toldBy(id); strings.Contains(told, h.mia.Username) || !strings.Contains(told, still) {
			t.Errorf("LCH-R12 an account was deleted, and the forms of %s write to %q", h.nameOf(id), told)
		}
	}
	if a := mia.get(rootOf(h.acme) + "/admin"); a.status == http.StatusOK {
		t.Error("LCH-R12 a deleted account is still signed in")
	}
	if h.getsIn(h.mia.Username, theirPassphrase) {
		t.Error("LCH-R12 a deleted account signs in")
	}
	h.isLeft(t, "one of its members is deleted,", h.acme, true)
	h.isLeft(t, "one of its members is deleted,", h.box, true)
	if now := h.has(h.acme, "submissions", "About zz-acme"); now != held || held == 0 {
		t.Errorf("LCH-R12 an account was deleted, and an organization has %d messages of %d", now, held)
	}
	if lines, want := h.lines(from), []string{h.ben.ID + "||" + didDelete + "|" + h.mia.ID + "|" + service.EndDone}; !slices.Equal(lines, want) {
		t.Errorf("LCH-R13 it is deleted, and the log has %q, want %q", lines, want)
	}
}

// TestTheCustomerIsToldOfTheDeletion: each owner of that moment once, with the reason as it was given, and where to say
// that they did not ask for it. Nobody else is told.
func TestTheCustomerIsToldOfTheDeletion(t *testing.T) { // LCH-R12, LCH-AC12, design E12, email.service.deleted
	t.Parallel()
	h, box := withMail(t)
	h.joinsAs(h.jon, h.acme, h.ada, service.Owner)
	g, ben := h.asker(), h.as(h.ben, h.box)
	const why = "You <b>asked</b> us to,\nby email."
	of, person := g.asksFor(anOrganization, h.acme, why), g.asksFor(anAccount, h.mia.ID, why)
	h.looksAtOwed()
	if told := toldOfDeletions(t, box); len(told) > 0 {
		t.Fatalf("LCH-R12 only asked for, and these are told: %q", told)
	}
	today := h.now().UTC().Format("January 2")
	for _, q := range []toAnswer{of, person} {
		ben.saysYes(ben.opensIt(q), theirPassphrase).saysAll(t, "service.delete.done", " is deleted")
	}
	for range 3 { // however often it looks
		h.looksAtOwed()
		h.later(time.Hour)
	}
	const theirs = "Your account is deleted"
	want := []string{h.ada.Username + ": " + acmeName + " is deleted", h.jon.Username + ": " + acmeName + " is deleted", h.mia.Username + ": " + theirs}
	slices.Sort(want)
	if told := toldOfDeletions(t, box); !slices.Equal(told, want) {
		t.Fatalf("LCH-R12 these are told: %q, want %q", told, want)
	}
	for _, one := range newLetters(box) {
		e := one.Open(t)
		if !isDeletedMail(e.Subject) {
			continue
		}
		says := []string{theirs, "We deleted it on " + today + "."}
		if e.Subject != theirs {
			says = []string{acmeName + " is deleted", "We deleted its forms, messages, waitlists and members on " + today + "."}
		}
		e.Says(t, append(says, "You <b>asked</b> us to,", "by email.", "You did not ask for this? Answer this email.")...)
		e.LoadsNothing(t)
		if to := e.Header.Get("Reply-To"); !strings.Contains(to, contact) {
			t.Errorf("email.service an answer to %q goes to %q, want to %s", e.Subject, to, contact)
		}
		if strings.Contains(one.Raw, h.ben.Username) || strings.Contains(one.Raw, "/service/") {
			t.Errorf("email.service.deleted a customer is told who runs the service, or where: %.900s", one.Raw)
		}
	}
}

// TestOnlyTheNumberOfADeletedOneStays: once the customer is told, neither the name nor an address nor the reason stands
// anywhere, and the page of the deletion doesn't say what it was of.
func TestOnlyTheNumberOfADeletedOneStays(t *testing.T) { // LCH-R12, LCH-R13, PAY-AC37
	t.Parallel()
	h, box := withMail(t)
	g, ben := h.asker(), h.as(h.ben, h.box)
	const why = "zz-because of spam"
	for what, id := range map[string]string{anOrganization: h.acme, anAccount: h.mia.ID} {
		q := g.asksFor(what, id, why)
		ben.saysYes(ben.opensIt(q), theirPassphrase).saysAll(t, "service.delete.done", " is deleted")
		h.looksAtOwed()
		h.behind.Round(t.Context())
		h.settled()
		words := map[string]string{anOrganization: acmeName, anAccount: h.mia.Username}[what]
		if told := toldOfDeletions(t, box); len(told) == 0 {
			t.Fatalf("LCH-R12 of %s nobody was told, so this tests nothing", what)
		}
		if those := dbfail.Holding(t, h.main.DB(), words, "zz-because"); len(those) > 0 {
			t.Errorf("LCH-R13 of the %s that is deleted its name or the reason stands in %q", what, those)
		}
		if theirs := dbfail.Left(t, h.main.DB(), id); len(theirs) > 0 {
			t.Errorf("LCH-R13 of the %s that is deleted something stands in %q", what, theirs)
		}
		if lines := h.linesOf(0, id); !slices.Equal(lines, []string{didAsk + "|" + service.EndDone, didDelete + "|" + service.EndDone}) {
			t.Errorf("LCH-R13 by its number the log has %q of the %s", lines, what)
		}
		again := ben.opensIt(q)
		again.saysAll(t, "service.delete.old", questionClosed)
		again.saysNone(t, "service.delete.old", words, "zz-because")
		if told := g.refused("asked for once it is gone", askTool, map[string]any{"what": what, "id": id, "reason": why}); strings.Contains(told, words) {
			t.Errorf("LCH-R12 asked for once it is gone, the agent is told %.300s", told)
		}
	}
}

// TestTwoAnswersAtOnce: two browsers say yes, or one yes and one no. There is one end, one line of it and one email.
func TestTwoAnswersAtOnce(t *testing.T) { // LCH-R12, LCH-R13, design E10, E11
	t.Parallel()
	for how, press := range map[string][2]string{"twice yes": {"yes", "yes"}, "yes and no": {"yes", "no"}, "twice no": {"no", "no"}} {
		for _, what := range []string{anOrganization, anAccount} {
			t.Run(how+" for an "+what, func(t *testing.T) {
				t.Parallel()
				h, box := withMail(t)
				id := map[string]string{anOrganization: h.acme, anAccount: h.mia.ID}[what]
				q := h.asker().asksFor(what, id, theyAsked)
				laptop, phone := h.as(h.ben, h.box), h.as(h.ben, h.box)
				from, page, other := len(h.lines(0)), laptop.opensIt(q), phone.opensIt(q)
				says := func(v *visitor, page answer, yes bool) func() answer {
					return func() answer {
						if yes {
							return v.twin().saysYes(page, theirPassphrase)
						}
						return v.twin().keepsIt(page)
					}
				}
				presses := []func() answer{}
				for range 2 {
					presses = append(presses, says(laptop, page, press[0] == "yes"), says(phone, other, press[1] == "yes"))
				}
				ends := map[string]int{}
				for _, a := range atOnce(presses...) {
					must(t, a, http.StatusOK)
					for _, end := range []string{" is deleted", wasKept, questionClosed, nothingLeft} {
						if strings.Contains(a.reads(), end) {
							ends[end]++
						}
					}
					if page := a.reads(); strings.Contains(page, questionClosed) && !strings.Contains(page, "It was deleted.") && !strings.Contains(page, wasKept) {
						t.Errorf("service.delete.old whoever comes second is not told how it ended: %q", page)
					}
				}
				h.looksAtOwed()
				gone := !strings.Contains(h.everybody(), "\n"+id+" ") && !strings.HasPrefix(h.everybody(), id+" ")
				lines := h.linesOf(from, id)
				deleted, kept := times(lines, didDelete+"|"+service.EndDone), times(lines, didKeep+"|"+service.EndDone)
				if deleted+kept != 1 || gone != (deleted == 1) || press[1] == "yes" && !gone {
					t.Errorf("LCH-R12 answered at once it is gone: %v, and the log has %q", gone, lines)
				}
				if ends[" is deleted"] > 0 && !gone || ends[wasKept] > 0 && gone || ends[" is deleted"]+ends[wasKept] == 0 {
					t.Errorf("LCH-R12 it is gone: %v, and the pages say %v", gone, ends)
				}
				if told := toldOfDeletions(t, box); len(told) != deleted {
					t.Errorf("LCH-R12 it is gone: %v, and these are told: %q", gone, told)
				}
			})
		}
	}
}

func times(all []string, one string) (n int) {
	for _, is := range all {
		if is == one {
			n++
		}
	}
	return n
}

// TestTheirOwnDeletionIsTheOnlyOne: the owner of an organization, or of an account, deletes it while the question is
// open. There is nothing left to say yes to, and nobody is told that we did it.
func TestTheirOwnDeletionIsTheOnlyOne(t *testing.T) { // LCH-R12, LCH-R13, design E11
	t.Parallel()
	h, box := withMail(t)
	g, ben := h.asker(), h.as(h.ben, h.box)
	for what, its := range map[string]struct {
		id  string
		own func()
	}{
		anOrganization: {h.acme, func() { h.as(h.ada, h.acme).removesIt(acmeName).saysAll(t, "PAY-AC36", acmeName+" is deleted") }},
		anAccount:      {h.mia.ID, func() { h.as(h.mia, h.box).deletes(theirPassphrase).saysAll(t, "PAY-AC38", isDeleted) }},
	} {
		q := g.asksFor(what, its.id, theyAsked)
		open, from := ben.opensIt(q), len(h.lines(0))
		its.own()
		for how, a := range map[string]answer{"opened": ben.opensIt(q), "answered with yes": ben.saysYes(open, theirPassphrase)} {
			a.saysAll(t, "LCH-R12 E11 "+how, nothingLeft, "It is not there any more. You can close this page.")
			a.saysNone(t, "LCH-R12 nobody can tell who did, "+how, "by its owner")
			a.saysNone(t, "LCH-R12 E11 "+how, acmeName, h.mia.Username, theyAsked)
			asksNoMore(t, how+",", a)
		}
		h.looksAtOwed()
		if lines := h.linesOf(from, its.id); slices.Contains(lines, didDelete+"|"+service.EndDone) {
			t.Errorf("LCH-R13 the %s was deleted by its owner, and the log has %q", what, lines)
		}
	}
	if told := toldOfDeletions(t, box); len(told) > 0 {
		t.Errorf("LCH-R12 they deleted it themselves, and are told %q", told)
	}
}

// TestWithoutItsLineNothingIsDeleted: a log that can't be written stops both answers, and the page is still open after.
func TestWithoutItsLineNothingIsDeleted(t *testing.T) { // LCH-R12, LCH-R13, LCH-AC13, design E13
	t.Parallel()
	h := theService(t, withOwner)
	g, ben := h.asker(), h.as(h.ben, h.box)
	for what, id := range map[string]string{anOrganization: h.acme, anAccount: h.mia.ID} {
		q := g.asksFor(what, id, theyAsked)
		page, was := ben.opensIt(q), h.everybody()
		h.exec("CREATE TRIGGER zz_full BEFORE INSERT ON service_log BEGIN SELECT RAISE(ABORT, 'zz the disk is full'); END")
		for how, a := range map[string]answer{"yes": ben.saysYes(page, theirPassphrase), "no": ben.keepsIt(page)} {
			if a.status < 500 || strings.Contains(a.body, "zz the disk") {
				t.Errorf("LCH-R13 while the log can't be written %s is answered %d %.300s", how, a.status, a.reads())
			}
		}
		h.settled()
		h.exec("DROP TRIGGER zz_full")
		if now := h.everybody(); now != was {
			t.Errorf("LCH-R13 without a line in the log there is\n%s\nof\n%s", now, was)
		}
		if ben.opensIt(q).buttonOf(toKeepIt) == nil {
			t.Error("LCH-R12 nothing was done, and the question is closed")
		}
	}
}

// TestADeletionWhoseDatabaseFails: each query of a yes is refused in turn. What it is about is there or gone, whole, with
// its line in the log and the page saying which, and what one failure left is no obstacle to the next yes.
func TestADeletionWhoseDatabaseFails(t *testing.T) { // LCH-R12, LCH-R13, design E11, E13
	t.Parallel()
	const parts = 3
	for _, what := range []string{anOrganization, anAccount} {
		for part := range parts {
			t.Run(fmt.Sprint(what, " part ", part), func(t *testing.T) {
				t.Parallel()
				askedAndEachRefused(t, what, part, parts)
			})
		}
	}
}

func askedAndEachRefused(t *testing.T, what string, part, parts int) {
	t.Helper()
	h := theService(t, func(d *hostedDeps) { withOwner(d); withContact(d) })
	id := map[string]string{anOrganization: h.acme, anAccount: h.mia.ID}[what]
	q, ben := h.asker().asksFor(what, id, theyAsked), h.as(h.ben, h.box)
	path, form := ben.fills(ben.opensIt(q), map[string]string{anOrganization: yesAll, anAccount: yesAccount}[what], typing{herPassword: theirPassphrase})
	h.settled()
	h.closesAll()
	whole, err := os.ReadFile(h.file(h.acme))
	if err != nil {
		t.Fatal(err)
	}
	was, from := h.everybody(), len(h.lines(0))
	kept, db := dbfail.Keep(t, h.main.DB()), dbfail.Watch(t, h.main.DB())
	stayed := 0
	db.EachOf(t, part, parts, func() {
		a := ben.twin().post(path, maps.Clone(form))
		h.settled()
		db.Unwatched(func() {
			_, noOrganization := h.main.Organization(h.acme)
			_, noAccount := h.main.GetUserByUsername(h.mia.Username)
			gone, says := noOrganization != nil || noAccount != nil, strings.Contains(plainly(ben.lands(a)).reads(), " is deleted")
			if says && !gone || gone && !says && a.status < 500 {
				t.Errorf("LCH-R12 it is gone: %v, and whoever said yes is told so: %v (%d to %q)", gone, says, a.status, a.to)
			}
			lines := h.linesOf(from, id)
			if done := times(lines, didDelete+"|"+service.EndDone); done > 1 || (done == 1) != gone {
				t.Errorf("LCH-R13 it is gone: %v, and the log has %q", gone, lines)
			}
			if low := strings.ToLower(a.body); strings.Contains(low, "sql") || strings.Contains(a.body, dbfail.Word) {
				t.Errorf("LCH-R12 the page says %.300s", a.body)
			}
			if !gone {
				stayed++
				if now := h.everybody(); now != was {
					t.Errorf("LCH-R12 it is not gone, and there is\n%s\nof\n%s", now, was)
				}
			}
			h.closesAll()
		})
	}, func(string) {
		db.Unwatched(func() {
			h.settled()
			kept.Back()
			if err := os.WriteFile(h.file(h.acme), whole, 0o600); err != nil {
				t.Fatal(err)
			}
		})
	})
	if stayed == 0 {
		t.Error("LCH-R12 with each query refused it was always deleted, so this tests little")
	}
}

// TestAnEmailOfADeletionIsKeptFor30Days, as the privacy page says: the address, the name and the reason, where the email
// can't reach its person. After that nothing is left of them, also where the clock was ahead as it was deleted: a day that is
// still to come counts as now.
func TestAnEmailOfADeletionIsKeptFor30Days(t *testing.T) { // LCH-R12, LCH-R3, design E12
	t.Parallel()
	for how, ahead := range map[string]time.Duration{"by the right clock": 0, "by a clock that was ahead": 72 * time.Hour} {
		t.Run(how, func(t *testing.T) { t.Parallel(); keptFor30Days(t, ahead) })
	}
}

func keptFor30Days(t *testing.T, ahead time.Duration) {
	t.Helper()
	const day = 24 * time.Hour
	onAHeldClock(t, func(t *testing.T) {
		h := theService(t, func(d *hostedDeps) { withOwner(d); withContact(d) }) // and no mail server
		h.legalPage("/privacy").saysAll(t, "LCH-R3", "If we delete it and can't reach you about it by email, we keep your address, the name and the reason for up to 30 days, so that we can tell you.")
		h.joinsAs(h.jon, h.box, h.ben, service.Owner)
		h.later(ahead)
		g, ben := h.asker(), h.as(h.ben, h.box)
		const why = "zz-because of spam"
		for what, id := range map[string]string{anOrganization: h.acme, anAccount: h.jon.ID} {
			ben.saysYes(ben.opensIt(g.asksFor(what, id, why)), theirPassphrase).saysAll(t, "service.delete.done", " is deleted")
		}
		owed := func() string {
			return value(t, h.main.DB(), "SELECT coalesce(group_concat(email || ' ' || name || ' ' || reason, char(10)), '') FROM (SELECT * FROM deletion_letters ORDER BY email)")
		}
		night := func() {
			time.Sleep(time.Hour + time.Minute) // or what is done every hour
			h.behind.Round(t.Context())
			h.looksAtOwed()
		}
		h.later(-ahead)
		night()
		h.later(29 * day)
		night()
		if want := h.ada.Username + " " + acmeName + " " + why + "\n" + h.jon.Username + "  " + why; owed() != want {
			t.Errorf("LCH-R12 on day 29 these are still to be told: %q, want %q", owed(), want)
		}
		h.later(day + time.Minute)
		night()
		if left := dbfail.Holding(t, h.main.DB(), h.jon.Username, acmeName, "zz-because"); len(left) > 0 || owed() != "" {
			t.Errorf("LCH-R3 after 30 days the address, the name or the reason stands in %q", left)
		}
	})
}
