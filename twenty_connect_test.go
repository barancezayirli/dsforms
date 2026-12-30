package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// Connecting Twenty (T36 of phase 4; after-a-submit.md R5 and AC15, design §2, §6, E15, E16, E61;
// drawn as connect.twenty.off, on and lost).

// TestTwentyIsConnectedAsItIsDrawn: what is typed, and what stands there once it is connected.
func TestTwentyIsConnectedAsItIsDrawn(t *testing.T) { // ACT-AC15, connect.twenty.off, connect.twenty.on
	t.Parallel()
	c := newCRM(t)
	off := c.page()
	off.saysAll(t, "connect.twenty.off", "Connect Twenty", "Each person who writes becomes a contact, and is updated the next time.",
		"Change it if you run Twenty yourself.", "Settings, then Developers", "APIs & Webhooks")
	off.saysNone(t, "connect.twenty.off", "Settings, then APIs and webhooks", "Connected on", disconnectIt)
	f := off.buttonOf(connectIt)
	if f == nil || f.fields[addressOfTwenty] == "" || f.fields[keyOfTwenty] == "" {
		t.Fatalf("connect.twenty.off the page can't be filled in: %+v, %.600s", f, off.reads())
	}
	if got := f.values.Get(f.fields[addressOfTwenty]); got != cloudOfTwenty {
		t.Errorf("connect.twenty.off in the address stands %q, want that of Twenty's own cloud, %q", got, cloudOfTwenty)
	}
	for _, el := range off.elements {
		if el.name == "input" && el.attr("name") == f.fields[keyOfTwenty] && (el.attr("type") != "password" || el.attr("placeholder") != "Paste it here" || el.attr("autocomplete") != "new-password") {
			t.Errorf("connect.twenty.off the key is typed into %v; want one that hides it, says \"Paste it here\", and that no browser fills in (ORG-AC33: new-password, as \"off\" is not heeded)", el)
		}
	}

	c.connects(c.Key)
	if n := c.writesThere(); n != 0 {
		t.Errorf("ACT-AC15 connecting wrote %d times to Twenty, want none", n)
	}
	aForm(t, c.s, "f2", "Contact")
	aForm(t, c.s, "f3", "Newsletter")
	c.savesPeople("f1")
	c.savesPeople("f2")
	on := c.page()
	on.saysAll(t, "connect.twenty.on", "Connection", "Connected on "+time.Now().UTC().Format("January 2"), "Used by:", "Quote request", "Contact")
	mainOf(on).saysNone(t, "connect.twenty.on", "Newsletter", connectItAgain, noLongerTaken, "until")
	if on.buttonOf(disconnectIt) == nil || missedIn(on) != "" {
		t.Errorf("connect.twenty.on the page has the buttons %q, want Disconnect, and none for what was missed", buttonsOf(mainOf(on)))
	}
}

// TestTheAddressOfATwentyIsTakenAsItIsPasted, without what is around it, and one that is none is
// told at its field before anybody is asked.
func TestTheAddressOfATwentyIsTakenAsItIsPasted(t *testing.T) { // ACT-AC15
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		c := newCRM(t)
		for _, typed := range []string{"\t" + twentytest.Address + " \n", twentytest.Address + "/", twentytest.Address + "/settings/developers?tab=1#keys", "HTTP://CRM.example.com"} {
			c.types(c.page(), typed, c.Key)
			c.holds("ACT-AC15", "typed as "+typed, c.Key)
			c.disconnects()
		}
		c.Forget()
		for typed, says := range map[string]string{
			"crm.example.com":                        startHTTPS,
			"crm.example.com:3000":                   startHTTPS,
			"":                                       "",
			"   ":                                    "",
			"https://":                               "",
			"ftp://crm.example.com":                  "",
			"javascript:alert(1)//crm.example.com":   "",
			"http://zz-name:zz-word@crm.example.com": "",
			"http://crm.example.com\nX-Zz: 1/":       "",
			`http://"><script>zz</script>.example.com`: "",
		} {
			a := c.types(c.page(), typed, c.Key)
			if got := reasonAt(a); wrongAt(a) != addressOfTwenty || got == "" || !strings.Contains(got, says) {
				t.Errorf("ACT-AC15 of the address %q the page says %q at %q, want a reason with %q at the address", typed, got, wrongAt(a), says)
			}
			if strings.Contains(a.body, "<script>zz") {
				t.Errorf("ACT-AC15 the address %q becomes a part of the page", typed)
			}
			c.is("ACT-AC15", "typed as "+typed, "none")
		}
		if all := c.Requests(); len(all) != 0 {
			t.Errorf("ACT-AC15 for addresses that are none Twenty was asked %d times", len(all))
		}
	})
}

