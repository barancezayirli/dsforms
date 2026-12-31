package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Whoever may delete the forms of a suspended organization deletes single ones, from a list that stands by itself (T74
// of phase 6). What is expected comes from planning/specs/ready-to-launch.md (LCH-R18, LCH-AC17) and the design's E6;
// the question before it is that of the form's settings. That nothing else opens with it is held for every route by
// TestEveryRouteOfASuspendedOrganization too. The way with the keyboard, and how it looks, is in e2e/suspended.spec.ts.

const (
	formsPage   = "/admin/organization/forms"
	deletesForm = "Delete a form"
	formDeleted = "Form deleted."
	noFormsLeft = "No forms"
)

// ---- the page ----

// formInList is one form in the list: its id, what stands beside its button, and what is asked first.
type formInList struct {
	id, says, asks string
	sends          url.Values // with the yes to the question, as the script sends it
}

// bothCounts are the two questions of the store by which a page says how many messages a form has.
var bothCounts = []string{"(*Store).PerFormStats", "(*Store).Waiting"}

var deletesAt = regexp.MustCompile(`/admin/forms/([^/]+)/delete$`)

// formsOn are the forms that a page has a button for, from top to bottom.
func formsOn(t *testing.T, a answer) (all []formInList) {
	t.Helper()
	for before, rest, found := strings.Cut(mainOf(a).body, "<form"); found; {
		piece, after, _ := strings.Cut(rest, "</form>")
		els, button := readHTML("<form" + piece)
		if at := deletesAt.FindStringSubmatch(els[0].attr("action")); at != nil {
			id, err := url.PathUnescape(at[1])
			if err != nil {
				t.Fatal(err)
			}
			_, says := readHTML(before)
			one := formInList{id: id, says: bare(says), asks: els[0].attr("data-confirm-title") + " " + els[0].attr("data-confirm"), sends: url.Values{}}
			for _, el := range els[1:] {
				if el.name == "input" && !el.has("data-ask") {
					one.sends.Add(el.attr("name"), el.attr("value"))
				}
			}
			if !strings.EqualFold(els[0].attr("method"), "post") || strings.TrimSpace(button) != "Delete form" {
				t.Errorf("LCH-R18 the button of %s says %q and sends by %q", id, button, els[0].attr("method"))
			}
			all = append(all, one)
		}
		before, rest, found = strings.Cut(after, "<form")
	}
	return all
}

func idsOf(all []formInList) (ids []string) {
	for _, one := range all {
		ids = append(ids, one.id)
	}
	slices.Sort(ids)
	return ids
}

// listOfForms is the page of a suspended organization on which single forms are deleted.
func (v *visitor) listOfForms() answer {
	v.t.Helper()
	page := must(v.t, v.get(v.root+formsPage), http.StatusOK)
	v.isTheList("the list", page)
	return page
}

// isTheList fails unless it is that page, by itself.
func (v *visitor) isTheList(what string, a answer) {
	v.t.Helper()
	if a.status != http.StatusOK || a.path != v.root+formsPage || !slices.Contains(headingsOf(a), "1 "+deletesForm) {
		v.t.Fatalf("LCH-AC17 %s: it is %s (%d) with the headings %q, want the page %q", what, a.path, a.status, headingsOf(a), deletesForm)
	}
	v.hasNoMenu("organization/forms, "+what, a, acmeName)
}

// deletesOne presses the button of a form on a page, with a yes to the question.
func (v *visitor) deletesOne(page answer, id string) answer {
	v.t.Helper()
	for _, one := range formsOn(v.t, page) {
		if one.id == id {
			return v.post(v.root+"/admin/forms/"+url.PathEscape(id)+"/delete", one.sends)
		}
	}
	v.t.Fatalf("LCH-R18 %s has no button for the form %s: %.400q", page.path, id, page.words)
	return answer{}
}

// formsOf are the ids of the forms that an organization has.
func (h *hosted) formsOf(id string) (all []string) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		forms, err := s.Forms(access.AllForms())
		if err != nil {
			h.t.Fatal(err)
		}
		for _, one := range forms {
			all = append(all, one.ID)
		}
	})
	slices.Sort(all)
	return all
}

// takesInto puts messages into a form, as they came: none is held, and none waits.
func (h *hosted) takesInto(id, form, word string, n int) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		for i := range n {
			if _, err := s.TakeSubmission(store.Submission{ID: fmt.Sprintf("%s-%d", word, i), FormID: form, CreatedAt: h.now(), RawData: `{"name":"` + word + `"}`}, store.Allow(h.now(), 1_000_000, 0, 14)); err != nil {
				h.t.Fatal(err)
			}
		}
	})
}

// keeps notes all that these organizations have, and which addresses are theirs, to see what changed.
func (h *hosted) keeps(ids ...string) (changed func() string) {
	h.t.Helper()
	h.settled()
	kept, addresses := map[string]*dbfail.Kept{}, map[string]string{}
	for _, id := range ids {
		h.sendsNoMore(id)
		h.in(id, func(s *store.Store) { kept[id] = dbfail.Keep(h.t, s.DB()) })
		addresses[id] = h.addressesOf(id)
	}
	return func() (out string) {
		h.settled()
		for _, id := range ids {
			out += kept[id].Changed()
			if now := h.addressesOf(id); now != addresses[id] {
				out += fmt.Sprintf("the addresses are %s, and were %s\n", now, addresses[id])
			}
		}
		return out
	}
}

// ofTheRest is what an organization has that has none of these words in it, but for the words of a search, which stand in rows
// of all messages together, and the bytes of files.
func ofTheRest(t *testing.T, s *store.Store, words ...string) []string {
	t.Helper()
	return slices.DeleteFunc(dbfail.RowsWithout(t, s.DB(), words...), func(row string) bool {
		return strings.HasPrefix(row, "submissions_fts") || strings.HasPrefix(row, "freebie_files: ")
	})
}

// ---- who ----

