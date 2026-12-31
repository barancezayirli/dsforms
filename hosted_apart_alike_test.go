package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/savedform"
)

// Two organizations that have the same of everything: whatever is looked up by a name, an
// address or a word instead of an id shows here what belongs to the other one.

// side is one of the two, as somebody sees it who is in that one alone.
type side struct {
	id, mark string
	ids      map[string]string
	who      access.User
	token    string   // of theirs, for everything there
	strange  []string // what belongs to the other one, and may be in nothing that this one is told
}

// connectedOn is since when each has its Twenty, which is what its page says of the connection: long
// ago, so that nothing else is of that day.
var connectedOn = map[string]time.Time{"zz-acme": time.Date(2019, time.November, 14, 10, 0, 0, 0, time.UTC), "zz-box": time.Date(2019, time.November, 27, 10, 0, 0, 0, time.UTC)}

const dayAndYear = "January 2, 2006"

// alikeInAll gives both what is the same to the letter, but for a mark in what only a person reads,
// and as many more messages this month as extra says.
func (w *twins) alikeInAll(extra map[string]int) (sides []side) {
	h, t := w.hosted, w.t
	t.Helper()
	acme := side{id: h.acme, mark: "zz-acme", ids: w.ids["own"], who: h.ada, strange: []string{"zz-box", "Boxworks", h.ben.Username, h.ben.ID}}
	box := side{id: h.box, mark: "zz-box", ids: w.ids["other's"], who: h.ben, strange: []string{"zz-acme", "Acme", h.ada.Username, h.ada.ID, h.jon.Username}}
	if w.both {
		acme.who, box.who = w.who, w.who
	}
	acme.strange = slices.AppendSeq(acme.strange, maps.Values(box.ids))
	box.strange = slices.AppendSeq(box.strange, maps.Values(acme.ids))
	acme.strange, box.strange = append(acme.strange, connectedOn["zz-box"].Format(dayAndYear)), append(box.strange, connectedOn["zz-acme"].Format(dayAndYear))
	sides = []side{acme, box}
	for i, one := range sides {
		sides[i].token = h.tokenNamed(one.who, one.id, "Reads")
		h.addsWaitlist(one.id, store.Waitlist{ID: one.mark + "-s", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Welcome to " + one.mark})
		h.in(one.id, func(s *store.Store) {
			words := func(what string) map[string]string {
				return map[string]string{"name": "Jane", "email": "jane@visitors.example", "message": what + " words, " + one.mark}
			}
			accepted(t, s, one.mark+"-g", one.mark+"-same", time.Hour, words("The same"))
			held(t, s, one.mark+"-g", one.mark+"-same-h", time.Hour, words("The same"))
			alreadyGives(t, s, one.mark+"-f")
			lostItsEmail(t, s, one.mark+"-f", one.mark+"-gift")
			_, err := s.AddFilterRule(screen.KindBlock, screen.TypeKeyword, "the same rule", "noted by "+one.mark)
			if err == nil {
				_, err = s.DB().Exec("INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip) VALUES (?, ?, 'sam@visitors.example', ?, '')",
					one.mark+"-s-1", one.mark+"-s", `{"company": "`+one.mark+`"}`)
			}
			missedTwenty(t, s, one.mark+"-f")
			agentAdds(t, s, one.mark+"-f", one.mark, "webhook https://hooks.example/"+one.mark)
			linkWaits(t, s, one.mark+"-f", "https://files.example/"+one.mark)
			if err == nil {
				_, err = s.DB().Exec("UPDATE connections SET api_key = ?, since = ?", one.mark+".made-up.key", connectedOn[one.mark].Format(time.DateTime))
			}
			if err == nil {
				_, err = s.DB().Exec("UPDATE runs SET said = ? WHERE id = 'zz-missed'", "It was not taken, "+one.mark)
			}
			if err != nil {
				t.Fatal(err)
			}
		})
		lee, err := h.main.CreateAccount("lee@"+one.mark+".example", theirPassphrase, termsNow)
		if err != nil {
			t.Fatal(err)
		}
		h.joinsAs(lee, one.id, one.who, service.Member)
		for n := range extra[one.mark] {
			thanked(t, "a message", writes(t, h, 100*len(one.mark)+n, "/f/"+one.mark+"-g", chrome, "message=one+more+"+one.mark))
		}
		h.settled()
		h.counts("before it", one.id, service.Tally{Accepted: extra[one.mark]})
	}
	return sides
}

// TestEachOfTwoThatAreAlikeShowsItsOwn: every page, file and address that one of them leads to,
// and all that an agent is told, right after the same was shown of the other.
func TestEachOfTwoThatAreAlikeShowsItsOwn(t *testing.T) { // ORG-AC9, ORG-AC10, ORG-AC29, ORG-R6, E1
	t.Parallel()
	for who, both := range map[string]bool{"to its owner": false, "to an owner of both": true} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			showsItsOwn(t, both)
		})
	}
}