// notConnecting is each way in which connecting comes to nothing, with what the page then says.
var notConnecting = map[string]struct {
	key    func(*crm) string
	before func(twentytest.Request) http.HandlerFunc
	at     string // the field that is marked, or "" for either
	says   *regexp.Regexp
}{
	"a wrong key":         {key: func(*crm) string { return "zz-other.key.typed" }, at: keyOfTwenty},
	"no key":              {key: func(*crm) string { return "   " }, at: keyOfTwenty},
	"a key that ended":    {key: func(c *crm) string { k := c.KeyWithout(); c.EndKey(k); return k }, at: keyOfTwenty},
	"a key taken back":    {key: func(c *crm) string { k := c.KeyWithout(); c.WithdrawKey(k); return k }, at: keyOfTwenty},
	"people unseen":       {key: func(c *crm) string { return c.KeyWithout("see people") }, says: regexp.MustCompile(`\bPeople\b`)},
	"companies unseen":    {key: func(c *crm) string { return c.KeyWithout("see companies") }, says: regexp.MustCompile(`\bCompanies\b`)},
	"notes unseen":        {key: func(c *crm) string { return c.KeyWithout("see notes") }, says: regexp.MustCompile(`\bNotes\b`)},
	"their links unseen":  {key: func(c *crm) string { return c.KeyWithout("see noteTargets") }, says: regexp.MustCompile(`\bNote Targets\b`)},
	"two rights missing":  {key: func(c *crm) string { return c.KeyWithout("see people", "see notes") }, says: regexp.MustCompile(`\bPeople\b.*\bNotes\b`)},
	"the pages of Twenty": {before: func(twentytest.Request) http.HandlerFunc { return twentytest.ItsPage }, at: addressOfTwenty, says: regexp.MustCompile(regexp.QuoteMeta(cloudOfTwenty))},
	"another site": {before: func(twentytest.Request) http.HandlerFunc {
		return twentytest.Page(404, "text/html", "<h1>zz-shop</h1>")
	}, at: addressOfTwenty, says: regexp.MustCompile(regexp.QuoteMeta(cloudOfTwenty))},
	"no answer":            {before: func(twentytest.Request) http.HandlerFunc { return twentytest.Lost }, says: didNotAnswer},
	"an answer that hangs": {before: func(twentytest.Request) http.HandlerFunc { return twentytest.Never }, says: didNotAnswer},
	"it breaks half way": {before: func(r twentytest.Request) http.HandlerFunc {
		if r.Path == "/rest/notes" {
			return twentytest.Page(502, "text/html", "<h1>zz-proxy</h1>")
		}
		return nil
	}, says: didNotAnswer},
	"it is too old": {before: func(r twentytest.Request) http.HandlerFunc {
		if r.Path == "/client-config" {
			return twentytest.Page(200, "application/json; charset=utf-8", `{"appVersion":"v1.16.7","billing":{"isBillingEnabled":false}}`)
		}
		return nil
	}, says: regexp.MustCompile(`\b1\.16\.7\b.*\b1\.17\b|\b1\.17\b.*\b1\.16\.7\b`)},
}

var didNotAnswer = regexp.MustCompile(`(?i)\b(?:did not|didn’t|didn't|does not|no Twenty) answer`)