// TestWhoDeletesAFormOfASuspendedOrganization: an owner and an admin have the way there, and the page. A member is told
// that it is suspended, whatever they ask for, and whoever is in another one that there is no such page.
func TestWhoDeletesAFormOfASuspendedOrganization(t *testing.T) { // LCH-R18, LCH-AC17, design E6
	t.Parallel()
	h := theService(t, withContact)
	h.suspends(h.acme)
	changed := h.keeps(h.acme)
	h.everyRole(func(role roles.Role, v *visitor) {
		closed, page := v.get(v.root+"/admin"), v.get(v.root+formsPage)
		if !isSuspendedPage(closed, acmeName) {
			t.Fatalf("LCH-AC11 the page of an %s is answered %d", role, closed.status)
		}
		if role == roles.Member {
			if closed.hasLink(deletesForm) {
				t.Errorf("LCH-R18 a member is led to where forms are deleted")
			}
			at := v.root + "/admin/forms/zz-acme-f/delete"
			for what, a := range map[string]answer{"the page": page, "the button": v.post(at, nil), "the button, not asked yet": v.post(at, first)} {
				if !isSuspendedPage(a, acmeName) {
					t.Errorf("LCH-R18 a member asks for %s and is answered %d, to %q: %.200q", what, a.status, a.to, saidBy(a))
				}
				a.saysNone(t, "LCH-R18 a member, "+what, "Quotes zz-acme", deletesForm)
			}
			return
		}
		if to := closed.link(t, deletesForm); to != v.root+formsPage {
			t.Errorf("LCH-AC17 the page of an %s leads to %q", role, to)
		}
		if i := slices.IndexFunc(closed.elements, func(el element) bool { return el.name == "a" && el.attr("href") == v.root+formsPage }); i < 0 || !strings.Contains(" "+closed.elements[i].attr("class")+" ", " btn-quiet ") {
			t.Errorf("LCH-AC17 to an %s the link is not a quiet one", role)
		}
		v.isTheList("for an "+string(role), page)
		if is := formsOn(t, page); len(is) != 1 || is[0].id != "zz-acme-f" || !strings.Contains(is[0].says, "Quotes zz-acme") || !strings.Contains(is[0].says, "6 messages") {
			t.Errorf("LCH-AC17 to an %s the list has %+v, want the one form with its six messages", role, is)
		}
		for _, a := range []answer{closed, page} {
			if strings.Contains(saidBy(a), itsReason) {
				t.Errorf("org.suspended an %s is told the reason at %s, which went by email", role, a.path)
			}
		}
	})
	ben, nobody := h.as(h.ben, h.box), newVisitor(t, h)
	for what, ask := range map[string]func(v *visitor, root string) answer{
		"the page":   func(v *visitor, root string) answer { return v.get(root + formsPage) },
		"the button": func(v *visitor, root string) answer { return v.post(root+"/admin/forms/zz-acme-f/delete", nil) },
	} {
		a, never := asIfAt(ask(ben, rootOf(h.acme)), h.acme), asIfAt(ask(ben, rootOf(neverWas)), neverWas)
		if is := sameAnswer(a, never); is != "" || a.status != http.StatusNotFound {
			t.Errorf("LCH-R18 somebody of another organization asks for %s and is answered %d, and otherwise than for one that never was: %s", what, a.status, is)
		}
		if a := nobody.lands(ask(nobody, rootOf(h.acme))); strings.Contains(saidBy(a), "suspended") || strings.Contains(a.words, "Quotes") || a.buttonOf("Sign in") == nil {
			t.Errorf("LCH-R18 somebody who is not signed in asks for %s and comes to %s (%d): %.200q", what, a.path, a.status, saidBy(a))
		}
	}
	if is := changed(); is != "" {
		t.Errorf("LCH-R18 nobody deleted anything, and this changed:\n%s", is)
	}
}

// TestWhoMayDeleteIsAskedAtTheButton too: an admin has the page open and is made a member, and the other way round.
func TestWhoMayDeleteIsAskedAtTheButton(t *testing.T) { // LCH-R18
	t.Parallel()
	h := theService(t, withContact)
	h.becomes(h.mia, h.acme, roles.Admin)
	h.suspends(h.acme)
	mia := h.as(h.mia, h.acme)
	page := mia.listOfForms()
	h.becomes(h.mia, h.acme, roles.Member)
	if a := mia.deletesOne(page, "zz-acme-f"); !isSuspendedPage(a, acmeName) {
		t.Errorf("LCH-R18 somebody who is a member since is answered %d, to %q", a.status, a.to)
	}
	areNow(t, "LCH-R18 the forms", h.formsOf(h.acme), []string{"zz-acme-f"})
	h.becomes(h.mia, h.acme, roles.Admin)
	mia.isTheList("deleted by an admin", mia.lands(mia.deletesOne(page, "zz-acme-f")))
	areNow(t, "LCH-R18 the forms", h.formsOf(h.acme), []string(nil))
}

// ---- deleting ----