func showsItsOwn(t *testing.T, both bool) {
	t.Helper()
	var sides []side
	extra := map[string]int{"zz-acme": 4, "zz-box": 1}
	w := twoApart(t, both, func(w *twins) { sides = w.alikeInAll(extra) })
	// Where each has to see what is its own, and what of it.
	own := map[string]string{
		"GET /admin": "", "GET /admin/forms": "", "GET /admin/waitlists": "", "GET /admin/tokens": "Asker MARK",
		"GET /admin/forms/{id}": "The same words, MARK", "GET /admin/forms/{id}/export": "The same words, MARK", "GET /admin/search": "The same words, MARK",
		"GET /admin/quarantine": "The same words, MARK", "GET /admin/rules": "casino MARK", "GET /admin/waitlists/{id}": "MARK",
		"GET /admin/waitlists/{id}/export": "MARK", "GET /admin/members": "lee@MARK.example", "GET /admin/plan": "",
		"GET " + formsPage: "Quotes MARK", "GET /admin/twenty": "Used by: Quotes MARK", "GET /admin/forms/{formID}/submissions/{subID}": "It was not taken, MARK",
	}
	for i, one := range sides {
		v, table := w.as(one.who, one.id), w.table(one.id)
		seen := map[string]string{}
		look := func(path, from string, a answer) {
			if both { // whose menu has the other one, and nothing else of it
				a.body = withoutInMenu(a.body, sides[1-i].id, w.nameOf(sides[1-i].id))
				if path == v.root+deletePage { // it says what somebody leaves with their account
					a.body = strings.ReplaceAll(a.body, w.nameOf(sides[1-i].id), "")
				}
			}
			seen["GET "+strings.TrimPrefix(routeOf(table, "GET", path), v.root)] += a.body
			staysIn(t, path+", linked from "+from+",", v.root, a)
			for _, strange := range append([]string{w.dir, "/admin/users", "/admin/backups"}, one.strange...) {
				if strings.Contains(a.body, strange) || strings.Contains(fmt.Sprint(a.to, a.header), strange) {
					t.Errorf("ORG-AC9 %s of %s has %q of the other one, or of an install", path, one.mark, strange)
				}
			}
		}
		pages, _ := eachPageOf(t, v, func(path string) bool { return strings.HasPrefix(path, v.root+"/") }, func(path, from string, a answer) {
			look(path, from, a)
			if strings.Contains(path, "/submissions/") || strings.Contains(path, "sel=") {
				look(path, "itself, as a piece", opened(v, path))
			}
		})
		if pages < 20 {
			t.Errorf("only %d pages of %s were opened", pages, one.mark)
		}
		for _, words := range []string{"the same words", "jane@visitors.example", "zz-", "sam", ""} {
			path := v.root + "/admin/search?q=" + url.QueryEscape(words)
			look(path, "the field", must(t, v.get(path), http.StatusOK))
		}
		// The closed page of a suspended one alone leads there.
		w.suspends(one.id)
		look(v.root+formsPage, "the closed page", must(t, v.get(v.root+formsPage), http.StatusOK))
		w.restores(one.id)
		for name, words := range own {
			has, ok := seen[name]
			if words = strings.ReplaceAll(words, "MARK", one.mark); !ok || !strings.Contains(has, words) {
				t.Errorf("%s of %s was opened: %v, and does not have %q, so this tests little", name, one.mark, ok, words)
			}
		}
		if since := connectedOn[one.mark].Format(dayAndYear); !strings.Contains(seen["GET /admin/twenty"], "Connected on "+since) {
			t.Errorf("ORG-AC9 the page of Twenty of %s does not say that it is connected since %s", one.mark, since)
		}
		for name := range asksOf(t, table, v.root) {
			if method, route, _ := strings.Cut(name, " "); method == "GET" && strings.HasPrefix(route, "/admin") && !onlyWithStripe(route) && seen[name] == "" {
				t.Errorf("no page of %s leads to %s, so nobody looked at it", one.mark, name)
			}
		}
		itsPlan := must(t, v.get(v.root+"/admin/plan"), http.StatusOK)
		users := map[string]string{"zz-acme": "5 of 100, 1 invite", "zz-box": "4 of 100, 1 invite"}[one.mark]
		itsPlan.saysAll(t, "ORG-AC9 the plan of "+one.mark, fmt.Sprintf("Submissions this month %d of 100", extra[one.mark]), "Forms 2 of 100", "Users "+users)
		w.settled() // whoever looks at a message has read it
		w.ofOwn.Back()
		w.ofOther.Back()

		told := ""
		asks := func(tool, args string) {
			a := w.asksATool(one.token, tool, args)
			if a.status != http.StatusOK || strings.Contains(a.body, `"isError":true`) {
				t.Errorf("an agent of %s asks for %s and is told %d %.300q", one.mark, tool, a.status, a.body)
			}
			told += a.body
		}
		for _, name := range slices.Sorted(maps.Keys(callsOfTools)) {
			for _, c := range callsOfTools[name] {
				if strings.HasPrefix(name, "list_") || strings.HasPrefix(name, "get_") || strings.HasPrefix(name, "search_") {
					args := aKind.ReplaceAllStringFunc(c.args, func(kind string) string { return one.ids[strings.Trim(kind, "<>")] })
					asks(name, args)
				}
			}
		}
		asks("search_submissions", `{"query": "the same words"}`)
		for _, strange := range one.strange {
			if strings.Contains(told, strange) {
				t.Errorf("ORG-AC9 an agent of %s is told %q of the other one", one.mark, strange)
			}
		}
		if !strings.Contains(told, "The same words, "+one.mark) || !strings.Contains(told, "noted by "+one.mark) {
			t.Errorf("an agent of %s is told its message: %v, and its rule: %v", one.mark, strings.Contains(told, "The same words, "+one.mark), strings.Contains(told, "noted by "+one.mark))
		}
	}
	// The month of one is full, and a message to each comes in: only that one is told of it.
	w.except(w.acme, plan.Change{Messages: number(extra["zz-acme"])})
	for n, one := range sides {
		thanked(t, "a message", writes(t, w, 900+n, "/f/"+one.mark+"-g", chrome, "message=the+last,+"+one.mark))
	}
	w.settled()
	for _, one := range sides {
		v, full, said := w.as(one.who, one.id), one.id == w.acme, ""
		for _, path := range []string{"", "/forms", "/forms/" + one.mark + "-g", "/quarantine", "/waitlists"} {
			said += strings.Join(aboutLimits.FindAllString(withoutUnread(v.at(path)), -1), " ")
		}
		if itsPlan := v.at("/plan"); strings.Contains(itsPlan.words, "instead of 100") != full || (said != "") != full {
			t.Errorf("ORG-AC9 only the month of zz-acme is full, and %s is told %q, and of its plan %.300q", one.mark, said, mainOf(itsPlan).words)
		}
	}
}

