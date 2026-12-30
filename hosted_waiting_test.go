package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// What the pages and the agents of an organization show of what waits and of what is held and
// can't be read (T10 of phase 2, E7 and E8): that it waits, or why it was held, and nothing
// that anybody wrote.

// keptBack is in everything that is written in what puts and hides make, and in no address
// that a page may have.
var keptBack = regexp.MustCompile(`(?i)qq-|2001:db8:99:`)

// waiting are the messages of Acme's form that wait, and the sign-up of its waitlist.
var waiting = []string{"qq-wait-1", "qq-wait-2", "qq-wait-w"}

// stores does something with Acme's data and an Allowance without room.
func (h *hosted) stores(do func(s *store.Store, a store.Allowance) error) {
	h.t.Helper()
	h.in(h.acme, func(s *store.Store) {
		if err := do(s, store.Allow(time.Now(), 0, 0, 14)); err != nil {
			h.t.Fatal(err)
		}
	})
}

// puts has two messages and a sign-up wait, one of them between two that were let in.
func (h *hosted) puts() {
	h.t.Helper()
	h.stores(func(s *store.Store, a store.Allowance) error {
		for i, ago := range []time.Duration{time.Minute, time.Hour} {
			out, err := s.TakeSubmission(store.Submission{ID: waiting[i], FormID: "zz-acme-f", IP: "2001:db8:99::1", CreatedAt: time.Now().Add(-ago),
				RawData: `{"name":"qq-wanda","email":"qq-wanda@waits.example","message":"qq-waits for you","qq-field":"x"}`}, a)
			if err != nil || out != store.Waits {
				return fmt.Errorf("%s is %q: %v", waiting[i], out, err)
			}
		}
		j, err := s.TakeEntry(store.WaitlistEntry{ID: waiting[2], WaitlistID: "zz-acme-w", Email: "qq-willy@waits.example", RawData: `{"name":"qq-willy"}`, IP: "2001:db8:99::2"}, a)
		if err != nil || !j.Waits {
			return fmt.Errorf("the sign-up is %+v: %v", j, err)
		}
		return nil
	})
}

// hides has two messages held that came over the allowance.
func (h *hosted) hides() {
	h.t.Helper()
	h.stores(func(s *store.Store, a store.Allowance) error {
		for i, id := range []string{"dim-1", "dim-2"} {
			out, err := s.TakeHeldSubmission(store.Submission{ID: id, FormID: "zz-acme-f", IP: "2001:db8:99::3", CreatedAt: time.Now().Add(-time.Duration(i+1) * time.Minute),
				Data: map[string]string{"name": "qq-dimitri", "email": "qq-dimitri@hides.example", "message": "qq-hidden", "qq-field": "x"}},
				9, 5, []store.SpamSignal{{Check: screen.CheckExtraLinks, Field: "qq-field", Match: "http://qq-link.example", Weight: 4}, {Check: screen.CheckBlocked, Match: "qq-rule", Weight: 5}}, a)
			if err != nil || out != store.HeldHidden {
				return fmt.Errorf("%s is %q: %v", id, out, err)
			}
		}
		return nil
	})
}

// shows is what stands on the pages of Acme and what its agents are told, by where: each
// list, number and file that something that waits could be in.
func (h *hosted) shows(v *visitor, token string, tools []tool) map[string]string {
	h.t.Helper()
	all := map[string]string{}
	for _, path := range []string{"/admin/forms", "/admin/forms/zz-acme-f/submissions/zz-acme-1", "/admin/forms/zz-acme-f/submissions/zz-acme-2",
		"/admin/forms/zz-acme-f/submissions/zz-acme-3", "/admin/search?q=zz-acme", "/admin/search?q=waits.example", "/admin/search?q=you", "/admin/quarantine", "/admin/waitlists"} {
		a := must(h.t, v.get(v.root+path), http.StatusOK)
		_, badges := menu(a)
		all[path] = withoutWaiting(a) + fmt.Sprint(badges)
	}
	all["the numbers of Home"] = numbersOf(h.t, must(h.t, v.get(v.root+"/admin"), http.StatusOK))
	for _, path := range []string{"/admin/forms/zz-acme-f/export", "/admin/waitlists/zz-acme-w/export"} {
		all[path] = must(h.t, v.get(v.root+path), http.StatusOK).body
	}
	for _, one := range tools {
		if action, _ := mcpserver.ActionOf(one.Name); action == roles.Read {
			all["the tool "+one.Name] = h.asks(token, one.Name, one.args())
		}
	}
	return all
}