// TestAFormOfASuspendedOrganizationIsDeleted with everything it has: messages, held ones, one that waits, what happens
// after a submit, and what it gives. The two others stay as they are, until they are deleted as well.
func TestAFormOfASuspendedOrganizationIsDeleted(t *testing.T) { // LCH-R18, LCH-AC17
	t.Parallel()
	h := theService(t, withContact)
	h.hasFreebies(true)
	ada := h.as(h.ada, h.acme)
	h.addsForm(h.acme, store.Form{ID: "zz-gone-f", Name: "zz-gone quotes", EmailTo: "zz-gone@people.example", WebhookURL: "https://hooks.example/zz-gone", WebhookFormat: "slack"})
	h.addsForm(h.acme, store.Form{ID: "zz-calm-f", Name: "Careers"})
	h.gives(h.acme, "zz-gone-f", "zz-gone.pdf", []byte("zz-gone, the price list"))
	h.takesInto(h.acme, "zz-gone-f", "zz-gone", 3)
	h.waitsAt(h.acme, h.now(), "zz-gone-w", "zz-gone-f", "", 1)
	h.in(h.acme, func(s *store.Store) {
		held(t, s, "zz-gone-f", "zz-gone-h", time.Hour, map[string]string{"message": "zz-gone offer"})
		hasFailed(t, s, "zz-gone-0", "zz-gone-run")
	})
	h.suspends(h.acme)
	h.settled()
	h.sendsNoMore(h.acme)
	var others []string
	h.in(h.acme, func(s *store.Store) {
		if those := dbfail.Holding(t, s.DB(), "zz-gone"); len(those) < 5 {
			t.Fatalf("the form stands only in %q, so this tests little", those)
		}
		others = ofTheRest(t, s, "zz-gone")
	})

	page := ada.listOfForms()
	if got := formsOn(t, page); !slices.Equal(idsOf(got), []string{"zz-acme-f", "zz-calm-f", "zz-gone-f"}) {
		t.Fatalf("LCH-AC17 the list has the forms %q, want all three", idsOf(got))
	}
	done := ada.deletesOne(page, "zz-gone-f")
	if (done.status != http.StatusFound && done.status != http.StatusSeeOther) || done.to != ada.root+formsPage {
		t.Errorf("LCH-R18 the button is answered %d, to %q; want back to the list", done.status, done.to)
	}
	after := ada.lands(done)
	ada.isTheList("one deleted", after)
	if got := idsOf(formsOn(t, after)); notices(after) != formDeleted || !slices.Equal(got, []string{"zz-acme-f", "zz-calm-f"}) || strings.Contains(after.words, "zz-gone") {
		t.Errorf("LCH-R18 the list says %q and has %q, want %q and the two others", notices(after), got, formDeleted)
	}
	if again := ada.listOfForms(); notices(again) != "" {
		t.Errorf("LCH-R18 opened once more the list still says %q", notices(again))
	}
	h.settled()
	h.in(h.acme, func(s *store.Store) {
		if those := dbfail.Holding(t, s.DB(), "zz-gone"); len(those) > 0 {
			t.Errorf("LCH-AC17 what is left of the form stands in %q", those)
		}
		if files := value(t, s.DB(), "SELECT count(*) FROM freebie_files"); files != "0" {
			t.Errorf("LCH-AC17 what the form gave is still kept: %s pieces", files)
		}
		dbfail.SameRows(t, "LCH-AC17 of what is not the form's", ofTheRest(t, s, "zz-gone"), others)
	})
	areNow(t, "LCH-AC17 the addresses", h.addressesOf(h.acme), "zz-acme-f zz-acme-w zz-calm-f")
	if a := writes(t, h, 2, "/f/zz-calm-f", chrome, "email=zz-lost@example.org"); a.status < 400 || a.status > 499 || !strings.Contains(strings.ToLower(a.words), "closed") {
		t.Errorf("design E6 another form is answered %d: %.200q; want that it is closed", a.status, a.words)
	}

	// The last ones.
	for _, id := range []string{"zz-acme-f", "zz-calm-f"} {
		after = ada.lands(ada.deletesOne(after, id))
		ada.isTheList(id+" deleted", after)
		if notices(after) != formDeleted {
			t.Errorf("LCH-R18 after %s was deleted the list says %q", id, notices(after))
		}
	}
	for what, a := range map[string]answer{"after the last": after, "opened again": ada.listOfForms()} {
		empty := slices.ContainsFunc(a.elements, func(el element) bool { return el.attr("class") == "empty" })
		if len(formsOn(t, a)) != 0 || !empty || !strings.Contains(a.reads(), noFormsLeft) {
			t.Errorf("LCH-R18 %s the list says %.300q, want the part for nothing with %q", what, mainOf(a).reads(), noFormsLeft)
		}
		a.saysNone(t, "LCH-R18 "+what, "New form", "Create your first form")
	}
	if !isSuspendedPage(ada.get(ada.root+"/admin/forms"), acmeName) {
		t.Error("LCH-AC17 the forms are open to them now")
	}
	h.restores(h.acme)
	if is := sameAnswer(asIfAt(writes(t, h, 1, "/f/zz-gone-f", chrome, "email=zz-lost@example.org"), "zz-gone-f"), h.neverWasThere("/f/", chrome)); is != "" {
		t.Errorf("LCH-AC17 once it is open again, the address of the deleted form and one that never was: %s", is)
	}
}

// TestTheListAsksWhatTheSettingsAsk before a form is deleted, and says how many messages each has: none, one, several, some
// that wait, and one whose address is somebody else's now.
func TestTheListAsksWhatTheSettingsAsk(t *testing.T) { // LCH-R18, T15-AC2, ORG-R13, ORG-AC31
	t.Parallel()
	h := theService(t, withContact)
	ada := h.as(h.ada, h.acme)
	has := map[string]int{"zz-none": 0, "zz-one": 1, "zz-many": 12, "zz-lost": 2, "zz-waits": 3, "zz-only": 0, "zz-each": 1, "zz-acme-f": 6}
	line := map[string]string{"zz-none": "0 messages", "zz-one": "1 message", "zz-many": "12 messages", "zz-lost": "2 messages", "zz-acme-f": "6 messages",
		"zz-waits": "3 messages, 7 waiting", "zz-only": "0 messages, 7 waiting", "zz-each": "1 message, 1 waiting"}
	for form, n := range has {
		if form != "zz-acme-f" {
			h.addsForm(h.acme, store.Form{ID: form, Name: "Of " + form})
			h.takesInto(h.acme, form, form, n)
		}
	}
	for form, n := range map[string]int{"zz-waits": 7, "zz-only": 7, "zz-each": 1} {
		h.waitsAt(h.acme, h.now(), "later-"+form, form, "", n)
	}
	h.losesAddress("zz-lost", false)
	asked := map[string]string{}
	for form := range has {
		asked[form] = ada.question(ada.at("/forms/"+form+"/edit"), "/admin/forms/"+form+"/delete")
	}
	if !strings.Contains(asked["zz-waits"], "7 that wait") || strings.Contains(asked["zz-lost"], "The address stops") || !strings.Contains(asked["zz-one"], "Its 1 submission goes with it") {
		t.Fatalf("the settings ask %q, so this tests little", asked)
	}
	h.suspends(h.acme)
	all := formsOn(t, ada.listOfForms())
	if len(all) != len(has) {
		t.Fatalf("LCH-AC17 the list has %q, want %d", idsOf(all), len(has))
	}
	for _, one := range all {
		if one.asks != asked[one.id] {
			t.Errorf("LCH-R18 before %s is deleted the list asks\n%q, and the settings\n%q", one.id, one.asks, asked[one.id])
		}
		if !strings.HasSuffix(one.says, " "+line[one.id]) {
			t.Errorf("LCH-AC17 beside %s it says %q, want %q", one.id, one.says, line[one.id])
		}
	}
}

