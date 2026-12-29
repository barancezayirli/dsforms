package main

import (
	"context"
	"encoding/json"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The fields that a form accepts (T38 of phase 4) where the messages of a month are counted.

// TestOnlyAnAcceptedMessageTakesAPlaceOfTheMonth: one that is refused for a field takes none, and
// one that waits for room is answered as one that is let in. What waits goes out later as it came,
// whatever was chosen in between.
func TestOnlyAnAcceptedMessageTakesAPlaceOfTheMonth(t *testing.T) { // ACT-AC25, ACT-R12, ORG-AC19
	t.Parallel()
	h, box, said := goesOut(t, 1)
	h.in(h.acme, func(s *store.Store) {
		choose(t, s, "f1", "website", needed("topic", fields.Text), aField("size", fields.Number))
	})
	n := 0
	posts := func(accept, typed string) answer {
		n++
		return writes(t, h, n, "/f/f1", accept, typed)
	}
	refused := func(when string) {
		t.Helper()
		for _, accept := range []string{chrome, asJSON} {
			for _, trap := range []string{"", "&website=x"} {
				saysTheFields(t, "ACT-AC25 "+when+trap, accept, posts(accept, "size=zz-large"+trap),
					aWrong{"topic", "Topic", isMissing}, aWrong{"size", "Size", isNoNumber})
			}
		}
		if at := h.fate(h.acme, "large"); at != (fate{}) {
			t.Errorf("ACT-AC25 %s, refused ones are kept: %+v", when, at)
		}
	}
	refused("with a place left")
	h.counts("after the refused ones", h.acme, service.Tally{})
	first := posts(chrome, "topic=first.&more=zz-dropped")
	thanked(t, "the one that has the place", first)
	refused("with the month full")
	second := posts(chrome, "topic=second.&size=400&more=zz-dropped")
	if differs := sameAnswer(second, first); differs != "" {
		t.Errorf("ACT-AC25 one that waits is answered in another way than one that is let in: %s", differs)
	}
	if in, wait := h.fate(h.acme, "first."), h.fate(h.acme, "second."); in != (fate{In: 1}) || wait != (fate{Wait: 1}) {
		t.Errorf("ACT-AC25 the first is %+v and the second %+v, want one in the inbox and one that waits", in, wait)
	}
	h.counts("after both", h.acme, service.Tally{Accepted: 1})

	// What it waits as is not judged again: nothing of it is chosen now, and a field is needed that it lacks.
	h.in(h.acme, func(s *store.Store) { choose(t, s, "f1", "zz-trap", needed("other", fields.Email)) })
	h.allows(plan.Change{Messages: number(100)})
	h.behind.Round(context.Background())
	sentOf(t, h, func(word string) int { return emailed(box, word) }, said, []string{"first", "second"})
	h.in(h.acme, func(s *store.Store) {
		if got, all := lastOf(t, s, "/f/f1"); all != 2 || !maps.Equal(got.fields, map[string]string{"topic": "second.", "size": "400"}) {
			t.Errorf("ACT-R12 of %d messages the one that waited is %q, want it as it came", all, got.fields)
		}
	})
	if all := said(); strings.Contains(all, "zz-") || emailed(box, "zz-dropped") > 0 {
		t.Errorf("ACT-AC24 what is not chosen went out: %q", all)
	}
}

// TestWhatCameBeforeTheFieldsWereChosenStaysAsItCame: a message in the inbox, one that waits for room and
// one that is held lack a field that is needed now, have one of another kind and one that is not chosen.
// So they stay, also where they are let in later.
func TestWhatCameBeforeTheFieldsWereChosenStaysAsItCame(t *testing.T) { // ACT-R12, E47
	t.Parallel()
	h, _, _ := goesOut(t, 1)
	came := func(topic string) map[string]string {
		return map[string]string{"topic": topic, "size": "zz-large", "more": "blue"}
	}
	for n, topic := range []string{"first.", "second."} {
		thanked(t, topic, writes(t, h, n, "/f/f1", chrome, url.Values{"topic": {topic}, "size": {"zz-large"}, "more": {"blue"}}.Encode()))
	}
	h.in(h.acme, func(s *store.Store) { held(t, s, "f1", "third", time.Minute, came("third.")) })
	stands := func(when, want string) {
		t.Helper()
		h.in(h.acme, func(s *store.Store) {
			for topic := range strings.SplitSeq("first. second. third.", " ") {
				var is map[string]string
				of := value(t, s.DB(), "SELECT data FROM submissions WHERE data LIKE '%'||?||'%'", topic)
				if err := json.Unmarshal([]byte(of), &is); err != nil || !maps.Equal(is, came(topic)) {
					t.Errorf("E47 %s %s is %s, want it as it came", when, topic, of)
				}
			}
			if is := value(t, s.DB(), "SELECT group_concat(is_held, ' ') FROM (SELECT is_held FROM submissions WHERE data LIKE '%zz-large%' ORDER BY json_extract(data, '$.topic'))"); is != want {
				t.Fatalf("%s they stand as %q, want %q", when, is, want)
			}
		})
	}
	stands("as it came,", "0 2 1")
	h.in(h.acme, func(s *store.Store) {
		choose(t, s, "f1", usualTrap, needed("other", fields.Email), aField("size", fields.Number), aField("topic", fields.Text))
	})
	stands("once the fields are chosen,", "0 2 1")
	h.allows(plan.Change{Messages: number(100)})
	h.behind.LookAtChanges(context.Background())
	ada := h.as(h.ada, h.acme)
	ada.lands(ada.post(ada.root+"/admin/quarantine/third/restore", nil))
	h.settled()
	stands("let in later,", "0 0 0")
	for topic := range strings.SplitSeq("first. second. third.", " ") {
		id := ""
		h.in(h.acme, func(s *store.Store) {
			id = value(t, s.DB(), "SELECT id FROM submissions WHERE data LIKE '%'||?||'%'", topic)
		})
		must(t, ada.get(ada.root+"/admin/forms/f1/submissions/"+id), http.StatusOK).saysAll(t, "E47 the page of "+topic, topic, "zz-large", "blue")
	}
}

// TestTheFieldsOfAnotherOrganizationStayAsTheyAre: each of the new addresses with the form of
// another, asked by an owner, and with the own form, asked by whoever may only read.
func TestTheFieldsOfAnotherOrganizationStayAsTheyAre(t *testing.T) { // ACT-AC23, ACT-AC52, ORG-AC12
	t.Parallel()
	h := withForms(t)
	h.addsForm(h.box, store.Form{ID: "theirs", Name: "Theirs"})
	h.addsForm(h.acme, store.Form{ID: "ours", Name: "Ours"})
	h.settled()
	before := h.holds(h.box) + h.holds(h.acme)
	owner, member := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	for _, one := range theSections {
		if a := owner.get(owner.root + "/admin/forms/theirs" + one.path); a.status != 404 || strings.Contains(a.body, "Theirs") {
			t.Errorf("ACT-AC52 %s of another organization's form: %d, want 404", one.path, a.status)
		}
		if is := isRefusal(member, "GET", member.get(member.root+"/admin/forms/ours"+one.path)); is != "" {
			t.Errorf("ACT-AC52 %s, asked by a member, is no refusal: %s", one.path, is)
		}
		if one.saves == nil {
			continue
		}
		for what, sent := range map[string]url.Values{"what can be saved": one.saves, "nothing": {}} {
			if a := owner.post(owner.root+"/admin/forms/theirs"+one.path, sent); a.status != 404 {
				t.Errorf("ACT-AC52 %s of another organization's form is sent %s: %d, want 404", one.path, what, a.status)
			}
			if is := isRefusal(member, "POST", member.post(member.root+"/admin/forms/ours"+one.path, sent)); is != "" {
				t.Errorf("ACT-AC52 %s is sent %s by a member, and is no refusal: %s", one.path, what, is)
			}
		}
	}
	h.settled()
	if after := h.holds(h.box) + h.holds(h.acme); after != before {
		t.Errorf("ACT-AC52 what was refused changed something:\n%s\nbefore:\n%s", after, before)
	}
}

// TestWhoMayDoWhatInEachSection: everybody there is, at each of the addresses, by each of the two
// ways to a form: under its own organization, and under another one.
func TestWhoMayDoWhatInEachSection(t *testing.T) { // ACT-AC23, ACT-AC52, ORG-AC12, ORG-R7
	t.Parallel()
	h := withForms(t)
	h.joinsAs(h.jon, h.acme, h.ada, service.Admin)
	h.addsForm(h.acme, store.Form{ID: "ours", Name: "zz-ours"})
	h.addsForm(h.box, store.Form{ID: "theirs", Name: "zz-theirs"})
	h.settled()
	signedOut := newVisitor(t, h)
	at := func(who access.User, org string) *visitor { return h.as(who, org) }
	const opens, refused, none, away = "opens", "refused", "not there", "to the sign-in page"
	for name, tc := range map[string]struct {
		v          *visitor
		root, form string
		is         string
	}{
		"an owner, ours":                          {at(h.ada, h.acme), rootOf(h.acme), "ours", opens},
		"an admin, ours":                          {at(h.jon, h.acme), rootOf(h.acme), "ours", opens},
		"a member, ours":                          {at(h.mia, h.acme), rootOf(h.acme), "ours", refused},
		"an owner, theirs as ours":                {at(h.ada, h.acme), rootOf(h.acme), "theirs", none},
		"an admin, theirs as ours":                {at(h.jon, h.acme), rootOf(h.acme), "theirs", none},
		"a member, theirs as ours":                {at(h.mia, h.acme), rootOf(h.acme), "theirs", refused},
		"an owner, theirs at theirs":              {at(h.ada, h.acme), rootOf(h.box), "theirs", none},
		"an admin, theirs at theirs":              {at(h.jon, h.acme), rootOf(h.box), "theirs", none},
		"their owner, ours at ours":               {at(h.ben, h.box), rootOf(h.acme), "ours", none},
		"whoever is not signed in, ours":          {signedOut, rootOf(h.acme), "ours", away},
		"whoever is not signed in, no such":       {signedOut, rootOf("zz-gone"), "ours", away},
		"an owner, ours at one that is not there": {at(h.ada, h.acme), rootOf("zz-gone"), "ours", none},
	} {
		before := h.holds(h.acme) + h.holds(h.box)
		for _, one := range theSections {
			path := tc.root + "/admin/forms/" + tc.form + one.path
			answers := map[string]answer{"GET": tc.v.get(path)}
			if one.saves != nil && tc.is != opens {
				answers["POST"] = tc.v.post(path, one.saves)
			}
			for method, a := range answers {
				where := "ACT-AC52 " + method + " " + one.path + ", " + name
				wrong := ""
				switch tc.is {
				case opens:
					if a.status != http.StatusOK || !strings.Contains(a.words, "zz-ours") {
						wrong = "it does not open"
					}
				case refused:
					wrong = isRefusal(tc.v, method, a)
				case none:
					if a.status != http.StatusNotFound {
						wrong = "it is no page that is not there"
					}
				case away:
					if a.status != http.StatusFound && a.status != http.StatusSeeOther || !strings.Contains(a.to, "/login") {
						wrong = "it does not lead to the sign-in page"
					}
				}
				if tc.is != opens && (strings.Contains(a.body, "zz-ours") || strings.Contains(a.body, "zz-theirs")) {
					wrong += ", and it names the form"
				}
				if wrong != "" {
					t.Errorf("%s: %d to %q: %s", where, a.status, a.to, wrong)
				}
			}
		}
		h.settled()
		if after := h.holds(h.acme) + h.holds(h.box); after != before {
			t.Errorf("ACT-AC52 %s: looking, and what was refused, changed something:\n%s\nbefore:\n%s", name, after, before)
		}
	}
	// And each of the two who may save does.
	for who, v := range map[string]*visitor{"an owner": at(h.ada, h.acme), "an admin": at(h.jon, h.acme)} {
		for _, one := range theSections {
			if one.saves == nil {
				continue
			}
			path := v.root + "/admin/forms/ours" + one.path
			if a := v.post(path, one.saves); a.status != http.StatusFound || a.to != path {
				t.Errorf("ACT-AC52 %s saves %s: %d to %q, want it saved", who, one.path, a.status, a.to)
			}
		}
	}
}

// TestAnOrganizationPutBackHasTheFieldsOfItsCopy: as the copy has them, and from one of before
// there was a choice any field with the usual trap.
func TestAnOrganizationPutBackHasTheFieldsOfItsCopy(t *testing.T) { // ACT-R12, ORG-AC31, design §2, E54
	t.Parallel()
	h, _, _ := goesOut(t, 100)
	list := []fields.Field{needed("topic", fields.Text), aField("size", fields.Number)}
	h.in(h.acme, func(s *store.Store) { choose(t, s, "f1", "website", list...) })
	h.settled()
	p, backups := h.beside()
	given := h.copies(p, backups)
	n := 0
	for _, tc := range []struct {
		what  string
		older bool
		want  fields.Rules
		trap  string
		kept  map[string]string
	}{
		{"a copy with a list", false, fields.Rules{List: list}, "website", map[string]string{"topic": "zz-now."}},
		{"a copy of before", true, fields.Rules{Any: true}, usualTrap, map[string]string{"topic": "zz-now.", "more": "x"}},
	} {
		if tc.older {
			db, err := support.Open(theCopyOf(t, given, h.acme))
			if err != nil {
				t.Fatal(err)
			}
			for _, back := range []string{"DROP TABLE form_fields", "ALTER TABLE forms DROP COLUMN chosen_fields", "ALTER TABLE forms DROP COLUMN trap",
				"ALTER TABLE forms DROP COLUMN ready_title", "ALTER TABLE forms DROP COLUMN ready_button", "ALTER TABLE forms DROP COLUMN ready_thanks", "ALTER TABLE forms DROP COLUMN ready_colours"} {
				if _, err := db.Exec(back); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
		}
		h.in(h.acme, func(s *store.Store) { choose(t, s, "f1", "since", aField("other", fields.Email)) })
		h.settled()
		p.command(t, "org", "restore", h.acme, given)
		h.in(h.acme, func(s *store.Store) {
			got, trap, err := s.Accepting("f1")
			if err != nil || got.Any != tc.want.Any || !slices.Equal(got.List, tc.want.List) || trap != tc.trap {
				t.Errorf("ACT-R12 from %s the form accepts %+v with the trap %q (%v), want %+v with %q", tc.what, got, trap, err, tc.want, tc.trap)
			}
		})
		readyForm(t, newVisitor(t, h), "f1") // which an older version had none of
		n++
		thanked(t, "ACT-R12 after "+tc.what, writes(t, h, n, "/f/f1", chrome, "topic=zz-now.&more=x"))
		h.in(h.acme, func(s *store.Store) {
			if got, _ := lastOf(t, s, "/f/f1"); !maps.Equal(got.fields, tc.kept) {
				t.Errorf("ACT-R12 after %s a message is kept as %q, want %q", tc.what, got.fields, tc.kept)
			}
		})
	}
}

// theCopyOf is the file of one organization in a copy of the service.
func theCopyOf(t *testing.T, given, organization string) string {
	t.Helper()
	found := ""
	if err := filepath.WalkDir(given, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(d.Name(), organization) {
			found = path
		}
		return err
	}); err != nil || found == "" {
		t.Fatalf("the copy %s has no file of %s: %v", given, organization, err)
	}
	return found
}

// TestTheLogOfARefusedFieldHasNoAddress: an owner may name a field as they like, also by an
// address, and each message that lacks it writes a line. That one says which form it was, and how many fields were wrong.
func TestTheLogOfARefusedFieldHasNoAddress(t *testing.T) { // ACT-AC25, ORG-AC34, decided for T13
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	h := withForms(t)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.in(h.acme, func(s *store.Store) {
		choose(t, s, "f1", "website", needed("sales@lind.example", fields.Text), needed("For <Desk+Leads@people.example>", fields.Text), needed("size", fields.Number))
	})
	said.Reset()
	a := writes(t, h, 1, "/f/f1", asJSON, url.Values{"email": {vi}, "size": {vi}}.Encode())
	saysTheFields(t, "ACT-AC25 a visitor is told", asJSON, a, aWrong{"sales@lind.example", "", isMissing}, aWrong{"For <Desk+Leads@people.example>", "", isMissing}, aWrong{"size", "", isNoNumber})
	log := said.String()
	if got := refusedOf(t, log, "sales", "desk", "size"); !maps.Equal(got, map[string]int{"f1: 3": 1}) {
		t.Errorf("ACT-AC25 by form and wrong fields the log has these refused messages: %v, want one of f1 for 3: %q", got, log)
	}
	for _, one := range []string{"sales@lind.example", desk, vi} {
		if strings.Contains(strings.ToLower(log), one) {
			t.Errorf("ORG-AC34 the log has the address %s: %q", one, log)
		}
	}
}

// TestTheSpamSectionSaysTheDaysOfThePlan, as the quarantine does.
func TestTheSpamSectionSaysTheDaysOfThePlan(t *testing.T) { // ACT-R12, ORG-AC23
	t.Parallel()
	h := withForms(t)
	h.addsForm(h.acme, store.Form{ID: "ours", Name: "Contact"})
	ada := h.as(h.ada, h.acme)
	for n, days := range map[int]string{7: "7 days", 1: "1 day", 60: "60 days"} {
		h.allows(plan.Change{HeldDays: number(n)})
		a := must(t, ada.get(ada.root+"/admin/forms/ours/spam"), http.StatusOK)
		if want := "Messages at or over this score wait in quarantine for " + days + "."; !strings.Contains(a.words, want) {
			t.Errorf("ACT-R12 the plan keeps them for %s, and the section says %.300q", days, mainOf(a).words)
		}
	}
}

// TestATrapThatWouldCatchAMessageThatWaitsIsRefused: whoever sent it was thanked, and it comes in
// with the next month.
func TestATrapThatWouldCatchAMessageThatWaitsIsRefused(t *testing.T) { // ACT-R13, ACT-AC23, ORG-AC19
	t.Parallel()
	h, _, _ := goesOut(t, 0)
	thanked(t, "a message over the limit", writes(t, h, 1, "/f/f1", chrome, "name=Ada&company=Boxworks&plan=+&fax="))
	if got := h.fate(h.acme, "Boxworks"); got != (fate{Wait: 1}) {
		t.Fatalf("the message is %+v, want that it waits", got)
	}
	ada := h.as(h.ada, h.acme)
	at := ada.root + theFields
	for _, trap := range []string{"company", "plan"} {
		saysWhy(t, "ACT-R13 the trap "+trap, ada.post(at, typedFields(acceptsAny, trap)), map[string]string{"trap": whyRealName})
	}
	if a := ada.post(at, typedFields(acceptsAny, "fax")); a.status != http.StatusFound {
		t.Errorf("ACT-R13 a trap that the message has empty: %d, want it saved", a.status)
	}
}