// TestAConnectionThatDoesNotComeAboutChangesNothing: none is saved, one from before stays, what
// was typed as the address stays in its field, and the key does not.
func TestAConnectionThatDoesNotComeAboutChangesNothing(t *testing.T) { // ACT-AC15, E15, E16, E61, AC3
	t.Parallel()
	for name, tt := range notConnecting {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				tw := twentytest.New(t)
				var goesWrong atomic.Bool // changed between requests, one of which may still wait for its answer
				tw.Before = func(r twentytest.Request) http.HandlerFunc {
					if goesWrong.Load() && tt.before != nil {
						return tt.before(r)
					}
					return nil
				}
				c := startCRM(t, tw, routerWith, serverDeps{})
				key := c.Key
				if tt.key != nil {
					key = tt.key(c)
				}
				is := func(where string, a answer) {
					t.Helper()
					words := mainOf(a).reads()
					if got := reasonAt(a); got == "" || tt.at != "" && wrongAt(a) != tt.at {
						t.Errorf("ACT-AC15 %s: the page says %q at %q, want a reason at %q: %.600s", where, got, wrongAt(a), tt.at, words)
					}
					if tt.says != nil && !tt.says.MatchString(words) {
						t.Errorf("ACT-AC15 %s: the page does not say why, %s: %.600s", where, tt.says, words)
					}
					if key := strings.TrimSpace(key); key != "" {
						showsNoPart(t, "ACT-AC15", where+", the page", a.body, key)
					}
					for _, theirs := range []string{"zz-proxy", "zz-shop"} {
						a.saysNone(t, "ACT-AC15", theirs)
					}
				}
				goesWrong.Store(true)
				a := c.types(c.page(), twentytest.Address, key)
				is("with none before", a)
				if f := a.buttonOf(connectIt); f == nil || f.values.Get(f.fields[addressOfTwenty]) != twentytest.Address || f.values.Get(f.fields[keyOfTwenty]) != "" {
					t.Errorf("ACT-AC15 after it the page holds %+v; want the address as it was typed, and no key", f)
				}
				c.is("ACT-AC15", "with none before", "none")

				// A colleague has connected it while the page stood open.
				page := c.page()
				goesWrong.Store(false)
				c.connects(c.Key)
				goesWrong.Store(true)
				is("with one before", c.types(page, twentytest.Address, key))
				c.holds("ACT-AC15", "with one before", c.Key)
				if n := c.writesThere(); n != 0 {
					t.Errorf("ACT-AC15 %d requests to Twenty asked for a change, want none", n)
				}
			})
		})
	}
}

// TestAKeyIsTakenWithTheBlanksAroundIt, as they come along when it is copied.
func TestAKeyIsTakenWithTheBlanksAroundIt(t *testing.T) { // ACT-AC15
	t.Parallel()
	c := newCRM(t)
	c.types(c.page(), twentytest.Address, " \t"+c.Key+"\r\n ")
	c.holds("ACT-AC15", "pasted with blanks", c.Key)
}

// TestBothVersionsOfTwentyAreConnected.
func TestBothVersionsOfTwentyAreConnected(t *testing.T) { // ACT-AC15, design §6
	t.Parallel()
	for name, version := range twentytest.Versions {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCRM(t, version)
			c.connects(c.Key)
		})
	}
}

// TestAMissingRightToWriteShowsAtTheFirstMessage: nothing says so before, so Twenty is connected,
// and stays so.
func TestAMissingRightToWriteShowsAtTheFirstMessage(t *testing.T) { // ACT-AC15, E16
	t.Parallel()
	for right, names := range map[string]string{"edit people": "People", "edit companies": "Companies", "edit notes": "Notes", "edit noteTargets": "Note Targets"} {
		t.Run(right, func(t *testing.T) {
			t.Parallel()
			c := newCRM(t)
			key := c.KeyWithout(right)
			c.connects(key)
			c.savesPeople("f1")
			id := c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "company=Acme", "message=Hello.")
			c.failed("ACT-AC15", id, "Edit", names)
			c.holds("ACT-AC15", "after a missing right", key)
			if at := c.page(); strings.Contains(at.reads(), noLongerTaken) {
				t.Errorf("E16 the page of Twenty says that the key is lost: %.600s", at.reads())
			}
		})
	}
}