// withoutWaiting is what stands on a page but for how many wait: the box, and the number in
// the row of a form.
func withoutWaiting(a answer) string {
	words := mainOf(a).words
	for _, one := range strings.Split(notices(a), " | ") {
		if strings.Contains(one, "wait") {
			words = strings.Replace(words, one, "", 1)
		}
	}
	return strings.Join(strings.Fields(rowWaiting.ReplaceAllString(words, " ")), " ")
}

// rowWaiting is how the row of a form says that some wait for it.
var rowWaiting = regexp.MustCompile(`\bwaiting (\d[\d,]*)\b`)

// numbersOf are the numbers at the top of a page.
func numbersOf(t *testing.T, a answer) string {
	t.Helper()
	strip, ok := block(a, "the numbers", regexp.MustCompile(`<div class="number-strip\b`))
	if !ok {
		t.Fatalf("%s has no numbers", a.path)
	}
	return strip.words
}

// TestNothingShowsWhatWaits: each page, file and tool says what it said before anything
// waited, and nowhere in the app is there a word of it, for whoever is asked.
func TestNothingShowsWhatWaits(t *testing.T) { // ORG-AC19, ORG-D3, E7
	t.Parallel()
	h := theService(t, withAgents)
	ada, token := h.as(h.ada, h.acme), h.token(h.ada, h.acme)
	tools := toolsOf(t, h, token)
	h.letterIsOver()
	h.shows(ada, token, tools) // each message is read now
	before := h.shows(ada, token, tools)
	if len(before) < 18 || !strings.Contains(fmt.Sprint(before), "zz-acme-2") {
		t.Fatalf("this looks at %d places alone: %q", len(before), slices.Sorted(maps.Keys(before)))
	}
	h.puts()
	for where, now := range h.shows(ada, token, tools) {
		if now != before[where] {
			t.Errorf("ORG-AC19 %s says of what waits:\n%.600q\nand said before\n%.600q", where, now, before[where])
		}
	}
	list := must(t, ada.get(ada.root+"/admin/waitlists/zz-acme-w"), http.StatusOK)
	if n := strings.Count(list.body, "/entries/"); n != 2 {
		t.Errorf("ORG-D3 the waitlist shows %d people, want the two who are on it", n)
	}
}

// TestNoPageHasAnythingOfWhatIsKeptBack opens every page there is as each role, with every
// panel and file, while some wait and some that are held can't be read.
func TestNoPageHasAnythingOfWhatIsKeptBack(t *testing.T) { // ORG-AC19, ORG-AC21, ORG-D3, E7, E8
	t.Parallel()
	// The pages that each opens, as many as there were in phase 6.
	for role, fewest := range map[roles.Role]int{roles.Owner: 100, roles.Admin: 98, roles.Member: 65} {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			h := theService(t, nil)
			h.becomes(h.mia, h.acme, role)
			h.puts()
			h.hides()
			mia, hidden := h.as(h.mia, h.acme), false
			ofAccounts := map[string]bool{mia.root + "/admin/account": false, "/signup": false, "/forgot": false}
			look := func(path string, a answer) {
				if _, one := ofAccounts[path]; one {
					ofAccounts[path] = true
				}
				hidden = hidden || strings.Contains(path, "sel=dim-1")
				if found := keptBack.FindString(a.body + fmt.Sprint(a.header)); found != "" {
					t.Errorf("ORG-AC19 %s shows %s %q", path, role, found)
				}
			}
			pages, _ := eachPageOf(t, mia, func(string) bool { return true }, func(path, _ string, a answer) {
				look(path, a)
				if strings.Contains(path, "/submissions/") || strings.Contains(path, "sel=") {
					look(path+" (the panel)", opened(mia, path))
				}
			})
			if pages < fewest || !hidden {
				t.Errorf("%d pages were opened, a hidden one among them: %v; so this looks at little", pages, hidden)
			}
			for path, seen := range ofAccounts {
				if !seen {
					t.Errorf("%s was not opened", path)
				}
			}
		})
	}
}

