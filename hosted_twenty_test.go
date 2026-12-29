package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Twenty on the hosted service (T36 of phase 4; after-a-submit.md R5, R8, R23, AC15 and AC48,
// design E12, E13, E14 and E17): whom it is for, what the plan says, and two organizations with one
// Twenty. What is the same at an install is in the files twenty_*_test.go.

const noTwenty = "Twenty is not in your plan"

// TestOnTheServiceTwentyIsReachedOverHTTPSAlone, and never inside the network of the service.
func TestOnTheServiceTwentyIsReachedOverHTTPSAlone(t *testing.T) { // ACT-AC15, ACT-AC49, E14
	t.Parallel()
	h, tw := withTwenty(t)
	h.twentyOf(h.acme, "f1", h.ada, tw, func(c *crm) {
		wrong := map[string]string{"http": twentytest.Address, "no scheme": "crm.example.com"}
		for what, inside := range insideAddresses {
			wrong[what] = strings.Replace(inside, "http://", "https://", 1)
		}
		for what, typed := range wrong {
			a := c.types(c.page(), typed, c.Key)
			if got := reasonAt(a); got == "" || wrongAt(a) != addressOfTwenty || (what == "http" || what == "no scheme") && !strings.Contains(got, startHTTPS) {
				t.Errorf("ACT-AC15 of %s, %s, the page says %q at %q", what, typed, got, wrongAt(a))
			}
			c.is("ACT-AC15", what, "none")
		}
		if n := len(c.Requests()); n != 0 {
			t.Errorf("ACT-AC49 for addresses that are none for the service Twenty was asked %d times", n)
		}
		c.connects(c.Key)
		c.savesPeople("f1")
		c.saved("ACT-AC16", c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello."))
		c.hasPeople("ACT-AC16", "Ada Lovelace <ada@example.com>")
	})
}

// waysToTwenty are all that can be asked of the page of Twenty, as an owner's page has them.
func (c *crm) waysToTwenty() map[string]func(v *visitor) answer {
	c.t.Helper()
	at, step := c.v.root+"/admin/twenty", c.v.stepAt(c.v.theList("f1"), 1).at
	ways := map[string]func(v *visitor) answer{
		"opened":          func(v *visitor) answer { return v.get(at) },
		"a new step":      func(v *visitor) answer { return v.get(v.root + "/admin/forms/f1/after/new/twenty") },
		"its step opened": func(v *visitor) answer { return v.get(step) },
	}
	page := c.page()
	posts := func(what string, page answer, button string, typed typing) {
		path, form := c.v.fills(page, button, typed)
		ways[what] = func(v *visitor) answer { return v.post(path, form) }
	}
	if button := missedIn(page); button != "" {
		posts("all tried again", page, button, nil)
	}
	posts("disconnect, asked", page, disconnectIt, nil)
	asks := mainOf(plainly(must(c.t, c.v.press(page, disconnectIt, nil), http.StatusOK)))
	posts("disconnected", asks, buttonsOf(asks)[0], nil)
	return ways
}

// TestWhomTheConnectionIsFor: an owner and an admin connect and disconnect, a member is refused
// whatever they ask for, and nobody reads the key.
func TestWhomTheConnectionIsFor(t *testing.T) { // ACT-R5, ACT-AC10, ACT-AC15, ORG §5a
	t.Parallel()
	h, tw := withTwenty(t)
	h.twentyOf(h.acme, "f1", h.ada, tw, func(c *crm) {
		connect := c.page()
		path, form := c.v.fills(connect, connectIt, typing{addressOfTwenty: twentyOverHTTPS, keyOfTwenty: "zz-typed.by.a-member"})
		c.savesPeopleOnceConnected()
		id := c.tried("f1", "message=Hello.") // of nobody, so it failed
		c.failed("ACT-AC16", id)
		ways := c.waysToTwenty()
		ways["connected"] = func(v *visitor) answer { return v.post(path, form) }
		owner := c.v
		h.everyRole(func(role roles.Role, v *visitor) {
			c.v = v
			defer func() { c.v = owner }()
			if role != roles.Member {
				page := c.page()
				if page.buttonOf(disconnectIt) == nil {
					t.Errorf("ACT-AC15 an %s can't disconnect: %q", role, buttonsOf(mainOf(page)))
				}
				showsNoPart(t, "ACT-R5", "the page of an "+string(role), page.body, c.Key)
				c.disconnects()
				c.is("ACT-AC15", "disconnected by an "+string(role), "none")
				c.connects(c.Key)
				return
			}
			for what, ask := range ways {
				a := ask(v)
				method := map[bool]string{true: "POST", false: "GET"}[a.posted]
				if is := isRefusal(v, method, a); is != "" {
					t.Errorf("ACT-R5 a member has Twenty %s: %s", what, is)
				}
				for _, page := range []answer{a, v.lands(a)} {
					showsNoPart(t, "ACT-R5", "what a member is answered, "+what, page.body+fmt.Sprint(page.header), c.Key, "crm.example.com")
				}
				c.holds("ACT-R5", "a member has it "+what, c.Key)
			}
			// What a message did is for everybody, and so is one more try.
			if one := c.line(id); one.again == nil {
				t.Errorf("ACT-R6 a member can't have one message tried again: %q", one.words)
			}
			if menu, _ := menu(v.at("")); slices.ContainsFunc(menu, func(place string) bool { return strings.Contains(place, "/twenty") }) {
				t.Errorf("ACT-AC10 the menu of a member leads to Twenty: %q", menu)
			}
		})
	})
}

func (c *crm) savesPeopleOnceConnected() {
	c.t.Helper()
	c.connects(c.Key)
	c.savesPeople("f1")
}

// everyTool has an agent ask each tool about one message, but those that would take it away.
func (h *hosted) everyTool(token, message, form string, look func(name, said string)) {
	h.t.Helper()
	for _, one := range toolsOf(h.t, h, token) {
		if strings.HasPrefix(one.Name, "delete") || strings.HasPrefix(one.Name, "empty") || strings.HasPrefix(one.Name, "mark_spam") {
			continue
		}
		args := one.args()
		for name := range args {
			if name == "submission_id" {
				args[name] = message
			}
			if name == "form_id" {
				args[name] = form
			}
		}
		look(one.Name, h.asks(token, one.Name, args))
	}
}

// TestNeitherAnAgentNorAFileHasTheKey: no tool gives it or the address, and the file that an
// organization takes along says that there is one.
func TestNeitherAnAgentNorAFileHasTheKey(t *testing.T) { // ACT-R5, ACT-AC15, PAY-AC34
	t.Parallel()
	h, tw := withTwenty(t, withAgents)
	h.twentyOf(h.acme, "f1", h.ada, tw, func(c *crm) {
		c.savesPeopleOnceConnected()
		id := c.tried("f1", "message=Hello.")
		token := h.token(h.ada, h.acme)
		look := func(what, text string) { showsNoPart(t, "ACT-R5", what, text, c.Key, "crm.example.com") }
		look("the greeting of an agent", h.calls("203.0.113.9", token).Body.String())
		list := httptest.NewRecorder()
		h.ServeHTTP(list, mcpRequest(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`, token))
		look("the list of the tools", list.Body.String())
		about := 0
		h.everyTool(token, id, "f1", func(name, said string) {
			look("the answer of "+name, said)
			if strings.Contains(said, "Twenty") || strings.Contains(said, `twenty`) {
				about++
			}
		})
		if about == 0 {
			t.Error("ACT-R6 no tool says what became of the message in Twenty, so this looks at nothing")
		}
	})
}

// TestTheFileSaysThatTwentyIsConnected, and not with which key.
func TestTheFileSaysThatTwentyIsConnected(t *testing.T) { // ACT-AC15, PAY-AC34
	t.Parallel()
	h, _ := exports(t, nil)
	const key = "zz-made-up.key-of.a-file"
	h.in(h.acme, func(s *store.Store) {
		if err := s.Connect(store.Connection{Kind: store.StepTwenty, Address: twentyOverHTTPS, Key: key, Since: h.now()}); err != nil {
			t.Fatal(err)
		}
	})
	ada := h.as(h.ada, h.acme)
	all := inTheZip(t, ada.loads(ada.makesFile(nil)).body)
	if !regexp.MustCompile(`(?m)^twenty,set,set,`).MatchString(all) {
		t.Errorf("ACT-AC15 the file does not say that Twenty is connected: %.900s", all)
	}
	showsNoPart(t, "ACT-AC15", "the file", all, key, "crm.example.com")
}

// TestAPlanWithoutTwenty: the steps and the connection stay and say so, what comes meanwhile is
// left out for good, and all goes on once the plan has it again.
func TestAPlanWithoutTwenty(t *testing.T) { // ACT-R23, ACT-AC48, ACT-AC15, E12
	t.Parallel()
	h, tw := withTwenty(t)
	h.twentyOf(h.acme, "f1", h.ada, tw, func(c *crm) {
		c.savesPeopleOnceConnected()
		before := flow(t, c.s, "f1")
		c.saved("ACT-AC48", c.tried("f1", "name=Ada Lovelace", "email=ada@example.com"))
		h.plansTwenty(false)
		c.Forget()
		id := c.tried("f1", "name=Grace Hopper", "email=grace@example.com")
		if one := c.line(id); one.done || one.again != nil || !strings.Contains(one.words, "Not in your plan") || !strings.HasPrefix(c.stood(id), "left_out") {
			t.Errorf("ACT-AC48 a message that comes meanwhile says %q (a button: %v), and is %q; want that it is not in the plan", one.words, one.again != nil, c.stood(id))
		}
		if n := len(c.Requests()); n != 0 {
			t.Errorf("ACT-AC48 with a plan without it Twenty was asked %d times", n)
		}
		if got := flow(t, c.s, "f1"); got != before {
			t.Errorf("E12 the steps are %q, want them kept, %q", got, before)
		}
		c.holds("E12", "with a plan without it", c.Key)
		c.v.theList("f1").saysAll(t, "ACT-AC48", savePerson, "Not in your plan")
		h.everyRole(func(role roles.Role, v *visitor) {
			if role == roles.Member {
				return
			}
			for _, path := range []string{"/twenty", c.v.stepAt(c.v.theList("f1"), 1).at} {
				path = strings.TrimPrefix(path, c.v.root+"/admin")
				page := plainly(must(t, v.at(path), http.StatusOK))
				if !strings.Contains(page.reads(), noTwenty) {
					t.Errorf("ACT-AC48 to an %s %s does not say that Twenty is not in the plan: %.600s", role, path, mainOf(page).reads())
				}
				if page.buttonOf(connectIt) != nil {
					t.Errorf("ACT-AC48 with a plan without it an %s can connect on %s", role, path)
				}
			}
		})
		// A press on a page from before saves nothing either.
		if a := c.v.get(c.v.root + "/admin/twenty"); a.buttonOf(disconnectIt) == nil {
			t.Errorf("E12 with a plan without it nobody can take the key away: %q", buttonsOf(mainOf(a)))
		}

		h.plansTwenty(true)
		c.saved("ACT-AC48", c.tried("f1", "name=Mary Somerville", "email=mary@example.com"))
		if stood := c.stood(id); !strings.HasPrefix(stood, "left_out") || missedIn(c.page()) != "" {
			t.Errorf("E12 what was left out is %q once the plan has it again, and the page has the button %q; want it left out for good", stood, missedIn(c.page()))
		}
		c.hasPeople("ACT-AC48", "Ada Lovelace <ada@example.com>", "Mary Somerville <mary@example.com>")
	})
}

// TestATestAsksNothingWithoutThePlan: "Send a test" on a page from before says that Twenty is not in the
// plan, and nothing of whether the key and the fields hold, which nobody looked at.
func TestATestAsksNothingWithoutThePlan(t *testing.T) { // ACT-AC48, ACT-R23
	t.Parallel()
	h, tw := withTwenty(t)
	h.twentyOf(h.acme, "f1", h.ada, tw, func(c *crm) {
		c.connects(c.Key)
		added := c.v.adds("f1", kindNamed(store.StepTwenty))
		c.savesPeople("f1")
		for what, page := range map[string]answer{"of the step": c.opensPeople("f1"), "of a new step": added} {
			path, form := c.maps(page, sendATest)
			h.plansTwenty(false)
			c.Forget()
			words := mainOf(plainly(c.v.post(path, form))).reads()
			if n := len(c.Requests()); n != 0 {
				t.Errorf("ACT-AC48 without the plan a test on the page %s asks Twenty %d times", what, n)
			}
			if !strings.Contains(words, "ot in your plan") || testWorked.MatchString(words) {
				t.Errorf("ACT-AC48 without the plan a test on the page %s says %.600s; want that it is not in the plan, and that alone", what, words)
			}
			h.plansTwenty(true)
		}
	})
}

// testWorked is how a test that went well is told.
var testWorked = regexp.MustCompile(`(?i)the key holds`)

// TestTwentyIsNotAddedWithoutThePlan: neither by its page nor by one that is open from before.
func TestTwentyIsNotAddedWithoutThePlan(t *testing.T) { // ACT-AC48, ACT-R23
	t.Parallel()
	h, tw := withTwenty(t)
	h.twentyOf(h.acme, "f1", h.ada, tw, func(c *crm) {
		connect := c.page()
		h.plansTwenty(false)
		if a := c.types(connect, twentyOverHTTPS, c.Key); !strings.Contains(a.reads(), noTwenty) {
			t.Errorf("ACT-AC48 connected on a page from before it says %.600s", mainOf(a).reads())
		}
		c.is("ACT-AC48", "connected on a page from before", "none")
		h.plansTwenty(true)
		c.connects(c.Key)
		step := c.v.adds("f1", kindNamed(store.StepTwenty))
		h.plansTwenty(false)
		if a := c.sets(step); flow(t, c.s, "f1") != "" || !strings.Contains(a.reads(), noTwenty) {
			t.Errorf("ACT-AC48 saved on a page from before the steps are %q, and it says %.600s", flow(t, c.s, "f1"), mainOf(a).reads())
		}
		page := plainly(c.v.at("/forms/f1/after/new/twenty"))
		if page.buttonOf(saveAction) != nil || !strings.Contains(page.reads(), noTwenty) {
			t.Errorf("ACT-AC48 a new step can be added, or the page says nothing of the plan: %.600s", mainOf(page).reads())
		}
	})
}

// TestWhileThePlanCanNotBeReadARunWaits: that is neither a yes nor a no, and nothing speaks of what
// is not in a plan.
func TestWhileThePlanCanNotBeReadARunWaits(t *testing.T) { // ACT-AC48, E13
	t.Parallel()
	h, tw := withTwenty(t)
	h.twentyOf(h.acme, "f1", h.ada, tw, func(c *crm) {
		c.savesPeopleOnceConnected()
		// Once disconnected its run failed, and one more try is asked for while the plan can't be read.
		c.disconnects()
		id := c.tried("f1", "name=Ada Lovelace", "email=ada@example.com")
		c.connects(c.Key)
		again := c.line(id).again
		h.settled()
		c.Forget()
		const breaks, mends = "PRAGMA legacy_alter_table = ON; ALTER TABLE plans RENAME TO zz_plans", "PRAGMA legacy_alter_table = ON; ALTER TABLE zz_plans RENAME TO plans"
		if _, err := h.main.DB().Exec(breaks); err != nil {
			t.Fatal(err)
		}
		c.v.post(again.action, again.values)
		h.settled()
		one := c.line(id)
		if stood := c.stood(id); !strings.HasPrefix(stood, "waits") || one.done || one.again != nil || strings.Contains(one.words, "in your plan") {
			t.Errorf("E13 while the plan can't be read the step is %q and reads %q; want that it waits", stood, one.words)
		}
		if n := len(c.Requests()); n != 0 {
			t.Errorf("E13 while the plan can't be read Twenty was asked %d times", n)
		}
		if page := c.v.at("/twenty"); page.status >= 500 || strings.Contains(page.reads(), noTwenty) {
			t.Errorf("E13 while the plan can't be read the page of Twenty is answered %d, and says %.600s", page.status, mainOf(page).reads())
		}
		if _, err := h.main.DB().Exec(mends); err != nil {
			t.Fatal(err)
		}
		h.behind.SendMail(context.Background()) // as every minute
		support.Comes(t, "the person to be saved", func() (any, bool) { return c.stood(id), strings.HasPrefix(c.stood(id), "done") })
		c.hasPeople("E13", "Ada Lovelace <ada@example.com>")
	})
}

// TestAnInstallSaysNoWordOfAPlan, on any page of Twenty.
func TestAnInstallSaysNoWordOfAPlan(t *testing.T) { // ACT-R23, ACT-AC15
	t.Parallel()
	c := newCRM(t)
	pages := []answer{c.page(), c.v.adds("f1", kindNamed(store.StepTwenty))}
	c.aConnected()
	pages = append(pages, c.page(), c.opensPeople("f1"))
	c.EndKey(c.Key)
	c.failed("ACT-AC19", c.tried("f1", "name=Ada Lovelace", "email=ada@example.com"))
	pages = append(pages, c.page(), c.opensPeople("f1"), c.v.theList("f1"))
	for _, page := range pages {
		if word := later.FindString(mainOf(page).reads()); word != "" {
			t.Errorf("ACT-R23 on an install %s says %q: %.600s", page.path, word, mainOf(page).reads())
		}
	}
}

// TestTwoOrganizationsWithOneTwentyMakeOneCompany: a run of the one waits for a run of the other
// where both have the same connection. Neither sees that the other has it.
func TestTwoOrganizationsWithOneTwentyMakeOneCompany(t *testing.T) { // ACT-R8, ACT-R5, E17
	t.Parallel()
	h, tw := withTwenty(t)
	w := new(watch)
	h.twentyOf(h.acme, "f1", h.ada, tw, func(ours *crm) {
		ours.savesPeopleOnceConnected()
		h.twentyOf(h.box, "f2", h.ben, tw, func(theirs *crm) {
			if page := theirs.page(); page.buttonOf(connectIt) == nil || strings.Contains(page.reads(), "Connected on") {
				t.Errorf("ACT-R5 to another organization Twenty is connected: %.600s", mainOf(page).reads())
			}
			theirs.is("ACT-R5", "of another organization", "none")
			theirs.connects(tw.Key)
			theirs.savesPeople("f2")
			h.settled()
			w.sees(tw, nil)
			ids := []string{ours.comes("f1", "name=Ada Lovelace", "email=ada@example.com", "company=Acme"), theirs.comes("f2", "name=Grace Hopper", "email=grace@example.com", "company=acme")}
			ours.isTried(ids[0])
			theirs.isTried(ids[1])
			h.settled()
			w.keeps(t, "ACT-R8")
			ours.saved("ACT-R8", ids[0])
			theirs.saved("ACT-R8", ids[1])
			if n := len(tw.Live(twentytest.Companies)); n != 1 || len(tw.Live(twentytest.People)) != 2 {
				t.Errorf("ACT-R8 two organizations with one Twenty made %d companies, and it has %q; want one, and both people", n, ours.people())
			}
			// The key of the one ends for both, as each finds out by itself.
			tw.EndKey(tw.Key)
			theirs.failed("ACT-AC19", theirs.tried("f2", "name=Mary Somerville", "email=mary@example.com"), noLongerTaken)
			ours.holds("ACT-R5", "of the one while the other was told", tw.Key)
		})
	})
}

// TestTheButtonNotesWhatIsDueOnce: visitors wait for the same turn to write to the main database,
// so however many are tried again it is one write, and it is there before any of them waits.
func TestTheButtonNotesWhatIsDueOnce(t *testing.T) { // ACT-AC19, ACT-AC14, E7
	t.Parallel()
	const many = 8
	h, tw := withTwenty(t)
	holds, goesOn := new(sync.Mutex), make(chan struct{})
	waits := false
	tw.Before = func(twentytest.Request) http.HandlerFunc {
		holds.Lock()
		now := waits
		holds.Unlock()
		if now {
			select {
			case <-goesOn:
			case <-time.After(support.Hangs):
			}
		}
		return nil
	}
	h.twentyOf(h.acme, "f1", h.ada, tw, func(c *crm) {
		c.savesPeopleOnceConnected()
		c.disconnects()
		var ids []string
		for n := range many {
			ids = append(ids, c.tried("f1", fmt.Sprintf("name=Person %d", n), fmt.Sprintf("email=person%d@example.com", n)))
		}
		c.connects(c.Key)
		h.settled()
		page := c.page()
		for _, one := range []string{"CREATE TABLE zz_notes (at TEXT)", "CREATE TRIGGER zz_i AFTER INSERT ON steps_due BEGIN INSERT INTO zz_notes VALUES ('in'); END", "CREATE TRIGGER zz_u AFTER UPDATE ON steps_due BEGIN INSERT INTO zz_notes VALUES ('up'); END"} {
			if _, err := h.main.DB().Exec(one); err != nil {
				t.Fatal(err)
			}
		}
		holds.Lock()
		waits = true
		holds.Unlock()
		answered := make(chan struct{})
		button := page.buttonOf(missedIn(page))
		if got := allAgain.FindStringSubmatch(missedIn(page)); got == nil || got[1] != fmt.Sprint(many) || button == nil {
			t.Fatalf("ACT-AC19 the page has the button %q, want one that tries %d again", missedIn(page), many)
		}
		go func() { defer close(answered); c.v.post(button.action, button.values) }()
		support.Within(t, support.Hangs, answered, "the answer to the button, which waits for nobody in Twenty")
		if n := value(t, h.main.DB(), "SELECT count(*) FROM steps_due WHERE organization_id = ?", h.acme); n != "1" {
			t.Errorf("ACT-AC14 with %d that wait there are %s notes that steps are due", many, n)
		}
		if n := value(t, h.main.DB(), "SELECT count(*) FROM zz_notes"); n != "1" && n != "2" {
			t.Errorf("E7 the button wrote %s times to the main database for %d messages, want once or twice", n, many)
		}
		close(goesOn)
		for _, id := range ids {
			support.Comes(t, "all to be saved", func() (any, bool) { return c.stood(id), !strings.HasPrefix(c.stood(id), "waits") })
			c.saved("ACT-AC19", id)
		}
		h.settled()
		if n := value(t, h.main.DB(), "SELECT count(*) FROM steps_due"); n != "0" {
			t.Errorf("ACT-AC12 with nothing left there are %s notes", n)
		}
	})
}

// TestWhatIsMissedIsAskedOfOneOrganizationAlone: the button of the one tries nothing of the other.
func TestWhatIsMissedIsAskedOfOneOrganizationAlone(t *testing.T) { // ACT-R5, ACT-AC19
	t.Parallel()
	h, tw := withTwenty(t)
	h.twentyOf(h.acme, "f1", h.ada, tw, func(ours *crm) {
		h.twentyOf(h.box, "f2", h.ben, tw, func(theirs *crm) {
			for _, c := range []*crm{ours, theirs} {
				form := map[*crm]string{ours: "f1", theirs: "f2"}[c]
				c.connects(c.Key)
				c.savesPeople(form)
				c.disconnects()
				c.failed("ACT-R10", c.tried(form, "name=Ada Lovelace", "email=ada@example.com"), notConnected)
				c.connects(c.Key)
			}
			page := ours.page()
			// The button of ours, sent by somebody who is in both, to the other: it is for what is there.
			ours.triesAll("ACT-AC19", page, 1)
			h.settled()
			if left := missedIn(theirs.page()); left == "" {
				t.Error("ACT-R5 the button of one organization tried what the other missed")
			}
			// By the other's address she is refused, and nothing of theirs is tried.
			button := theirs.page().buttonOf(missedIn(theirs.page()))
			stranger := h.as(h.ada, h.box)
			if a := stranger.lands(stranger.post(button.action, url.Values(button.values))); missedIn(theirs.page()) == "" {
				t.Errorf("ACT-R5 somebody else pressed the button of an organization, answered %d", a.status)
			}
		})
	})
}

// TestNothingOfARefusalIsSaidAnywhere: whoever is at an address chose each word of its answer, and it
// can repeat what it was sent and name others. In whatever way it is asked, none of that comes into a
// line of the log, onto a page or to an agent.
func TestNothingOfARefusalIsSaidAnywhere(t *testing.T) { // ACT-R5, ACT-AC18, ACT-AC49, ORG-AC34
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	const forged, wrote, another = "zz-forged", "ada@example.com", "grace@example.com"
	h, tw := withTwenty(t, withAgents)
	var refuses atomic.Bool
	tw.Before = func(r twentytest.Request) http.HandlerFunc {
		if !refuses.Load() {
			return nil
		}
		says, err := json.Marshal(map[string]any{"statusCode": 418, "messages": []string{forged + " " + r.Key + " " + wrote + " " + another}, "error": forged + " " + another,
			"code": "BAD\n2027/01/01 00:00:00 " + forged + ": " + r.Key + " " + wrote + " " + another + " <b>" + strings.Repeat("ZZ", 100_000)})
		if err != nil {
			t.Error(err)
		}
		return twentytest.Page(http.StatusTeapot, "application/json; charset=utf-8", string(says))
	}
	h.twentyOf(h.acme, "f1", h.ada, tw, func(c *crm) {
		c.savesPeopleOnceConnected()
		step := c.opensPeople("f1")
		connect := h.twentyPageOf(h.box, h.ben, tw)
		token := h.token(h.ada, h.acme)
		log := ownprocess.LogOf(t)
		refuses.Store(true)
		looks := func(where, text string) {
			t.Helper()
			showsNoPart(t, "ACT-R5", where, text, forged, c.Key, "ZZZZ", another)
		}
		looks("the page that connects", plainly(connect(c.Key)).body)
		looks("the page of the step", c.opensPeople("f1").body)
		looks("the page after a test", plainly(c.v.lands(c.v.post(c.maps(step, sendATest)))).body)
		id := c.tried("f1", "name=Ada Lovelace", "email="+wrote, "message=Hello.")
		if one := c.line(id); one.done {
			t.Fatalf("the step of the message is done, so this tests nothing: %q", one.words)
		}
		looks("the page of a message", c.v.at("/forms/f1/submissions/"+id).body)
		looks("the list of the steps", c.v.theList("f1").body)
		h.everyTool(token, id, "f1", func(name, said string) { looks("the answer of "+name, said) })
		h.settled()
		said := log.String()
		for _, asked := range []string{"twenty: connect: ", "twenty: fields: ", "twenty: test: "} {
			if !strings.Contains(said, asked+"Twenty refused the request") {
				t.Errorf("the log has no refusal after %q, so this looks at nothing: %.600q", asked, said)
			}
		}
		looks("the log", said)
		showsNoPart(t, "ORG-AC34", "the log", strings.ToLower(said), wrote)
	})
}

// twentyPageOf opens the page that connects for somebody of an organization, and types a key there.
func (h *hosted) twentyPageOf(id string, who access.User, tw *twentytest.Twenty) (types func(key string) answer) {
	h.t.Helper()
	c := &crm{Twenty: tw, t: h.t, address: twentyOverHTTPS, followed: &followed{t: h.t, r: h, v: h.as(who, id)}}
	page := c.page()
	return func(key string) answer { return c.types(page, twentyOverHTTPS, key) }
}

// TestConnectingIsCountedWithTheTests: it asks another server just as "Send a test" does, so the ten
// tries in a minute are for both together, and the one more is refused in the same words and asks
// nobody. The other organizations have their own.
func TestConnectingIsCountedWithTheTests(t *testing.T) { // ACT-AC15, ORG-AC30, ORG-AC28, E16
	t.Parallel()
	for what, isTest := range map[string]func(n int) bool{
		"connecting alone": func(int) bool { return false }, "after tests alone": func(int) bool { return true }, "in turn": func(n int) bool { return n%2 == 0 },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, tw := withTwenty(t)
			h.twentyOf(h.acme, "f1", h.ada, tw, func(c *crm) {
				c.connects(c.Key) // the first try
				c.disconnects()
				page, hook := c.page(), kindNamed(store.StepWebhook)
				test := func() answer {
					return plainly(c.v.lands(c.v.press(c.v.adds("f1", hook), sendATest, typing{hook.field: "https://crm.example.com/zz-hook"})))
				}
				// What no Twenty is asked about is no try.
				for range testsInAMinute {
					for _, a := range []answer{c.types(page, twentyOverHTTPS, ""), c.types(page, "crm.example.com", c.Key)} {
						if got := reasonAt(a); got == "" || strings.Contains(got, tooManyTests) {
							t.Fatalf("ACT-AC15 of what is not typed right the page says %q", got)
						}
					}
				}
				for n := range testsInAMinute - 1 {
					a := answer{}
					if isTest(n) {
						a = test()
					} else {
						c.Forget()
						if a = c.types(page, twentyOverHTTPS, fmt.Sprintf("zz-wrong.key-%d.typed", n)); len(c.Requests()) == 0 {
							t.Errorf("ACT-AC15 after %d tries Twenty is not asked about a key", n+1)
						}
					}
					if strings.Contains(mainOf(a).reads(), tooManyTests) {
						t.Fatalf("ORG-AC30 after %d tries the page says %.300q", n+1, mainOf(a).reads())
					}
				}
				c.Forget()
				a := c.types(page, twentyOverHTTPS, c.Key)
				if words := mainOf(a).reads(); !strings.Contains(words, tooManyTests) {
					t.Errorf("ORG-AC30 after ten tries one more to connect is answered %d, %.600q; want %q", a.status, words, tooManyTests)
				}
				if n := len(c.Requests()); n != 0 {
					t.Errorf("ORG-AC30 after ten tries Twenty was asked %d times, want none", n)
				}
				c.is("ORG-AC30", "after ten tries", "none")
				if f := a.buttonOf(connectIt); f == nil || f.values.Get(f.fields[addressOfTwenty]) != twentyOverHTTPS || f.values.Get(f.fields[keyOfTwenty]) != "" {
					t.Errorf("ACT-AC15 after it the page holds %+v; want the address as it was typed, and no key", f)
				}
				if words := mainOf(test()).reads(); !strings.Contains(words, tooManyTests) {
					t.Errorf("ORG-AC30 after ten tries a test is not refused: %.300q", words)
				}
				if a := h.twentyPageOf(h.box, h.ben, tw)(c.Key); strings.Contains(mainOf(a).reads(), tooManyTests) || !strings.Contains(mainOf(a).reads(), "Connected on") {
					t.Errorf("ORG-AC28 another organization can't connect: %.600s", mainOf(a).reads())
				}
				h.later(time.Minute)
				c.connects(c.Key)
				// With a connection that is lost the page asks for a new key, and is counted the same.
				if _, err := c.s.LoseConnection(store.StepTwenty, c.Key, noLongerTaken, h.now()); err != nil {
					t.Fatal(err)
				}
				lost := c.page()
				for n := range testsInAMinute - 1 {
					if a := c.types(lost, "", fmt.Sprintf("zz-other.key-%d.typed", n)); wrongAt(a) != keyOfTwenty || strings.Contains(mainOf(a).reads(), tooManyTests) {
						t.Fatalf("ACT-AC19 after %d tries to connect again a wrong key is told as %q at %q", n+1, reasonAt(a), wrongAt(a))
					}
				}
				c.Forget()
				if a := c.types(lost, "", c.Key); !strings.Contains(mainOf(a).reads(), tooManyTests) || len(c.Requests()) != 0 {
					t.Errorf("ORG-AC30 after ten tries to connect again the next asks Twenty %d times, and the page says %.600q", len(c.Requests()), mainOf(a).reads())
				}
				c.isLost("ORG-AC30", "after ten tries to connect again", c.Key)
			})
		})
	}
}