// TestUntilWhenTheKeyHoldsIsSaid, where it says so itself. Only an answer of Twenty ends it.
func TestUntilWhenTheKeyHoldsIsSaid(t *testing.T) { // ACT-AC15
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		c := newCRM(t)
		until := time.Now().UTC().AddDate(0, 2, 0)
		key := c.aKeyThatHolds(until)
		c.connects(key)
		if page := mainOf(c.page()); !regexp.MustCompile(`(?i)\buntil ` + until.Format("January 2") + `\b`).MatchString(page.reads()) {
			t.Errorf("ACT-AC15 of a key that holds until %s the page says %.600s", until.Format("January 2"), page.reads())
		}
		c.savesPeople("f1")
		time.Sleep(65 * 24 * time.Hour) // Twenty takes it all the same: its clock is what counts
		c.v = admin(t, c.r)
		id := c.tried("f1", "name=Ada Lovelace", "email=ada@example.com")
		c.saved("ACT-AC15", id)
		c.page().saysNone(t, "ACT-AC15", noLongerTaken)
		c.holds("ACT-AC15", "past the day that its key names", key)
	})
}

// TestADayOfAnotherYearIsNamedWithItsYear: keys hold for ten years, and a connection stays for long.
func TestADayOfAnotherYearIsNamedWithItsYear(t *testing.T) { // ACT-AC15, connect.twenty.on
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		year := time.Now().UTC().Year() + 1
		time.Sleep(time.Until(time.Date(year, 6, 1, 10, 0, 0, 0, time.UTC)))
		c := newCRM(t)
		reads := func(until time.Time, says ...string) {
			t.Helper()
			if !until.IsZero() {
				c.connects(c.aKeyThatHolds(until))
			}
			words := mainOf(c.page()).reads()
			for _, one := range says {
				if !regexp.MustCompile(one).MatchString(words) {
					t.Errorf("ACT-AC15 in %s the page does not say %q: %.600s", time.Now().UTC().Format("January 2006"), one, words)
				}
			}
		}
		const noYear = `\b(?:[^,]|, *\D|$)`
		reads(time.Date(year, 8, 2, 10, 0, 0, 0, time.UTC), `Connected on June 1`+noYear, `until August 2`+noYear)
		c.disconnects()
		reads(time.Date(year+10, 6, 1, 10, 0, 0, 0, time.UTC), `Connected on June 1`+noYear, fmt.Sprintf(`until June 1, %d\b`, year+10))
		time.Sleep(time.Until(time.Date(year+1, 1, 10, 10, 0, 0, 0, time.UTC)))
		c.v = admin(t, c.r)
		reads(time.Time{}, fmt.Sprintf(`Connected on June 1, %d\b`, year), fmt.Sprintf(`until June 1, %d\b`, year+10))
	})
}

// TestAKeyThatSaysSomethingElseIsAKeyAllTheSame: what stands in it was written by whoever.
func TestAKeyThatSaysSomethingElseIsAKeyAllTheSame(t *testing.T) { // ACT-AC15
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		c := newCRM(t)
		for _, key := range []string{"zz-short", "a.b", "e30.e30.e30", "e30.eyJleHAiOiJ6eiJ9.x", "e30.eyJleHAiOi0xfQ.x", "e30.eyJleHAiOjFlOTl9.x", "e30.bnVsbA.x"} {
			c.AddKey(key)
			c.types(c.page(), twentytest.Address, key)
			c.holds("ACT-AC15", "with the key "+key, key)
			if page := mainOf(c.page()); strings.Contains(page.reads(), "until") {
				t.Errorf("ACT-AC15 of the key %q the page names a day: %.600s", key, page.reads())
			}
			c.disconnects()
		}
	})
}