// TestAnIDOfWhatWaitsIsNone: whoever knows it, from the page of their website or an old
// backup, is answered as with one that never was, wherever an id can be given; and it goes on
// waiting.
func TestAnIDOfWhatWaitsIsNone(t *testing.T) { // ORG-AC19, E7
	t.Parallel()
	h := theService(t, withAgents)
	h.puts()
	ada, token := h.as(h.ada, h.acme), h.token(h.ada, h.acme)
	h.letterIsOver()
	h.settled()
	kept := h.acmeKept()
	compare := func(where string, ask func(id string) string) {
		t.Helper()
		never := ask("qq-none-1")
		for _, id := range waiting {
			if is := ask(id); is != never {
				t.Errorf("ORG-AC19 %s of one that waits (%s) answers\n%.500q\nand of one that never was\n%.500q", where, id, is, never)
			}
			if changed := kept.Changed(); changed != "" {
				t.Errorf("ORG-AC19 %s of one that waits (%s) changed\n%s", where, id, changed)
				kept.Back()
			}
		}
	}
	// What a browser is told, and shown in the end.
	says := func(method, path string, fields url.Values) func(id string) string {
		return func(id string) string {
			at := func(text string) string { return strings.ReplaceAll(text, "{ID}", id) }
			sent := url.Values{}
			for name, values := range fields {
				sent.Set(name, at(values[0]))
			}
			ask := func() answer {
				if method == "POST" {
					return asIfAt(ada.post(ada.root+at(path), sent), id)
				}
				return asIfAt(ada.send(httptest.NewRequest(method, site+ada.root+at(path), nil)), id)
			}
			a := ask()
			// Where it leads has the id in it as ID.
			end := asIfAt(ada.lands(answer{to: at(strings.ReplaceAll(a.to, "ID", id)), status: a.status, body: a.body, words: a.words}), id)
			return fmt.Sprint(method, " ", a.status, " to ", a.to, "; ", end.status, " ", end.words)
		}
	}
	routes := 0
	for _, name := range slices.Sorted(maps.Keys(asksOf(t, h.table(h.acme), rootOf(h.acme)))) {
		method, route, _ := strings.Cut(name, " ")
		path := strings.NewReplacer("{formID}", "zz-acme-f", "{entryID}", "{ID}", "{subID}", "{ID}", "{runID}", "qq-none-run").Replace(route)
		switch {
		case strings.HasPrefix(path, "/admin/waitlists/"):
			path = strings.Replace(path, "{id}", "zz-acme-w", 1)
		case strings.HasPrefix(path, "/admin/submissions/"), strings.HasPrefix(path, "/admin/quarantine/"):
			path = strings.Replace(path, "{id}", "{ID}", 1)
		}
		if !strings.Contains(path, "{ID}") {
			continue
		}
		routes++
		var sent url.Values
		if strings.HasSuffix(route, "/tag") {
			sent = url.Values{"add": {"sales lead"}} // or it is refused for that
		}
		compare(name, says(method, path, sent))
	}
	if routes != 7 {
		t.Errorf("%d routes take the id of a message or a person, want 7: a new one needs its place in this test", routes)
	}
	ticked := url.Values{"ids": {"{ID}"}}
	for name, ask := range map[string]func(id string) string{
		"the panel of the inbox": func(id string) string {
			a := asIfAt(opened(ada, ada.root+"/admin/forms/zz-acme-f/submissions/"+id), id)
			return fmt.Sprint(a.status, a.body)
		},
		"the quarantine, opened at it":       says("GET", "/admin/quarantine?sel={ID}", nil),
		"the quarantine, with it in focus":   says("GET", "/admin/quarantine?focus={ID}", nil),
		"a search for it":                    says("GET", "/admin/search?q={ID}", nil),
		"deleting it from the inbox, ticked": says("POST", "/admin/forms/zz-acme-f/submissions/bulk-delete", ticked),
		"deleting it from the quarantine":    says("POST", "/admin/quarantine/delete", ticked),
		"giving it back, ticked":             says("POST", "/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {"{ID}"}}),
		"deleting it, ticked":                says("POST", "/admin/quarantine/picked", url.Values{"do": {"delete"}, "ids": {"{ID}"}}),
	} {
		compare(name, ask)
	}
	tools := 0
	for _, one := range toolsOf(t, h, token) {
		for name := range one.Input.Properties {
			if name != "submission_id" && name != "submission_ids" && name != "query" {
				continue
			}
			tools++
			compare("the tool "+one.Name, func(id string) string {
				args := one.args()
				if args[name] = any(id); name == "submission_ids" {
					args[name] = []string{id}
				}
				if one.Input.Properties["expected_count"] != nil {
					args["expected_count"] = 1
				}
				return strings.ReplaceAll(h.asks(token, one.Name, args), id, "ID")
			})
		}
	}
	if tools < 6 {
		t.Errorf("%d tools take the id of a message, so this asks few", tools)
	}
}

// TestTheFormSaysHowManyWait, and nothing else of them; a form for which none do says nothing.
func TestTheFormSaysHowManyWait(t *testing.T) { // ORG-AC19, ORG-R13, E7
	t.Parallel()
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "zz-other", Name: "Another"})
	h.addsForm(h.acme, store.Form{ID: "zz-fresh", Name: "A fresh one"})
	mia := h.as(h.mia, h.acme)
	page := func(form string) string {
		t.Helper()
		return withoutUnread(must(t, mia.get(mia.root+"/admin/forms/"+form), http.StatusOK))
	}
	for _, form := range []string{"zz-acme-f", "zz-other"} {
		if words := page(form); aboutLimits.MatchString(words) {
			t.Errorf("ORG-AC19 none wait for %s, and its page speaks of %q", form, aboutLimits.FindString(words))
		}
	}
	h.puts()
	h.stores(func(s *store.Store, a store.Allowance) error { // a form in which nothing else is
		_, err := s.TakeSubmission(store.Submission{ID: "qq-wait-9", FormID: "zz-fresh", RawData: `{"message":"qq-waits"}`}, a)
		return err
	})
	for _, role := range []roles.Role{roles.Owner, roles.Admin, roles.Member} {
		h.becomes(h.mia, h.acme, role)
		for form, n := range map[string]int{"zz-acme-f": 2, "zz-fresh": 1} {
			if words := page(form); !strings.Contains(words, waitFor(n, "message")) || keptBack.MatchString(words) {
				t.Errorf("ORG-AC19 %d wait for %s, and its page tells %s: %q", n, form, role, words)
			}
		}
		if words := page("zz-other"); aboutLimits.MatchString(words) {
			t.Errorf("ORG-AC19 none wait for the other form, and its page speaks of %q", aboutLimits.FindString(words))
		}
	}

	// When it can't be told, the page says that something is missing, never that none wait.
	h.settled()
	h.in(h.acme, func(s *store.Store) {
		var a answer
		looked := 0
		dbfail.Watch(t, s.DB()).Each(t, func() { a = mia.get(mia.root + "/admin/forms/zz-acme-f") }, func(refused string) {
			looked++
			if a.status == http.StatusOK && !strings.Contains(a.words, waitFor(2, "message")) && !strings.Contains(a.words, notAll) {
				t.Errorf("ORG-AC19 %s the page of the form says nothing of those that wait, nor that something is missing: %q", refused, mainOf(a).words)
			}
		})
		if looked < 4 {
			t.Errorf("%d queries were refused, so this tests little", looked)
		}
	})
}

