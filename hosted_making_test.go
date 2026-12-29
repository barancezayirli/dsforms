package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Making and deleting a form and a waitlist of an organization (T10 of phase 2): whose they
// are stands in the main database before anybody can post to them, and a plan has so many
// forms. That one address is for one organization, and that two programs at once get one
// place, is tested in internal/service.

// makes fills in the page for a new form or waitlist, and gives what it was answered.
func makes(v *visitor, kind, name string) answer {
	v.t.Helper()
	return v.post(v.root+"/admin/"+kind+"s/new", url.Values{"name": {name}})
}

// madeAt is where whoever made one lands: a form opens on what puts it on a website (form.new).
var madeAt = regexp.MustCompile(`/admin/(?:forms/([^/]+)/(?:connect|ready)|waitlists/([^/]+)/edit)$`)

// madeID is the id of what was made, or "" when nothing was.
func madeID(a answer) string {
	if at := madeAt.FindStringSubmatch(a.to); at != nil && a.status == http.StatusFound {
		return at[1] + at[2]
	}
	return ""
}

// kinds of thing that a visitor posts to.
var kinds = []struct {
	kind, at, table string
	of              service.AddressOf
}{{"form", "/f/", "forms", service.AForm}, {"waitlist", "/w/", "waitlists", service.AWaitlist}}

// both is how many forms (or waitlists) an organization has, as its own database says and as
// the main one does. Each that is there has to have its address.
func (h *hosted) both(id, table string, of service.AddressOf) (here, addresses int) {
	h.t.Helper()
	var ids []string
	h.in(id, func(s *store.Store) {
		ids = strings.Fields(value(h.t, s.DB(), "SELECT coalesce(group_concat(id, ' '), '') FROM "+table))
	})
	all, err := h.main.Addresses(id)
	if err != nil {
		h.t.Fatal(err)
	}
	has := map[string]bool{}
	for _, a := range all {
		if a.Of == of {
			has[a.ID] = true
		}
	}
	for _, one := range ids {
		if !has[one] {
			h.t.Errorf("ORG-R6 %s is in %s and has no address in the main database, so nobody can reach it", one, table)
		}
	}
	return len(ids), len(has)
}

