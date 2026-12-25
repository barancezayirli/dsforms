package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Leaving an organization (T9 of phase 2, planning/design/batch-7: org.leave). What ends in
// the main database, and that an owner is left whoever leaves at once, is tested in
// internal/service.

func TestLeaving(t *testing.T) { // ORG-AC13, ORG-AC14, org.leave
	t.Parallel()
	h := withMessagesTo(t)
	h.becomes(h.mia, h.acme, roles.Admin)
	mia := h.as(h.mia, h.acme)
	token := h.token(h.mia, h.acme)
	if _, _, err := h.main.CreateInvite(service.Invite{Organization: h.acme, Email: ivy, Role: service.Member, By: h.mia.ID, Until: h.now().Add(1e15)}); err != nil {
		t.Fatal(err)
	}
	page := mia.at("/organization")
	asks := plainly(piece(answer{}, "the question", mia.question(page, "/admin/organization/leave"))).words
	for _, says := range []string{"Leave " + acmeName + "?", "You lose access at once, and your tokens and connected apps for it end.", "Invites you sent that still wait end too.", "Its forms and messages stay.", "Hers", "Hers too"} {
		if !strings.Contains(asks, says) {
			t.Errorf("ORG-AC14 the question before does not say %q: %q", says, asks)
		}
	}
	if strings.Contains(asks, "Not hers") {
		t.Errorf("ORG-AC14 the question names a form that goes on as before: %q", asks)
	}
	gone := plainly(mia.leaves())
	must(t, gone, http.StatusOK)
	if !isIn(rootOf(h.box), gone.path) {
		t.Errorf("ORG-AC14 she is led to %s, want her other organization", gone.path)
	}
	if said := plainly(answer{words: notices(gone)}).words; !strings.Contains(said, "You left "+acmeName+".") || !strings.Contains(said, "Hers") || strings.Contains(said, "Not hers") {
		t.Errorf("ORG-AC14 org.leave.done says %q", said)
	}
	h.settled()
	areNow(t, "ORG-AC14 the people", h.peopleOf(h.acme), "ada=owner")
	areNow(t, "ORG-AC14 the forms write to", h.toldBy(h.acme), othersYet)
	areNow(t, "ORG-AC14 the invites she sent", h.invitesOf(h.acme), "")
	if _, _, err := h.main.OrganizationOfToken(token); err == nil {
		t.Error("ORG-AC14 her token there works")
	}
	// The notice is said once, and its organization is not there for her any more.
	if said := plainly(mia.lands(mia.get("/admin"))); strings.Contains(notices(said), "You left") {
		t.Errorf("ORG-AC14 it is said again: %q", notices(said))
	}
}

// TestLeavingWhereOneIsNotLeadsWhereLeavingLeads: the button is pressed twice, or by somebody who
// is in no such organization. They are led on as by leaving, are told nothing, and nobody learns
// whether it is one. Settled 2026-12-24.
func TestLeavingWhereOneIsNotLeadsWhereLeavingLeads(t *testing.T) { // ORG-AC14, ORG-AC9
	t.Parallel()
	h := theService(t, withContact)
	h.joins(h.jon, h.acme, h.ada)
	mia, jon, ben := h.as(h.mia, h.acme), h.as(h.jon, h.acme), h.as(h.ben, h.box)

	// Pressed twice, before the first answer is there: what the first says is still said.
	twice := func(v *visitor) answer {
		t.Helper()
		must(t, v.post(v.root+"/admin/organization/leave", nil), http.StatusSeeOther)
		return plainly(v.lands(v.post(v.root+"/admin/organization/leave", nil)))
	}
	twice(mia).saysAll(t, "ORG-AC14 pressed twice, with another organization to go to", "You left "+acmeName+".")
	twice(jon).saysAll(t, "ORG-AC14 pressed twice, with no other", "You left "+acmeName+".", nameIt)

	must(t, ben.get(ben.root+"/admin"), http.StatusOK) // that he was here is kept too
	h.settled()
	kept := dbfail.Keep(t, h.main.DB())
	for who, tc := range map[string]struct {
		v  *visitor
		to string
	}{"who left it": {mia, rootOf(h.box) + "/admin"}, "who left it and is in none": {jon, "/admin"}, "who never was in it": {ben, rootOf(h.box) + "/admin"}} {
		for how, form := range map[string]url.Values{"the yes": nil, "the question": {"ask": {"first"}}} {
			there, never := tc.v.post(rootOf(h.acme)+"/admin/organization/leave", form), tc.v.post(rootOf(neverWas)+"/admin/organization/leave", form)
			if there.status != http.StatusSeeOther || there.to != tc.to {
				t.Errorf("ORG-AC14 %s, by %s: answered %d and led to %q, want 303 to %q", who, how, there.status, there.to, tc.to)
			}
			if is := sameAnswer(there, never); is != "" {
				t.Errorf("ORG-AC9 %s, by %s: one that is there and one that never was differ: %s", who, how, is)
			}
			if said := notices(tc.v.lands(there)); said != "" {
				t.Errorf("ORG-AC14 %s, by %s, is told %q, want nothing", who, how, said)
			}
		}
	}
	if is := kept.Changed(); is != "" {
		t.Errorf("ORG-AC14 leaving where one is not changed\n%s", is)
	}
	// Without an account it is a page to sign in for, as each is.
	nobody := newVisitor(t, h)
	if is := sameAnswer(asIfAt(nobody.post(rootOf(h.acme)+"/admin/organization/leave", nil), h.acme), asIfAt(nobody.post(rootOf(neverWas)+"/admin/organization/leave", nil), neverWas)); is != "" {
		t.Errorf("ORG-AC9 signed out: %s", is)
	}
}