// TestWhatIsDoneInOneTabStaysThere: somebody who owns both has a page of each open in one
// browser, and sends what is on them in turn. Each goes to the organization of its page.
func TestWhatIsDoneInOneTabStaysThere(t *testing.T) { // ORG-AC10, ORG-AC9, E1
	t.Parallel()
	const parts = 6 // side by side, each with a folder of its own
	for part := range parts {
		t.Run(fmt.Sprintf("part %d of %d", part+1, parts), func(t *testing.T) {
			t.Parallel()
			inTwoTabs(t, part, parts)
		})
	}
}

func inTwoTabs(t *testing.T, part, parts int) {
	t.Helper()
	w := twoApart(t, true, func(w *twins) { // whose role is changed in one, or who is put out of it, is in the other too
		w.joinsAs(w.ada, w.box, w.ben, service.Admin)
		w.joinsAs(w.ben, w.acme, w.ada, service.Admin)
		// A form of Acme writes to somebody of neither; alike, one of Boxworks does.
		w.in(w.box, func(s *store.Store) {
			f, err := s.GetForm("zz-box-f")
			if err == nil {
				f.EmailTo = "zz-box-notify@people.example"
				err = savedform.Save(s, f)
			}
			if err != nil {
				w.t.Error(err)
			}
		})
	})
	v := w.browser()
	type tab struct {
		root   string
		offers map[string]offer
	}
	var tabs []tab
	for _, id := range []string{w.acme, w.box} {
		v.root = rootOf(id)
		tabs = append(tabs, tab{v.root, offersOf(t, v, w.table(id), func(string, answer) {})})
	}
	w.settled() // whoever looks at a message has read it
	w.ofOwn.Back()
	w.ofOther.Back()
	w.mainBack()
	sent := 0
	for n, name := range slices.Sorted(maps.Keys(tabs[0].offers)) {
		if n%parts != part || !strings.HasPrefix(name, "POST /admin/") || name == "POST /admin/logout" || name == "POST /admin/login" ||
			name == "POST /admin/organization/delete" { // with no name typed it does nothing, and else there is nothing left to compare
			continue
		}
		if _, both := tabs[1].offers[name]; !both {
			t.Errorf("%s is offered in one of two that are alike", name)
			continue
		}
		sent++
		for i, here := range tabs {
			there := tabs[1-i]
			v.root = there.root
			must(t, v.get(there.root+"/admin/forms"), http.StatusOK) // the other tab is the one used last
			o := here.offers[name]
			if o.fields.Has("role") {
				o.fields.Set("role", "member") // the page has what they are now
			}
			w.settled()
			visit := w.ofMain.Changed() // that tab is noted as the one used last
			a := o.send(v)
			w.settled()
			own, other, otherID := w.ofOwn, w.ofOther, w.box
			if i == 1 {
				own, other, otherID = w.ofOther, w.ofOwn, w.acme
			}
			if a.status >= 500 || a.to != "" && !isIn(here.root, a.to) && name != "POST /admin/organization/leave" && name != "POST /admin/organizations/new" {
				t.Errorf("ORG-AC10 %s answers %d and leads to %q, want an address in %s", name, a.status, a.to, here.root)
			}
			if changed := other.Changed(); changed != "" {
				t.Errorf("ORG-AC10 %s in one tab changed in the organization of the other\n%s", name, changed)
			}
			main := w.ofMain.Changed()
			for line := range strings.Lines(main) {
				if strings.Contains(line, otherID) && !strings.Contains(visit, line) {
					t.Errorf("ORG-AC10 %s in one tab changed of the organization of the other: %s", name, line)
				}
			}
			if own.Changed() == "" && main == visit {
				t.Errorf("%s changes nothing in %s, so this tests nothing of it: %d %.200q", name, here.root, a.status, a.words)
			}
			w.ofOwn.Back()
			w.ofOther.Back()
			w.mainBack()
			v.hold(auth.CookieName, w.session)
		}
	}
	if sent < 25/parts {
		t.Errorf("only %d forms were sent", sent)
	}
}