// refuses has a database refuse one statement, and gives what ends that. Another connection
// may still know a rule of this name that is gone: "IF NOT EXISTS" has it look again.
func refuses(t *testing.T, db *sql.DB, statement string) (again func()) {
	t.Helper()
	exec := func(s string) {
		t.Helper()
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TRIGGER IF NOT EXISTS zz_refuses BEFORE " + statement + " BEGIN SELECT RAISE(ABORT, 'zz-refused'); END")
	return func() { t.Helper(); exec("DROP TRIGGER zz_refuses") }
}

// neverWasThere is how a visitor is answered who posts to an address nobody has or had.
func (h *hosted) neverWasThere(at, accept string) answer {
	h.t.Helper()
	const id = "11111111-2222-4333-8444-555555555555"
	return asIfAt(writes(h.t, h, 900, at+id, accept, "email=zz-lost@example.org"), id)
}

// TestWhatIsMadeCanBeReachedAndWhatIsDeletedNot: from the moment its page shows it, until it
// is deleted; then it is as one that never was.
func TestWhatIsMadeCanBeReachedAndWhatIsDeletedNot(t *testing.T) { // ORG-R6, ORG-AC19, ORG-AC29
	t.Parallel()
	h := theService(t, nil)
	ada := h.as(h.ada, h.acme)
	for n, one := range kinds {
		a := makes(ada, one.kind, "Fresh one")
		id := madeID(a)
		if id == "" {
			t.Fatalf("ORG-AC18 a %s is answered %d, to %q", one.kind, a.status, a.to)
		}
		thanked(t, "the first visitor of a new "+one.kind, writes(t, h, n, one.at+id, chrome, "email=zz-first@example.org"))
		if at, err := h.main.OrganizationAt(id); at != h.acme || err != nil {
			t.Errorf("ORG-R6 the new %s is %q's, %v", one.kind, at, err)
		}
		if here, there := h.both(h.acme, one.table, one.of); here != 2 || there != 2 {
			t.Errorf("ORG-R6 there are %d %ss and %d addresses of them, want two", here, one.kind, there)
		}
		if a := h.as(h.ben, h.box).post(rootOf(h.box)+"/admin/"+one.kind+"s/"+id+"/delete", nil); a.status != http.StatusNotFound {
			t.Errorf("ORG-AC9 another organization deletes it and is answered %d", a.status)
		}
		thanked(t, "after another tried to delete it", writes(t, h, n+10, one.at+id, chrome, "email=zz-second@example.org"))

		must(t, ada.post(ada.root+"/admin/"+one.kind+"s/"+id+"/delete", nil), http.StatusFound)
		if here, there := h.both(h.acme, one.table, one.of); here != 1 || there != 1 {
			t.Errorf("ORG-R6 after deleting it there are %d %ss and %d addresses, want one", here, one.kind, there)
		}
		for _, accept := range []string{chrome, asJSON} {
			got := asIfAt(writes(t, h, 20, one.at+id, accept, "email=zz-lost@example.org"), id)
			if is := sameAnswer(got, h.neverWasThere(one.at, accept)); is != "" {
				t.Errorf("ORG-R6 a deleted %s and one that never was: %s", one.kind, is)
			}
		}
		// The program ended after the address was noted, and before anything was made.
		if err := h.main.AddAddress(h.acme, one.of, "zz-half-"+one.kind); err != nil {
			t.Fatal(err)
		}
		if is := sameAnswer(asIfAt(writes(t, h, 21, one.at+"zz-half-"+one.kind, chrome, "email=zz-lost@example.org"), "zz-half-"+one.kind), h.neverWasThere(one.at, chrome)); is != "" {
			t.Errorf("ORG-R6 an address without a %s and one that never was: %s", one.kind, is)
		}
	}
	for _, id := range []string{h.acme, h.box} {
		if n := h.has(id, "submissions", "zz-lost") + h.has(id, "waitlist_entries", "zz-lost"); n != 0 {
			t.Errorf("ORG-R6 %d that were for nobody are with %s", n, h.markOf(id))
		}
	}
}

// TestNoFormIsMadeThatNobodyCanReach: one of the two databases refuses its part. The page
// says that nothing was made, and the place is free again.
func TestNoFormIsMadeThatNobodyCanReach(t *testing.T) { // ORG-R6, ORG-AC18, E4
	t.Parallel()
	h := theService(t, nil)
	h.allows(plan.Change{Forms: number(2)}) // one place is free
	ada := h.as(h.ada, h.acme)
	addresses := func() string {
		return value(t, h.main.DB(), "SELECT count(*) || ', and gone: ' || sum(gone) FROM addresses WHERE organization_id = ?", h.acme)
	}
	fails := func(what, kind string) {
		t.Helper()
		if a := makes(ada, kind, "Fresh one"); madeID(a) != "" || a.status < 500 || strings.Contains(a.body, "zz-refused") {
			t.Errorf("ORG-R6 %s, and a new %s is answered %d, to %q", what, kind, a.status, a.to)
		}
	}
	for n, one := range kinds {
		before := addresses()
		again := refuses(t, h.main.DB(), "INSERT ON addresses")
		fails("its address can't be written", one.kind)
		again()
		if now := addresses(); now != before {
			t.Errorf("the addresses went from %s to %s, so this tests nothing", before, now)
		}
		h.in(h.acme, func(s *store.Store) {
			again := refuses(t, s.DB(), "INSERT ON "+one.table)
			fails("it can't be written itself", one.kind)
			again()
		})
		// The address was there first, and leads to nothing now.
		if now, want := addresses(), fmt.Sprintf("%d, and gone: %d", 3+2*n, 1+n); now != want {
			t.Errorf("ORG-R6 of Acme the addresses are %s, want %s", now, want)
		}
		if here, there := h.both(h.acme, one.table, one.of); here != 1 || there != 1 {
			t.Errorf("ORG-R6 there are %d %ss and %d addresses of them, want one", here, one.kind, there)
		}
		if id := madeID(makes(ada, one.kind, "Fresh one")); id == "" {
			t.Errorf("ORG-AC18 the place of a %s that was not made is not free again", one.kind)
		}
	}
}

// TestWhatCouldNotBeDeletedGoesOn: its own database refuses the delete, so it is there, with
// its address and its place, and visitors reach it.
func TestWhatCouldNotBeDeletedGoesOn(t *testing.T) { // ORG-R6, ORG-AC18
	t.Parallel()
	h := theService(t, nil)
	ada := h.as(h.ada, h.acme)
	for n, one := range kinds {
		id := madeID(makes(ada, one.kind, "Fresh one"))
		var a answer
		h.in(h.acme, func(s *store.Store) {
			again := refuses(t, s.DB(), "DELETE ON "+one.table)
			a = ada.post(ada.root+"/admin/"+one.kind+"s/"+id+"/delete", nil)
			again()
		})
		if a.status < 500 {
			t.Errorf("ORG-R6 a %s that could not be deleted is answered %d, to %q", one.kind, a.status, a.to)
		}
		if here, there := h.both(h.acme, one.table, one.of); here != 2 || there != 2 {
			t.Errorf("ORG-AC18 after a delete that failed there are %d %ss and %d addresses of them, want two", here, one.kind, there)
		}
		thanked(t, "a visitor of a "+one.kind+" that could not be deleted", writes(t, h, n, one.at+id, chrome, "email=zz-still@example.org"))
	}
}

// TestADeleteThatIsHalfDoneLeadsNowhere: the form went, and the main database can't note it.
func TestADeleteThatIsHalfDoneLeadsNowhere(t *testing.T) { // ORG-R6
	t.Parallel()
	h := theService(t, nil)
	ada := h.as(h.ada, h.acme)
	for _, one := range kinds {
		id := madeID(makes(ada, one.kind, "Fresh one"))
		again := refuses(t, h.main.DB(), "UPDATE ON addresses")
		a := ada.post(ada.root+"/admin/"+one.kind+"s/"+id+"/delete", nil)
		again()
		var left string
		h.in(h.acme, func(s *store.Store) {
			left = value(t, s.DB(), "SELECT count(*) FROM "+one.table+" WHERE id = ?", id)
		})
		if left == "0" != (a.status == http.StatusFound) {
			t.Errorf("ORG-R6 deleting a %s is answered %d, and %s of it is left", one.kind, a.status, left)
		}
		if left != "0" {
			continue
		}
		if is := sameAnswer(asIfAt(writes(t, h, 1, one.at+id, chrome, "email=zz-lost@example.org"), id), h.neverWasThere(one.at, chrome)); is != "" {
			t.Errorf("ORG-R6 a deleted %s whose address could not be noted, and one that never was: %s", one.kind, is)
		}
	}
}

// TestAPlanHasSoManyForms: one more is refused with the number that holds now, and those that
// are there go on, however many they are.
func TestAPlanHasSoManyForms(t *testing.T) { // ORG-AC18, ORG-AC29, ORG-D15, E10
	t.Parallel()
	h := theService(t, withContact)
	ada := h.as(h.ada, h.acme)
	forms := func() string {
		t.Helper()
		here, there := h.both(h.acme, "forms", service.AForm)
		return fmt.Sprint(here, " and ", there)
	}
	refused := func(when string, plan int) {
		t.Helper()
		before := forms()
		// Counted as the refusal counts: each address that is not gone.
		_, there := h.both(h.acme, "forms", service.AForm)
		says := fmt.Sprintf("You use %d of %d form", there, plan)
		a := makes(ada, "form", "One too many")
		page := ada.lands(a)
		one := notice(t, page, says)
		one.saysAll(t, "limit.reached", "The forms you have keep working.")
		one.asksUs(t, "limit.reached", true)
		if !slices.ContainsFunc(page.elements, func(e element) bool { return e.attr("name") == "name" && e.attr("value") == "One too many" }) {
			t.Errorf("ORG-AC18 %s the name that was typed is not on the page any more", when)
		}
		if madeID(a) != "" || a.status >= 500 || !strings.Contains(page.words, says) {
			t.Errorf("ORG-AC18 %s a new form is answered %d, to %q, and the page says %q; want %q", when, a.status, a.to, mainOf(page).words, says)
		}
		if now := forms(); now != before {
			t.Errorf("ORG-AC18 %s the forms and addresses went from %s to %s", when, before, now)
		}
	}
	makesOne := func(when string) (id string) {
		t.Helper()
		a := makes(ada, "form", "One more")
		if id = madeID(a); id == "" {
			t.Fatalf("ORG-AC18 %s a new form is answered %d, to %q: %q", when, a.status, a.to, mainOf(a).words)
		}
		return id
	}
	h.allows(plan.Change{Forms: number(2)})
	second := makesOne("with one of two")
	refused("with two of two", 2)
	h.allows(plan.Change{Forms: number(1)})
	refused("with two and a plan for one", 1)
	h.except(h.acme, plan.Change{Forms: number(3)})
	third := makesOne("with an exception for three")
	refused("with three by the exception", 3)
	if err := h.main.EndException(h.acme); err != nil {
		t.Fatal(err)
	}
	refused("after the exception", 1)

	// What is there goes on: it takes messages, and its settings are saved.
	for n, id := range []string{"zz-acme-f", second, third} {
		thanked(t, "a form over the plan", writes(t, h, n, "/f/"+id, chrome, "message=zz-goes-on"))
	}
	if got := h.fate(h.acme, "zz-goes-on"); got != (fate{In: 3}) {
		t.Errorf("E10 with more forms than the plan has their messages are %+v, want all in", got)
	}
	must(t, ada.post(ada.root+"/admin/forms/"+third+"/edit", url.Values{"name": {"zz-renamed"}}), http.StatusFound)
	// A waitlist is no form, and another organization has its own.
	if a := makes(ada, "waitlist", "One more"); madeID(a) == "" {
		t.Errorf("ORG-D15 with no form left a waitlist is answered %d, to %q", a.status, a.to)
	}
	h.allows(plan.Change{Forms: number(2)})
	if a := makes(h.as(h.ben, h.box), "form", "Theirs"); madeID(a) == "" {
		t.Errorf("ORG-AC18 another organization, with a place free, is answered %d, to %q", a.status, a.to)
	}
	// A deleted one makes room, once they are fewer than the plan has.
	for _, id := range []string{third, second} {
		refused("before deleting", 2)
		must(t, ada.post(ada.root+"/admin/forms/"+id+"/delete", nil), http.StatusFound)
	}
	// An address that a crash left without its form has a place too, until it is cleared.
	if err := h.main.AddAddress(h.acme, service.AForm, "zz-half"); err != nil {
		t.Fatal(err)
	}
	refused("with one form and an address without one", 2)
	if err := h.main.AddressLost(h.acme, "zz-half", support.SurelyLost); err != nil {
		t.Fatal(err)
	}
	makesOne("after two were deleted")
	refused("with that place taken", 2)

	// Whoever may make none is told that, and not what the plan has.
	mia := h.as(h.mia, h.acme)
	h.becomes(h.mia, h.acme, roles.Member)
	a := makes(mia, "form", "zz-by-a-member")
	if is := isRefusal(mia, "POST", a); is != "" {
		t.Errorf("ORG-AC12 with no form left a member's new one is no refusal: %s", is)
	}
	if words := mia.lands(a).words; strings.Contains(words, "Your plan") {
		t.Errorf("ORG-AC12 a member who may make no form is told of the plan: %q", words)
	}
}

// TestTheLastPlaceOnTwoPages: two people press at once, while another program has the turn.
func TestTheLastPlaceOnTwoPages(t *testing.T) { // ORG-AC18, E5
	t.Parallel()
	h := theService(t, nil)
	h.allows(plan.Change{Forms: number(2)})
	h.becomes(h.mia, h.acme, roles.Admin)
	who := []*visitor{h.as(h.ada, h.acme), h.as(h.mia, h.acme)}
	for _, v := range who {
		must(t, v.get(v.root+"/admin/forms/new"), http.StatusOK)
	}
	h.settled()
	letGo := dbfail.HoldTurn(t, filepath.Join(h.dir, "service.db"))
	answers := make([]answer, len(who))
	var both sync.WaitGroup
	for n, v := range who {
		both.Go(func() { answers[n] = makes(v, "form", fmt.Sprint("From page ", n)) })
	}
	if err := support.Until("a page to wait for the turn", func() (bool, string, error) {
		n := h.main.DB().Stats().InUse
		return n > 0, fmt.Sprint(n, " connections in use"), nil
	}); err != nil {
		t.Error(err)
	}
	letGo()
	both.Wait()
	done := 0
	for n, a := range answers {
		if madeID(a) != "" {
			done++
			continue
		}
		if page := who[n].lands(a); a.status >= 500 || !strings.Contains(page.words, []string{"You use", "uses"}[n]+" 2 of 2 forms") { // Ada owns it, Mia does not
			t.Errorf("E5 the one that came second is answered %d, to %q, and the page says %q", a.status, a.to, mainOf(page).words)
		}
	}
	here, there := h.both(h.acme, "forms", service.AForm)
	if done != 1 || here != 2 || there != 2 {
		t.Errorf("E5 of two for the last place %d were made; there are %d forms and %d addresses, want two", done, here, there)
	}
}

// TestInTroubleNoFormIsLeftWithoutItsAddress: each question to either database refused, as
// a form is made and as it is deleted.
func TestInTroubleNoFormIsLeftWithoutItsAddress(t *testing.T) { // ORG-R6, ORG-AC18, E4, E15
	t.Parallel()
	h := theService(t, nil)
	ada := h.as(h.ada, h.acme)
	must(t, ada.get(ada.root+"/admin/forms"), http.StatusOK)
	h.settled()
	session := ada.cookie("formward_session")
	count := func() (n int) {
		n, _ = h.both(h.acme, "forms", service.AForm) // each with its address, or it is an error
		return n
	}
	sweep := func(db *sql.DB, where string) {
		t.Helper()
		q := dbfail.Watch(t, db)
		before := 0
		var a answer
		q.Each(t, func() {
			q.Unwatched(func() { ada.hold("formward_session", session); before = count() })
			a = makes(ada, "form", "Fresh one")
			h.settled()
		}, func(refused string) {
			q.Unwatched(func() {
				now := count()
				if madeID(a) != "" && now != before+1 || madeID(a) == "" && now != before {
					t.Errorf("E4 %s, %s: the page answers %d, to %q, and the forms went from %d to %d", where, refused, a.status, a.to, before, now)
				}
				if madeID(a) == "" && a.status < 400 && a.to == "" {
					t.Errorf("E4 %s, %s: nothing was made, and the page answers %d", where, refused, a.status)
				}
			})
		})
	}
	sweep(h.main.DB(), "in the main database")
	h.in(h.acme, func(s *store.Store) { sweep(s.DB(), "in the organization's") })
}