// scoredAt is a score on a page.
func scoredAt(n int) *regexp.Regexp { return regexp.MustCompile(fmt.Sprintf(`\b%d\b`, n)) }

// TestAHiddenOneShowsWhyItWasHeldAndNothingElse: its score and its reasons with their points,
// on the page, in the panel and to an agent.
func TestAHiddenOneShowsWhyItWasHeldAndNothingElse(t *testing.T) { // ORG-AC21, ORG-R14, E8
	t.Parallel()
	h := theService(t, withAgents)
	h.hides()
	mia, token := h.as(h.mia, h.acme), h.token(h.mia, h.acme)
	why := func(where, words string) {
		t.Helper()
		for _, want := range []string{screen.RuleLabel(screen.CheckExtraLinks), screen.RuleLabel(screen.CheckBlocked)} {
			if !strings.Contains(words, want) {
				t.Errorf("E8 %s does not say %q: %q", where, want, words)
			}
		}
		for _, points := range []int{9, 4, 5} {
			if !scoredAt(points).MatchString(words) {
				t.Errorf("E8 %s does not have the points %d: %q", where, points, words)
			}
		}
		if !regexp.MustCompile(`(?i)\bhidden\b`).MatchString(words) {
			t.Errorf("E8 %s does not say that the rest is hidden: %q", where, words)
		}
	}
	at := mia.root + "/admin/quarantine?sel=dim-1"
	panel := must(t, opened(mia, at), http.StatusOK)
	why("the panel", panel.words)
	side, ok := block(must(t, mia.get(at), http.StatusOK), "the open one", regexp.MustCompile(`<div [^>]*id="held-panel"`))
	if !ok {
		t.Fatal("the quarantine has no open message")
	}
	why("the page", side.words)
	list, rows := heldRows(must(t, mia.get(mia.root+"/admin/quarantine"), http.StatusOK))
	for _, id := range []string{"dim-1", "dim-2"} {
		if !strings.Contains(rows[id].words, "Hidden sender") {
			t.Errorf("E8 in the list %v the row of %s does not say that its sender is hidden: %q", list, id, rows[id].words)
		}
	}
	if head, _ := block(panel, "the heading", regexp.MustCompile(`<h2\b`)); head.words != "Hidden sender" {
		t.Errorf("E8 the panel is headed %q, want that its sender is hidden", head.words)
	}
	// A rule about its sender would be made of what is hidden.
	if buttons := buttonsOf(panel); slices.ContainsFunc(buttons, func(b string) bool { return strings.Contains(b, "sender") || strings.Contains(b, "address") }) {
		t.Errorf("E8 the panel offers %q, want nothing about a sender who is hidden", buttons)
	}
	if one := must(t, opened(mia, mia.root+"/admin/quarantine?sel=zz-acme-h1"), http.StatusOK); !strings.Contains(one.words, "Offer zz-acme") || strings.Contains(strings.ToLower(one.words), "hidden") {
		t.Errorf("ORG-AC21 one within the allowance shows %q, want what it says", one.words)
	}

	for _, one := range toolsOf(t, h, token) {
		if action, _ := mcpserver.ActionOf(one.Name); action != roles.Read {
			continue
		}
		args := one.args()
		if args["submission_id"] != nil {
			args["submission_id"] = "dim-1"
		}
		said := h.asks(token, one.Name, args)
		if found := keptBack.FindString(said); found != "" {
			t.Errorf("E8 the tool %s shows an agent %q: %.500s", one.Name, found, said)
		}
		if one.Name != "list_quarantine" {
			continue
		}
		if n := strings.Count(said, hiddenWhy+` \"Not spam\" moves it to the inbox if a place is left this month. If not, it waits.`); n != 2 || strings.Count(said, `"text_hidden"`) != 2 || !strings.Contains(said, `"id":"zz-acme-h1"`) {
			t.Errorf("E8 an agent is told %d times why a text is hidden and what \"Not spam\" does, want it of the two and of no other: %.900s", n, said)
		}
		for _, want := range []string{`"id":"dim-1"`, `"weight":4`, `"weight":5`, `"check":"` + string(screen.CheckExtraLinks) + `"`, `:9`} {
			if !strings.Contains(said, want) {
				t.Errorf("E8 an agent that lists the quarantine is not told %s: %.900s", want, said)
			}
		}
	}
	// Whoever searches for a word of it finds nothing, and what it says is not the way to learn that.
	search := func(word string) answer { return asIfAt(mia.get(mia.root+"/admin/search?q="+word), word) }
	for _, word := range []string{"qq-hidden", "qq-dimitri", "hides.example"} {
		if is := sameAnswer(search(word), search("nobody-wrote-this")); is != "" {
			t.Errorf("E8 a search for %s and for what nobody wrote: %s", word, is)
		}
	}
	// A hit would tell that the word is in it, so its rule has none.
	for _, value := range []string{"qq-dimitri@hides.example", "qq-hidden"} {
		kind := map[bool]string{true: screen.TypeEmail, false: screen.TypeKeyword}[strings.Contains(value, "@")]
		mia.post(mia.root+"/admin/rules", url.Values{"kind": {"block"}, "type": {kind}, "value": {value}})
	}
	h.in(h.acme, func(s *store.Store) {
		if n := value(t, s.DB(), "SELECT coalesce(sum(hits), 0) FROM filter_rules"); n != "0" {
			t.Errorf("E8 rules with a word of a hidden one count %s hits", n)
		}
	})
}