// TestWhoeverLeavesTheLastOneNamesANewOne, and is told what was done.
func TestWhoeverLeavesTheLastOneNamesANewOne(t *testing.T) { // ORG-AC14, ORG-R5, org.leave.done
	t.Parallel()
	h := theService(t, withContact)
	h.joins(h.jon, h.acme, h.ada)
	jon := h.as(h.jon, h.acme)
	a := plainly(jon.leaves())
	a.saysAll(t, "ORG-AC14", nameIt, "You left "+acmeName+".")
	made := jon.lands(jon.press(a, "Create organization", typing{"Name": "Jon's"}))
	must(t, made, http.StatusOK).saysAll(t, "ORG-AC14", "Jon's")
	areNow(t, "ORG-AC14 what he is in", h.organizationsOf(h.jon), []string{"Jon's"})
}

// TestTwoOwnersLeaveAtOnce, each from their own page: one does, and the other is told why not.
func TestTwoOwnersLeaveAtOnce(t *testing.T) { // ORG-AC13
	t.Parallel()
	h := theService(t, withContact)
	h.becomes(h.mia, h.acme, roles.Owner)
	got := make(chan answer, 2)
	for _, v := range []*visitor{h.as(h.ada, h.acme), h.as(h.mia, h.acme)} {
		go func() { got <- plainly(v.leaves()) }()
	}
	left, stays := 0, 0
	for range 2 {
		a := support.Within(t, answersSoon, got, "the answer to whoever leaves")
		switch {
		case strings.Contains(a.words, "You left "+acmeName+"."):
			left++
		case strings.Contains(a.words, "You are the only owner. To leave, make someone else an owner first."):
			stays++
		default:
			t.Errorf("ORG-AC13 one is answered %d %.300q", a.status, a.words)
		}
	}
	if left != 1 || stays != 1 {
		t.Errorf("ORG-AC13 %d left and %d stay, want one of each", left, stays)
	}
	if people := h.peopleOf(h.acme); people != "ada=owner" && people != "mia=owner" {
		t.Errorf("ORG-AC13 the people are %q", people)
	}
}

// TestAFormWithoutAnAddressSendsNoEmail, and takes its messages as before.
func TestAFormWithoutAnAddressSendsNoEmail(t *testing.T) { // ORG-AC14, ORG-R9
	t.Parallel()
	h, box := withMail(t)
	h.tells(h.acme, "Hers", h.mia.Username)
	h.tells(h.acme, "Of Ada", h.ada.Username)
	write := func(n int) {
		for _, form := range []string{"form-hers", "form-of-ada"} {
			thanked(t, "a visitor", writes(t, h, n, "/f/"+form, chrome, "message=A+question"))
		}
		h.settled()
	}
	write(1)
	mailTo(t, box, h.mia.Username, 1)
	mailTo(t, box, h.ada.Username, 1)
	h.as(h.mia, h.acme).leaves()
	h.settled()
	write(2)
	mailTo(t, box, h.ada.Username, 2)
	if n := len(lettersTo(box, h.mia.Username)); n != 1 {
		t.Errorf("ORG-AC14 whoever left got %d emails, want the one from before", n)
	}
	h.in(h.acme, func(s *store.Store) {
		if n, err := s.CountSubmissions("form-hers"); err != nil || n != 2 {
			t.Errorf("ORG-AC14 the form keeps %d messages, %v; want both", n, err)
		}
	})
}

// TestLeavingWhenSomethingCanNotBeRead: they are out, or not, and are told no other thing.
func TestLeavingWhenSomethingCanNotBeRead(t *testing.T) { // ORG-AC14, E15
	t.Parallel()
	h := withMessagesTo(t)
	h.allows(plan.Change{Users: number(9)})
	mia := h.as(h.mia, h.acme)
	must(t, mia.get(mia.root+"/admin/organization"), http.StatusOK)
	h.settled()
	people, q := dbfail.Keep(t, h.main.DB()), dbfail.Watch(t, h.main.DB())
	q.Each(t, func() {
		a := mia.post(mia.root+"/admin/organization/leave", nil)
		h.settled()
		q.Unwatched(func() {
			out := h.peopleOf(h.acme) == "ada=owner"
			if said := notices(plainly(mia.lands(a))); out != strings.Contains(said, "You left") {
				t.Errorf("E15 she is out: %v, and is told %q after %d", out, said, a.status)
			}
			left, err := h.main.Leavers(h.acme)
			if err != nil {
				t.Fatal(err)
			}
			if told := h.toldBy(h.acme); out && len(left) == 0 && told != othersYet {
				t.Errorf("ORG-AC14 she is out, nothing is left to do, and the forms write to %q", told)
			} else if !out && told != allTold {
				t.Errorf("ORG-AC14 she is in it, and the forms write to %q", told)
			}
			h.in(h.acme, func(s *store.Store) {
				for id, to := range map[string]string{"form-hers": h.mia.Username, "form-hers-too": "Mia <MIA@people.example>"} {
					if _, err := s.DB().Exec("UPDATE forms SET email_to = ? WHERE id = ?", to, id); err != nil {
						t.Fatal(err)
					}
				}
			})
		})
	}, func(string) { q.Unwatched(people.Back) })
}