// TestNamesOfFormsAreOnlyNamesInTheList, whatever somebody typed there: the page is made of the same as with plain ones.
func TestNamesOfFormsAreOnlyNamesInTheList(t *testing.T) { // LCH-R18
	t.Parallel()
	names := []string{
		`<script>alert("qq-0")</script>`, `qq-1"><img src=x onerror=alert(1)>`, "qq-2\u202egnp.exe", `qq-3' data-confirm-title='x`, "qq-4 {{.Root}} %s %!d", "qq-5 " + strings.Repeat("W", 300),
		"qq-6 \u0627\u0644\u0646\u0645\u0627\u0630\u062c", "qq-7\n\tnext", "qq-8 the same", "qq-8 the same", "</form></main>qq-9",
	}
	shape := func(called func(n int) string) (a answer, made []string) {
		h := theService(t, withContact)
		for n := range names {
			h.addsForm(h.acme, store.Form{ID: fmt.Sprintf("zz-n%02d", n), Name: called(n)})
		}
		h.suspends(h.acme)
		ada := h.as(h.ada, h.acme)
		a = ada.listOfForms()
		for _, el := range a.elements {
			if el.name != "wbr" {
				made = append(made, el.name)
			}
		}
		after := ada.lands(ada.deletesOne(a, "zz-n01"))
		ada.isTheList("one deleted", after)
		if notices(after) != formDeleted || len(formsOn(t, after)) != len(names) {
			t.Errorf("LCH-R18 of a form called %q the list says %q, and has %d", called(1), notices(after), len(formsOn(t, after)))
		}
		return a, made
	}
	_, want := shape(func(n int) string { return fmt.Sprint("Plain ", n) })
	a, got := shape(func(n int) string { return names[n] })
	if !slices.Equal(got, want) {
		t.Errorf("LCH-R18 with these names the page is made of\n%q, and with plain ones of\n%q", got, want)
	}
	for _, one := range formsOn(t, a) {
		var n int
		if _, err := fmt.Sscanf(one.id, "zz-n%d", &n); err != nil {
			continue // the one of every folder
		}
		for where, text := range map[string]string{"the list": one.says, "the question": one.asks} {
			if mark := regexp.MustCompile(`qq-\d`).FindString(names[n]); !strings.Contains(text, mark) {
				t.Errorf("LCH-R18 %s of the form called %q says %q", where, names[n], text)
			}
		}
	}
}