// TestTheKeyIsNowhere: on no page of the whole app, in no address, and in no line of the log,
// whatever happens with it.
func TestTheKeyIsNowhere(t *testing.T) { // ACT-R5, ACT-AC15
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	log := ownprocess.LogOf(t)
	onAClockThatStands(t, func(t *testing.T) {
		c := newCRM(t).aConnected()
		c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello.")
		looks := func(where string) {
			t.Helper()
			opened := 0
			eachPage(t, c.v, func(path, from string, a answer) {
				opened++
				if path == "/admin/backups/export" {
					return // the whole data of an install, for whoever runs it (design §6)
				}
				showsNoPart(t, "ACT-R5", where+", "+path, a.path+a.to+a.body, c.Key)
			})
			if opened < 20 {
				t.Errorf("ACT-R5 %s: only %d pages were opened", where, opened)
			}
			if at := c.v.root + "/admin/twenty"; !slices.ContainsFunc(hrefs(c.opensPeople("f1"), "Change"), func(to string) bool { return strings.HasPrefix(to, at) }) {
				t.Errorf("form.action.twenty %s: \"Change\" does not lead to %s", where, at)
			}
		}
		looks("connected")
		c.EndKey(c.Key)
		c.tried("f1", "name=Grace Hopper", "email=grace@example.com", "message=Hello.")
		c.isLost("ACT-AC19", "after the key ended", c.Key)
		looks("lost")
		showsNoPart(t, "ACT-R5", "the log", log.String(), c.Key)
		if !strings.Contains(log.String(), "twenty") || strings.Contains(log.String(), "webhook") {
			t.Errorf("ACT-R5 the log calls the step to Twenty something else: %q", log.String())
		}
	})
}

// TestWhatIsPostedToThePageOfTwentyIsRead: a form that lacks a field, has one twice, or is huge,
// is told so, and is no error of the program.
func TestWhatIsPostedToThePageOfTwentyIsRead(t *testing.T) { // ACT-AC15
	t.Parallel()
	c := newCRM(t)
	page := c.page()
	path, whole := c.v.fills(page, connectIt, typing{addressOfTwenty: twentytest.Address, keyOfTwenty: c.Key})
	f := page.buttonOf(connectIt)
	address, key := f.fields[addressOfTwenty], f.fields[keyOfTwenty]
	for what, change := range map[string]func(url.Values){
		"no address": func(v url.Values) { v.Del(address) },
		"no key":     func(v url.Values) { v.Del(key) },
		"a long key": func(v url.Values) { v.Set(key, strings.Repeat("k", 1<<20)) },
		"a long address": func(v url.Values) {
			v.Set(address, "https://"+strings.Repeat("a.", 1<<19)+"example.com")
		},
		"signs in the key": func(v url.Values) { v.Set(key, "zz\x00\r\nX-Zz: 1") },
	} {
		sent := url.Values{}
		for name, all := range whole {
			sent[name] = slices.Clone(all)
		}
		change(sent)
		if a := c.v.lands(c.v.post(path, sent)); a.status >= 500 || reasonAt(a) == "" && a.status < 400 {
			t.Errorf("ACT-AC15 sent with %s it is answered %d, %q; want a reason", what, a.status, reasonAt(a))
		}
		c.is("ACT-AC15", "sent with "+what, "none")
	}
	if _, there, err := c.s.Connection(store.StepTwenty); there || err != nil {
		t.Error("ACT-AC15 it is connected", err)
	}
}

// TestAnInstallConnectsAsOftenAsItLikes: the limit on tries is one of the service.
func TestAnInstallConnectsAsOftenAsItLikes(t *testing.T) { // ORG-AC29, ACT-R23
	t.Parallel()
	c := newCRM(t)
	page := c.page()
	for n := range 2*testsInAMinute + 5 {
		if a := c.types(page, c.address, fmt.Sprintf("zz-wrong.key-%d.typed", n)); strings.Contains(mainOf(a).reads(), "Too many") || wrongAt(a) != keyOfTwenty {
			t.Fatalf("ORG-AC29 after %d wrong keys an install says %.300q at %q", n, mainOf(a).reads(), wrongAt(a))
		}
	}
	c.connects(c.Key)
}