// TestDeletingOpensNoHiddenOne: with a plan of three messages, by posts alone.
func TestDeletingOpensNoHiddenOne(t *testing.T) { // ORG-AC21, ORG-R14, E8
	t.Parallel()
	h := theService(t, nil)
	h.allows(plan.Change{Messages: number(3)})
	ada := h.as(h.ada, h.acme)
	n := 0
	comes := func(words string, want fate) (id string) {
		t.Helper()
		n++
		thanked(t, words, writes(t, h, n, "/f/zz-acme-f", chrome, spam+words))
		if got := h.fate(h.acme, words); got != want {
			t.Fatalf("ORG-AC21 %s is %+v, want %+v", words, got, want)
		}
		h.in(h.acme, func(s *store.Store) {
			id = value(t, s.DB(), "SELECT id FROM submissions WHERE instr(data, ?) > 0", words)
		})
		return id
	}
	readable := url.Values{}
	for _, words := range []string{"zz-first", "zz-second", "zz-third"} {
		readable.Add("ids", comes(words, fate{Held: 1}))
	}
	hidden := comes("zz-fourth", fate{Hidden: 1})
	panel := func(id string) answer {
		return must(t, opened(ada, ada.root+"/admin/quarantine?sel="+id), http.StatusOK)
	}
	if words := panel(readable.Get("ids")).words; !strings.Contains(words, "zz-first") {
		t.Errorf("ORG-AC21 the first of three is not readable: %q", words)
	}
	must(t, ada.post(ada.root+"/admin/quarantine/delete", readable), http.StatusSeeOther)
	if left := h.fate(h.acme, "casino zz-acme zz-"); left != (fate{Hidden: 1}) {
		t.Fatalf("after three were deleted there are %+v, so this tests nothing", left)
	}
	if a := panel(hidden); strings.Contains(a.body, "zz-fourth") {
		t.Errorf("ORG-R14 deleting the three before it shows what the fourth says")
	}
	comes("zz-fifth", fate{Hidden: 1})
	if a := must(t, ada.get(ada.root+"/admin/quarantine"), http.StatusOK); strings.Contains(a.body, "zz-fourth") || strings.Contains(a.body, "zz-fifth") {
		t.Error("ORG-R14 the quarantine shows what a hidden one says")
	}
}