// TestManyFormsAreListedAtOnce: each has its button, and the page asks the databases no more than with one.
func TestManyFormsAreListedAtOnce(t *testing.T) { // LCH-R18, LCH-AC17
	t.Parallel()
	const many = 400
	h := theService(t, withContact)
	h.suspends(h.acme)
	ada := h.as(h.ada, h.acme)
	_ = ada.listOfForms()
	h.settled()
	h.in(h.acme, func(s *store.Store) {
		own, main := dbfail.Watch(t, s.DB()), dbfail.Watch(t, h.main.DB())
		asks := func() (n int) {
			return own.During(nil, func() {
				n = main.During(nil, func() {
					must(t, ada.get(ada.root+formsPage), http.StatusOK)
					h.settled() // which organization somebody used last is written beside the page
				})
			}) + n
		}
		few := asks()
		if _, err := s.DB().Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
			INSERT INTO forms (id, name) SELECT 'zz-many-' || i, 'Form ' || i FROM n`, many); err != nil {
			t.Fatal(err)
		}
		if now := asks(); now != few {
			t.Errorf("LCH-R18 with one form the page asks %d times, and with %d it asks %d times", few, many+1, now)
		}
	})
	page := ada.listOfForms()
	if got := formsOn(t, page); len(got) != many+1 {
		t.Errorf("LCH-AC17 of %d forms the list has %d", many+1, len(got))
	}
	after := ada.lands(ada.deletesOne(page, "zz-many-399"))
	if got := idsOf(formsOn(t, after)); len(got) != many || slices.Contains(got, "zz-many-399") {
		t.Errorf("LCH-R18 one deleted, the list has %d, want %d without it", len(got), many)
	}
}

// ---- nothing else ----

// TestNothingElseOpensWithTheFormsThatAreDeleted: not another way of asking for the two addresses, and nothing whose
// address looks like them. Every other route is asked in TestEveryRouteOfASuspendedOrganization.
func TestNothingElseOpensWithTheFormsThatAreDeleted(t *testing.T) { // LCH-R18, LCH-AC17, design E6
	t.Parallel()
	h := theService(t, withContact)
	h.suspends(h.acme)
	changed := h.keeps(h.acme)
	const one = "/admin/forms/zz-acme-f"
	h.everyRole(func(role roles.Role, v *visitor) {
		for _, ask := range []string{
			"POST " + formsPage, "PUT " + formsPage, "DELETE " + formsPage, "GET " + one + "/delete", "HEAD " + one + "/delete", "PUT " + one + "/delete", "DELETE " + one + "/delete", "DELETE " + one,
			"GET " + formsPage + "/", "GET " + formsPage + "/zz-acme-f", "POST " + formsPage + "/zz-acme-f/delete", "GET " + formsPage + "x", "GET /admin/organization/Forms", "GET /admin/organization",
			"POST " + one + "/delete/", "POST " + one + "/delete/again", "POST " + one + "/x/delete", "POST " + one + "%2Fx/delete", "POST " + one + "/Delete", "POST " + one + "/deleted", "POST /admin/forms//delete", "POST /admin/forms/delete",
			"POST " + one + "/submissions/zz-acme-1/delete", "POST " + one + "/submissions/bulk-delete", "POST /admin/submissions/zz-acme-1/delete", "POST /admin/waitlists/zz-acme-w/delete",
			"POST /admin/rules/" + h.rules["zz-acme"] + "/delete", "POST /admin/quarantine/delete", "GET " + one, "GET " + one + "/edit", "POST " + one + "/edit", "GET /admin/forms?delete", "GET /admin/waitlists",
		} {
			method, path, _ := strings.Cut(ask, " ")
			a := v.send(asBrowser(method, v.root+path))
			if !isSuspendedPage(a, acmeName) && (method != http.MethodHead || a.status != http.StatusForbidden) {
				t.Errorf("LCH-AC17 %s of an %s is answered %d, to %q: %.200q; want that it is suspended", ask, role, a.status, a.to, saidBy(a))
			}
			if strings.Contains(a.words, "Quotes zz-acme") || strings.Contains(a.words, "Launch zz-acme") {
				t.Errorf("LCH-AC17 %s of an %s shows what the organization has: %.300q", ask, role, a.words)
			}
			if is := changed(); is != "" {
				t.Fatalf("LCH-AC17 %s of an %s changed something:\n%s", ask, role, is)
			}
		}
	})
}

// TestTheButtonDeletesNothingThatIsNotAFormOfTheirs: one of another organization, whoever is in both, one that is gone, one
// that never was, and a waitlist. Each is "not found", and stands by itself.
func TestTheButtonDeletesNothingThatIsNotAFormOfTheirs(t *testing.T) { // LCH-R18
	t.Parallel()
	h := theService(t, withContact)
	h.becomes(h.mia, h.acme, roles.Owner)
	h.becomes(h.mia, h.box, roles.Owner)
	h.addsForm(h.acme, store.Form{ID: "zz-gone-f", Name: "Gone"})
	h.suspends(h.acme)
	mia := h.as(h.mia, h.acme)
	page := mia.listOfForms()
	if got := idsOf(formsOn(t, page)); !slices.Equal(got, []string{"zz-acme-f", "zz-gone-f"}) || strings.Contains(page.words, "zz-box") {
		t.Errorf("LCH-R18 the list has %q, want what is of this organization alone", got)
	}
	mia.lands(mia.deletesOne(page, "zz-gone-f"))
	changed := h.keeps(h.acme, h.box)
	for what, id := range map[string]string{"another organization's": "zz-box-f", "one that is gone": "zz-gone-f", "one that never was": "zz-never-f", "a waitlist": "zz-acme-w", "a quote": "%27", "two dots": "%2e%2e", "a name of a page": "new"} {
		for how, form := range map[string]url.Values{"": nil, ", not asked yet": first} {
			a := mia.post(mia.root+"/admin/forms/"+id+"/delete", form)
			if a.status != http.StatusNotFound || strings.Contains(a.words, formDeleted) {
				t.Errorf("LCH-R18 %s%s is answered %d, to %q; want \"not found\"", what, how, a.status, a.to)
			}
			mia.hasNoMenu("what is not found", a, acmeName)
			if is := changed(); is != "" {
				t.Fatalf("LCH-R18 %s%s changed something:\n%s", what, how, is)
			}
		}
	}
	if after := mia.listOfForms(); notices(after) != "" {
		t.Errorf("LCH-R18 nothing was deleted, and the list says %q", notices(after))
	}
}

// ---- meanwhile ----

// TestTheListWhenItIsNotSuspended: whoever opens its address is led to the forms. Opened again while somebody had the list
// before them, the button deletes as on any day; suspended while they had the settings, it leads to the list.
func TestTheListWhenItIsNotSuspended(t *testing.T) { // LCH-R18, LCH-R11
	t.Parallel()
	h := theService(t, withContact)
	for _, id := range []string{"zz-f1", "zz-f2", "zz-f3"} {
		h.addsForm(h.acme, store.Form{ID: id, Name: "Called " + id})
	}
	h.becomes(h.mia, h.acme, roles.Admin)
	for _, v := range []*visitor{h.as(h.ada, h.acme), h.as(h.mia, h.acme)} {
		if a := v.get(v.root + formsPage); a.status < 300 || a.status > 399 || a.to != v.root+"/admin/forms" {
			t.Errorf("LCH-R18 of one that is not suspended the list is answered %d, to %q; want to its forms", a.status, a.to)
		}
	}
	ada := h.as(h.ada, h.acme)
	settings := ada.at("/forms/zz-f1/edit")
	h.suspends(h.acme)
	after := ada.lands(ada.deletesOne(settings, "zz-f1"))
	ada.isTheList("from the settings, since when it is suspended", after)
	if got := idsOf(formsOn(t, after)); notices(after) != formDeleted || !slices.Equal(got, []string{"zz-acme-f", "zz-f2", "zz-f3"}) {
		t.Errorf("LCH-R18 from the settings, the list says %q and has %q", notices(after), got)
	}
	h.restores(h.acme)
	done := ada.deletesOne(after, "zz-f2")
	page := ada.lands(done)
	if done.to != ada.root+"/admin/forms" || page.status != http.StatusOK || notices(page) != formDeleted {
		t.Errorf("LCH-R18 opened again, the button leads to %q (%d), which says %q; want to the forms, and %q", done.to, page.status, notices(page), formDeleted)
	}
	areNow(t, "LCH-R18 the forms", h.formsOf(h.acme), []string{"zz-acme-f", "zz-f3"})
	if places, _ := menu(page); len(places) == 0 {
		t.Error("LCH-R11 opened again, the forms have no menu")
	}
}

// TestAFormIsDeletedOnceWhoeverPresses: two at the same moment, and a second press. One is told that it is deleted, and the
// others that there is no such form.
func TestAFormIsDeletedOnceWhoeverPresses(t *testing.T) { // LCH-R18
	t.Parallel()
	h := theService(t, withContact)
	h.becomes(h.mia, h.acme, roles.Admin)
	h.addsForm(h.acme, store.Form{ID: "zz-twice", Name: "Twice"})
	h.suspends(h.acme)
	ada, mia := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	pages := map[*visitor]answer{ada: ada.listOfForms(), mia: mia.listOfForms()}
	got := make(chan answer, len(pages))
	for v, page := range pages {
		go func() { got <- v.post(v.root+"/admin/forms/zz-twice/delete", formsOn(t, page)[0].sends) }()
	}
	var is []int
	for range pages {
		is = append(is, support.Within(t, support.Hangs, got, "one of the two").status)
	}
	is = append(is, ada.deletesOne(pages[ada], "zz-twice").status)
	slices.Sort(is)
	if !slices.Equal(is, []int{http.StatusFound, http.StatusNotFound, http.StatusNotFound}) && !slices.Equal(is, []int{http.StatusSeeOther, http.StatusNotFound, http.StatusNotFound}) {
		t.Errorf("LCH-R18 pressed by two at once, and again, it is answered %v; want one done and the rest not found", is)
	}
	areNow(t, "LCH-R18 the forms", h.formsOf(h.acme), []string{"zz-acme-f"})
}

// TestAFormIsDeletedWhileOthersWrite: another program has the turn to write. The list is shown meanwhile, and the button is
// answered once the turn is free, with what then is.
func TestAFormIsDeletedWhileOthersWrite(t *testing.T) { // LCH-R18, ORG-AC30
	t.Parallel()
	h := theService(t, withContact)
	h.suspends(h.acme)
	ada, beside := h.as(h.ada, h.acme), h.as(h.ada, h.acme)
	page := ada.listOfForms()
	_ = beside.listOfForms()
	h.settled()
	h.sendsNoMore(h.acme)
	letGo := dbfail.HoldTurn(t, h.file(h.acme))
	got := make(chan answer, 1)
	go func() { got <- ada.post(ada.root+"/admin/forms/zz-acme-f/delete", formsOn(t, page)[0].sends) }()
	h.in(h.acme, func(s *store.Store) {
		if err := support.Until("the button to wait for the turn", func() (bool, string, error) {
			n := s.DB().Stats().InUse
			return n > 0, fmt.Sprint(n, " connections in use"), nil
		}); err != nil {
			t.Error(err)
		}
	})
	if a := soonAnswered(t, "the list, while the button waits", func() answer { return beside.get(beside.root + formsPage) }); a.status != http.StatusOK || len(formsOn(t, a)) != 1 {
		t.Errorf("ORG-AC30 while the button waits the list is answered %d with %d forms", a.status, len(formsOn(t, a)))
	}
	letGo()
	after := ada.lands(support.Within(t, support.Hangs, got, "the button, once the turn is free"))
	ada.isTheList("once the turn is free", after)
	if notices(after) != formDeleted || len(h.formsOf(h.acme)) != 0 {
		t.Errorf("LCH-R18 once the turn is free the list says %q, and there are %q", notices(after), h.formsOf(h.acme))
	}
}

// TestNoMessageIsLeftOfAFormThatWasWrittenTo as it was suspended and deleted: whoever wrote in that moment is in none of its
// rows, and what the other form has is whole.
func TestNoMessageIsLeftOfAFormThatWasWrittenTo(t *testing.T) { // LCH-R18, LCH-AC17
	t.Parallel()
	h := theService(t, withContact)
	h.addsForm(h.acme, store.Form{ID: "zz-busy", Name: "Busy"})
	const each = 8
	got := make(chan answer, 2*each)
	for n := range each {
		for i, form := range []string{"zz-busy", "zz-acme-f"} {
			go func() { got <- writes(t, h, 100*i+n, "/f/"+form, chrome, "message=zz-word-"+form+".") }()
		}
	}
	h.suspends(h.acme)
	ada := h.as(h.ada, h.acme)
	ada.isTheList("one deleted", ada.lands(ada.deletesOne(ada.listOfForms(), "zz-busy")))
	stored := 0
	for range 2 * each {
		if a := support.Within(t, support.Hangs, got, "somebody who wrote"); strings.Contains(a.path, "/zz-acme-f") && a.status == http.StatusFound {
			stored++
		}
	}
	h.settled()
	h.in(h.acme, func(s *store.Store) {
		if left := value(t, s.DB(), "SELECT count(*) FROM submissions WHERE form_id = 'zz-busy' OR instr(data, 'zz-word-zz-busy') > 0"); left != "0" {
			t.Errorf("LCH-AC17 of the deleted form %s messages are left", left)
		}
	})
	if n := h.has(h.acme, "submissions", "zz-word-zz-acme-f"); n != stored {
		t.Errorf("LCH-AC17 of the other form %d were thanked, and it has %d of them", stored, n)
	}
}

// ---- what was under way ----

// TestNothingGoesOutOfADeletedForm: a step of each of two forms failed and is due again, and they are suspended. One form is
// deleted. Restored, only the step of the other one is done, once.
func TestNothingGoesOutOfADeletedForm(t *testing.T) { // LCH-R18, design E7
	t.Parallel()
	f := newTellsAcme(t, nil)
	f.addsForm(f.acme, store.Form{ID: "f2", Name: "Careers", WebhookURL: "http://hook.example/zz-other", WebhookFormat: "slack"})
	away := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }
	f.answers("/zz-chat", away)
	f.answers("/zz-other", away)
	f.writes()
	thanked(t, "a message", writes(t, f.hosted, 2, "/f/f2", chrome, "message=Tea+boxes"))
	f.settled()
	if waits := f.ofAcme("SELECT count(*) FROM runs WHERE state = 'waits' AND tries = 1"); waits != "2" || f.times("/zz-chat") != 1 || f.times("/zz-other") != 1 {
		t.Fatalf("%s steps wait, tried %d and %d times, so this tests nothing", waits, f.times("/zz-chat"), f.times("/zz-other"))
	}
	f.suspends(f.acme)
	ada := f.as(f.ada, f.acme)
	ada.isTheList("one deleted", ada.lands(ada.deletesOne(ada.listOfForms(), "f1")))
	if left := f.ofAcme("SELECT count(*) || ' of ' || coalesce(min(submission_id IN (SELECT id FROM submissions WHERE form_id = 'f2')), 0) FROM runs"); left != "1 of 1" {
		t.Errorf("LCH-R18 with the form deleted these runs are left: %s, want the one of the other form", left)
	}
	f.restores(f.acme)
	thanks := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	f.answers("/zz-chat", thanks)
	f.answers("/zz-other", thanks)
	f.later(time.Hour)
	f.behind.SendMail(context.Background())
	f.settled()
	if f.times("/zz-chat") != 1 || f.times("/zz-other") != 2 {
		t.Errorf("design E7 restored, the chat of the deleted form was told %d times in all, and that of the other %d; want 1 and 2", f.times("/zz-chat"), f.times("/zz-other"))
	}
}

// TestAFormIsDeletedWithAStepUnderWay: its message is with a server outside, which takes its time. Nobody waits for that,
// and what it answers then brings nothing back.
func TestAFormIsDeletedWithAStepUnderWay(t *testing.T) { // LCH-R18, design E7
	t.Parallel()
	f := newTellsAcme(t, nil)
	at := newGate(t)
	f.answers("/zz-chat", func(w http.ResponseWriter, _ *http.Request) { at.wait(); w.WriteHeader(http.StatusServiceUnavailable) })
	thanked(t, "a message", writes(t, f.hosted, 1, "/f/f1", chrome, "message=Tea+boxes"))
	support.Comes(t, "the step to be with the server outside", func() (any, bool) { return at.came.Load(), at.came.Load() == 1 })
	f.suspends(f.acme)
	ada := f.as(f.ada, f.acme)
	page := ada.listOfForms()
	after := ada.lands(soonAnswered(t, "the button, while a step is under way", func() answer { return ada.deletesOne(page, "f1") }))
	ada.isTheList("one deleted", after)
	at.letGo()
	f.settled()
	f.restores(f.acme)
	f.later(24 * time.Hour)
	f.behind.SendMail(context.Background())
	f.settled()
	if left := f.ofAcme("SELECT (SELECT count(*) FROM runs) || ' ' || (SELECT count(*) FROM submissions WHERE form_id = 'f1') || ' ' || (SELECT count(*) FROM steps WHERE form_id = 'f1')"); left != "0 0 0" || f.times("/zz-chat") != 1 {
		t.Errorf("LCH-R18 of the deleted form there are so many runs, messages and steps: %s, and its chat was told %d times", left, f.times("/zz-chat"))
	}
}

// ---- when something fails ----

// TestAFormThatCanNotBeDeletedIsStillThere: its database refuses it, so nobody is told that it is deleted.
func TestAFormThatCanNotBeDeletedIsStillThere(t *testing.T) { // LCH-R18
	t.Parallel()
	h := theService(t, withContact)
	h.suspends(h.acme)
	ada := h.as(h.ada, h.acme)
	page := ada.listOfForms()
	changed := h.keeps(h.acme)
	h.in(h.acme, func(s *store.Store) {
		again := refuses(t, s.DB(), "DELETE ON forms")
		defer again()
		a := ada.deletesOne(page, "zz-acme-f")
		if a.status < 500 || a.to != "" || strings.Contains(a.words, formDeleted) || strings.Contains(a.body, "zz-refused") {
			t.Errorf("LCH-R18 a form that can't be deleted is answered %d, to %q: %.200q", a.status, a.to, a.words)
		}
		ada.hasNoMenu("the answer that it failed", a, acmeName)
	})
	if is := changed(); is != "" {
		t.Errorf("LCH-R18 it could not be deleted, and this changed:\n%s", is)
	}
	if after := ada.listOfForms(); notices(after) != "" || len(formsOn(t, after)) != 1 {
		t.Errorf("LCH-R18 the list says %q and has %d forms, want nothing said and the one", notices(after), len(formsOn(t, after)))
	}
}

// TestTheListMakesNothingUp when a database refuses what the page asks: it is not said that there are no forms, nor a number
// of messages that nobody counted, nor that a form is open. What is shown of a part says that something is missing.
func TestTheListMakesNothingUp(t *testing.T) { // LCH-R18, T15-AC2
	t.Parallel()
	h := theService(t, withContact)
	h.suspends(h.acme)
	h.waitsAt(h.acme, h.now(), "zz-later", "zz-acme-f", "", 1)
	ada := h.as(h.ada, h.acme)
	want := formsOn(t, ada.listOfForms())[0]
	h.settled()
	h.sendsNoMore(h.acme)
	aNumber := regexp.MustCompile(`(?i)\b(no|\d+) (messages?|submissions?|waiting|that waits?)\b`)
	const has, goes = " 6 messages, 1 waiting", "Its 6 submissions, and 1 that waits, go with it"
	if !strings.HasSuffix(want.says, has) || !strings.Contains(want.asks, goes) {
		t.Errorf("the list says %q and asks %q, so this tests little", want.says, want.asks)
	}
	unread := map[string]bool{} // which question was refused where the list was shown without a number
	h.in(h.acme, func(s *store.Store) {
		for of, q := range map[string]*dbfail.Queries{"its own": dbfail.Watch(t, s.DB()), "the main database": dbfail.Watch(t, h.main.DB())} {
			var a answer
			q.Each(t, func() { a = ada.get(ada.root + formsPage) }, func(refused string) {
				what := "LCH-R18 " + of + " " + refused
				if strings.Contains(a.body, dbfail.Word) || strings.Contains(a.reads(), noFormsLeft) {
					t.Errorf("%s the list says %.300q (%d)", what, a.words, a.status)
				}
				if a.status >= 500 || a.to != "" || isSuspendedPage(a, acmeName) {
					if strings.HasPrefix(a.to, ada.root) {
						t.Errorf("%s it leads to %s, as if it were not suspended", what, a.to)
					}
					return
				}
				all := formsOn(t, a)
				if a.status != http.StatusOK || len(all) != 1 {
					t.Errorf("%s the list is answered %d with %d forms", what, a.status, len(all))
					return
				}
				var n int
				if _, err := fmt.Sscanf(refused, "with query %d refused", &n); err != nil {
					t.Fatal(err)
				}
				who, counts := q.Who()[n-1], false
				for _, one := range bothCounts {
					if strings.Contains(who, one) {
						counts, unread[one] = true, true
					}
				}
				if !counts && all[0].says == want.says && all[0].asks == want.asks {
					return
				}
				if !strings.Contains(a.words, notAll) {
					t.Errorf("%s, %s, nothing says that something is missing: %.400q", what, who, a.words)
				}
				// A number that leaves out what can't be read is made up too.
				says, asks := aNumber.MatchString(all[0].says), aNumber.MatchString(all[0].asks)
				if counts && (says || asks) || says && !strings.HasSuffix(all[0].says, has) || asks && !strings.Contains(all[0].asks, goes) || strings.Contains(all[0].asks, "Quotes zz-acme? The address stops") {
					t.Errorf("%s, %s, the list makes up a number: it says %q, and asks %q", what, who, all[0].says, all[0].asks)
				}
			})
		}
	})
	if len(unread) != len(bothCounts) {
		t.Errorf("what was counted and what waits were each to be refused once, and were: %v", unread)
	}
}

// TestTheLogSaysWhichFormCouldNotBeCounted in its settings, by its id, and of the list in words of its own.
func TestTheLogSaysWhichFormCouldNotBeCounted(t *testing.T) { // LCH-R18
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	h := theService(t, withContact)
	ada := h.as(h.ada, h.acme)
	h.settled()
	h.sendsNoMore(h.acme)
	h.in(h.acme, func(s *store.Store) {
		q := dbfail.Watch(t, s.DB())
		// refuses is what the log says when either count that a page asks for is refused.
		refuses := func(path string) (lines map[string]string) {
			lines = map[string]string{}
			asks := func() { must(t, ada.get(path), http.StatusOK) }
			q.During(nil, asks)
			for _, who := range q.Who() {
				for _, one := range bothCounts {
					if strings.Contains(who, one) {
						said.Reset()
						q.Without(who, asks)
						lines[one] += said.String()
					}
				}
			}
			for _, one := range bothCounts {
				if !strings.Contains(lines[one], dbfail.Word) {
					t.Fatalf("%s: with %s refused the log says %q", path, one, lines[one])
				}
			}
			return lines
		}
		of := refuses(ada.root + "/admin/forms/zz-acme-f/edit")
		for one, want := range map[string]string{"(*Store).PerFormStats": "form settings: count zz-acme-f: ", "(*Store).Waiting": "form settings: waiting for zz-acme-f: "} {
			if !strings.Contains(of[one], want) {
				t.Errorf("LCH-R18 %s is refused in the settings of a form, and the log says %q; want %q", one, of[one], want)
			}
		}
		q.Unwatched(func() { h.suspends(h.acme) })
		for one, says := range refuses(ada.root + formsPage) {
			if strings.Contains(says, "form settings") {
				t.Errorf("LCH-R18 %s is refused in the list, and the log says %q, as of the settings of one form", one, says)
			}
		}
	})
}

// TestTheButtonSaysWhatIsSo with any query of it refused: it is answered that the form is deleted when it is, and only then.
func TestTheButtonSaysWhatIsSo(t *testing.T) { // LCH-R18
	t.Parallel()
	h := theService(t, withContact)
	h.suspends(h.acme)
	ada := h.as(h.ada, h.acme)
	sends := formsOn(t, ada.listOfForms())[0].sends
	h.settled()
	h.sendsNoMore(h.acme)
	h.in(h.acme, func(s *store.Store) {
		own, main := dbfail.Keep(t, s.DB()), dbfail.Keep(t, h.main.DB())
		there := func() bool { return value(t, s.DB(), "SELECT count(*) FROM forms WHERE id = 'zz-acme-f'") == "1" }
		for of, q := range map[string]*dbfail.Queries{"its own": dbfail.Watch(t, s.DB()), "the main database": dbfail.Watch(t, h.main.DB())} {
			var a answer
			q.Each(t, func() {
				q.Unwatched(func() { own.Back(); main.Back() })
				a = ada.post(ada.root+"/admin/forms/zz-acme-f/delete", sends)
			}, func(refused string) {
				h.settled()
				done := a.to == ada.root+formsPage
				if done == there() {
					t.Errorf("LCH-R18 %s %s, the button is answered %d, to %q, and the form is there: %v", of, refused, a.status, a.to, there())
				}
				if strings.Contains(a.body, dbfail.Word) || a.to != "" && a.to != ada.root+formsPage && strings.HasPrefix(a.to, ada.root) {
					t.Errorf("LCH-R18 %s %s, the button is answered %d, to %q: %.200q", of, refused, a.status, a.to, a.words)
				}
			})
			own.Back()
			main.Back()
		}
	})
}

// ---- without a script ----

// TestWithoutAScriptAFormIsAskedAboutFirst, as everything that only the service has and that can't be undone: on a page by
// itself, with the words of the question, and nothing is deleted before the yes.
func TestWithoutAScriptAFormIsAskedAboutFirst(t *testing.T) { // LCH-R18, ORG-AC33
	t.Parallel()
	h := theService(t, withContact)
	h.addsForm(h.acme, store.Form{ID: "zz-second", Name: "Second"})
	h.suspends(h.acme)
	ada := h.as(h.ada, h.acme)
	page := ada.listOfForms()
	i := slices.IndexFunc(formsOn(t, page), func(one formInList) bool { return one.id == "zz-acme-f" })
	asks := formsOn(t, page)[i].asks
	changed := h.keeps(h.acme)
	unasked := func() answer {
		return must(t, ada.post(ada.root+"/admin/forms/zz-acme-f/delete", first), http.StatusOK)
	}
	question := unasked()
	if said := strings.Join(strings.Fields(mainOf(question).reads()), " "); !strings.Contains(said, bare(asks)) {
		t.Errorf("ORG-AC33 the page that asks says %q, want what the box says: %q", said, asks)
	}
	ada.hasNoMenu("organization/forms, the page that asks", question, acmeName)
	if to := question.link(t, "Cancel"); to != ada.root+formsPage {
		t.Errorf("ORG-AC33 \"Cancel\" leads to %q, want back to the list", to)
	}
	if is := changed(); is != "" {
		t.Fatalf("ORG-AC33 before the yes this changed:\n%s", is)
	}
	yes := question.formTo("/admin/forms/zz-acme-f/delete")
	if yes == nil || strings.Contains(question.body, `name="ask"`) {
		t.Fatalf("ORG-AC33 the page that asks sends its yes nowhere, or asks again: %.300q", question.words)
	}
	after := ada.lands(ada.post(targetOf(question.path, *yes), nil))
	ada.isTheList("after the yes", after)
	if got := idsOf(formsOn(t, after)); notices(after) != formDeleted || !slices.Equal(got, []string{"zz-second"}) {
		t.Errorf("ORG-AC33 after the yes the list says %q and has %q", notices(after), got)
	}
}

// ---- an install ----

// TestAnInstallHasNoListToDeleteFormsFrom: nobody suspends one, and its forms are deleted from their settings.
func TestAnInstallHasNoListToDeleteFormsFrom(t *testing.T) { // LCH-R18, ORG-AC29
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	never := v.get("/admin/organization/zz-never")
	if a := v.get(formsPage); a.status != http.StatusNotFound || sameAnswer(asIfAt(a, "forms"), asIfAt(never, "zz-never")) != "" {
		t.Errorf("ORG-AC29 on an install %s is answered %d, to %q; want as what never was", formsPage, a.status, a.to)
	}
	if a := v.post("/admin/forms/f1/delete", nil); a.to != "/admin/forms" || notices(v.lands(a)) != formDeleted {
		t.Errorf("LCH-R18 on an install the button leads to %q (%d), want to the forms", a.to, a.status)
	}
}
