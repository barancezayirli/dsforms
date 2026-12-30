package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
)

// A form or waitlist whose public address is another organization's now: it came back from a
// copy after somebody else was given the address. What it has stays, to be read, exported and
// deleted. Its address is shown nowhere: a snippet with it would send a site's visitors to
// somebody else.

const (
	formWithout     = "This form has no address any more. A new form gets a new one."
	waitlistWithout = "This waitlist has no address any more. A new waitlist gets a new one."
	cannotBeShown   = "can't be shown right now"
)

// losesAddress gives the address of a form or waitlist of Acme to Boxworks, which has one of
// that id too.
func (h *hosted) losesAddress(id string, waitlist bool) {
	h.t.Helper()
	res, err := h.main.DB().Exec("UPDATE addresses SET organization_id = ? WHERE id = ? AND organization_id = ?", h.box, id, h.acme)
	if err != nil {
		h.t.Fatal(err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		h.t.Fatalf("%d addresses %s were given away, %v", n, id, err)
	}
	h.in(h.box, func(s *store.Store) {
		if waitlist {
			err = s.CreateWaitlist(store.Waitlist{ID: id, Name: "Theirs"})
		} else {
			err = s.CreateForm(store.Form{ID: id, Name: "Theirs"})
		}
		if err != nil {
			h.t.Fatal(err)
		}
	})
}

// lostAddresses is Acme with a form and a waitlist that have lost their address, the two of its
// own that have things in them and two that are empty. Nothing else is lost.
func lostAddresses(t *testing.T) *hosted {
	h := theService(t, withAgents)
	h.addsForm(h.acme, store.Form{ID: "zz-bare-f", Name: "Bare"})
	h.addsWaitlist(h.acme, store.Waitlist{ID: "zz-bare-w", Name: "Bare list"})
	h.addsForm(h.acme, store.Form{ID: "zz-own-f", Name: "Still ours"})
	h.addsWaitlist(h.acme, store.Waitlist{ID: "zz-own-w", Name: "Still our list"})
	for id, waitlist := range map[string]bool{"zz-acme-f": false, "zz-bare-f": false, "zz-acme-w": true, "zz-bare-w": true} {
		h.losesAddress(id, waitlist)
	}
	return h
}

// givesAway is what of a lost address, or of a way to use it, is in a page.
func givesAway(body string) (found []string) {
	for _, one := range []string{"/f/zz-acme-f", "/w/zz-acme-w", "/f/zz-bare-f", "/w/zz-bare-w",
		"data-copy", "endpoint-url", "embed.js", "<iframe", "form-snippet", "wl-snippet", "Paste", "Get the snippet", "Get the form", "Put the form on your site",
		"address stops working", "stops accepting", cannotBeShown} {
		if strings.Contains(body, one) {
			found = append(found, one)
		}
	}
	return found
}

// TestAFormWithoutItsAddressSaysSo: on its page and in its settings, with messages and empty,
// and after a mistake in the settings, to everybody who may see it.
func TestAFormWithoutItsAddressSaysSo(t *testing.T) { // ORG-AC31, ORG-AC10
	t.Parallel()
	h := lostAddresses(t)
	for name, who := range map[string]access.User{"its owner": h.ada, "a member": h.mia} {
		v := h.as(who, h.acme)
		for page, says := range map[string]string{
			"/admin/forms/zz-acme-f": formWithout, "/admin/forms/zz-bare-f": formWithout, "/admin/forms/zz-acme-f/connect": formWithout, "/admin/forms/zz-acme-f/ready": formWithout,
			"/admin/waitlists/zz-acme-w": waitlistWithout, "/admin/waitlists/zz-bare-w": waitlistWithout, "/admin/waitlists/zz-acme-w/edit": waitlistWithout,
		} {
			a := v.get(v.root + page)
			if who == h.mia && a.status != http.StatusOK && (strings.HasSuffix(page, "/edit") || strings.HasSuffix(page, "/connect") || strings.HasSuffix(page, "/ready")) {
				continue // her role may not change it
			}
			must(t, a, http.StatusOK)
			if n := strings.Count(a.words, says); n != 1 {
				t.Errorf("ORG-AC31 %s, to %s: it says %d times %q", page, name, n, says)
			}
			if found := givesAway(a.body); len(found) > 0 {
				t.Errorf("ORG-AC31 %s, to %s: there is %q", page, name, found)
			}
		}
	}
	ada := h.as(h.ada, h.acme)
	for page, field := range map[string]url.Values{
		"/admin/forms/zz-acme-f/edit":     {"name": {""}},
		"/admin/waitlists/zz-acme-w/edit": {"name": {""}},
	} {
		a := ada.post(ada.root+page, field)
		says := "" // the section with the code says it, and this is another
		if strings.Contains(page, "waitlists") {
			says = waitlistWithout
		}
		if found := givesAway(a.body); a.status == http.StatusSeeOther || !strings.Contains(a.words, says) || len(found) > 0 {
			t.Errorf("ORG-AC31 %s with a mistake in it is answered %d, says it: %v, and there is %q", page, a.status, strings.Contains(a.words, says), found)
		}
	}
}

// TestALostAddressIsInNoList: neither on Home, nor in the lists or a search, and an agent is
// told that there is none. Those beside it keep theirs.
func TestALostAddressIsInNoList(t *testing.T) { // ORG-AC31, ORG-AC10
	t.Parallel()
	h := lostAddresses(t)
	ada := h.as(h.ada, h.acme)
	for _, page := range []string{"/admin", "/admin/forms", "/admin/waitlists", "/admin/search?q=zz-acme", "/admin/quarantine"} {
		a := must(t, ada.get(ada.root+page), http.StatusOK)
		if found := givesAway(a.body); len(found) > 0 {
			t.Errorf("ORG-AC31 %s has %q", page, found)
		}
	}
	lists := must(t, ada.get(ada.root+"/admin/waitlists"), http.StatusOK)
	if n := strings.Count(strings.ToLower(lists.words), "no address"); n != 2 || !strings.Contains(lists.body, "/w/zz-own-w") {
		t.Errorf("ORG-AC31 the waitlists say of %d that they have no address, want 2; the one that has its own shows it: %v", n, strings.Contains(lists.body, "/w/zz-own-w"))
	}

	said := h.asks(h.token(h.ada, h.acme), "list_forms", nil)
	if strings.Contains(said, "/f/zz-acme-f") || strings.Contains(said, "/f/zz-bare-f") || !strings.Contains(said, "/f/zz-own-f") {
		t.Errorf("ORG-AC31 an agent is told the address of others, or not that of ours: %s", said)
	}
	if n := strings.Count(said, "no address"); n < 2 {
		t.Errorf("ORG-AC31 an agent is told of %d forms that they have no address, want 2: %s", n, said)
	}
}

// TestAListAsksForItsAddressesOnce: not once for each form or waitlist on it.
func TestAListAsksForItsAddressesOnce(t *testing.T) { // ORG-AC31, ORG-AC30
	t.Parallel()
	h := theService(t, withAgents)
	ada, token := h.as(h.ada, h.acme), h.token(h.ada, h.acme)
	h.sendsNoMore(h.acme)
	main := dbfail.Watch(t, h.main.DB())
	asked := func() (page, agent int) {
		must(t, ada.get(ada.root+"/admin/waitlists"), http.StatusOK)
		h.asks(token, "list_forms", nil)
		h.settled()
		// What a request leaves to the background is over before the next one is counted.
		page = main.During(nil, func() { must(t, ada.get(ada.root+"/admin/waitlists"), http.StatusOK); h.settled() })
		return page, main.During(nil, func() { h.asks(token, "list_forms", nil); h.settled() })
	}
	page, agent := asked()
	for n := range 5 {
		h.addsForm(h.acme, store.Form{ID: fmt.Sprintf("zz-more-f%d", n), Name: "More"})
		h.addsWaitlist(h.acme, store.Waitlist{ID: fmt.Sprintf("zz-more-w%d", n), Name: "More"})
	}
	if manyPage, manyAgent := asked(); page < 2 || agent < 1 || manyPage != page || manyAgent != agent {
		t.Errorf("ORG-AC30 with five more the waitlists ask the main database %d times and an agent's list %d times, and before %d and %d", manyPage, manyAgent, page, agent)
	}
}

// TestWhatAFormWithoutItsAddressHasStays: it is read, exported and deleted, and the address
// goes on for those who have it.
func TestWhatAFormWithoutItsAddressHasStays(t *testing.T) { // ORG-AC31, ORG-AC10
	t.Parallel()
	h := lostAddresses(t)
	ada := h.as(h.ada, h.acme)
	for page, has := range map[string]string{
		"/admin/forms/zz-acme-f":                       "About zz-acme",
		"/admin/forms/zz-acme-f/submissions/zz-acme-1": "About zz-acme",
		"/admin/forms/zz-acme-f/export":                "About zz-acme",
		"/admin/waitlists/zz-acme-w":                   "p1@example.com",
		"/admin/waitlists/zz-acme-w/export":            "p1@example.com",
	} {
		if a := must(t, ada.get(ada.root+page), http.StatusOK); !strings.Contains(a.body, has) {
			t.Errorf("ORG-AC31 %s has not %q", page, has)
		}
	}
	must(t, ada.post(ada.root+"/admin/submissions/zz-acme-1/delete", nil), http.StatusFound)
	works := func(when string, n int) {
		t.Helper()
		for i, id := range []string{"zz-acme-f", "zz-bare-f"} {
			word := fmt.Sprintf("qx-%d-%d.", n, i)
			thanked(t, "ORG-AC31 "+when+", a visitor of "+id, writes(t, h, 10*n+i, "/f/"+id, chrome, "message="+word))
			if theirs, ours := h.has(h.box, "submissions", word), h.has(h.acme, "submissions", word); theirs != 1 || ours != 0 {
				t.Errorf("ORG-AC31 %s, the message to %s is %d times with whose address it is, and %d times with who lost it", when, id, theirs, ours)
			}
		}
	}
	works("before", 1)
	for _, page := range []string{"/admin/forms/zz-acme-f/delete", "/admin/waitlists/zz-acme-w/delete"} {
		must(t, ada.post(ada.root+page, nil), http.StatusFound)
	}
	works("after it was deleted", 2)
	must(t, ada.get(ada.root+"/admin/forms/zz-acme-f"), http.StatusNotFound)
	var theirs int
	if err := h.main.DB().QueryRow("SELECT count(*) FROM addresses WHERE id IN ('zz-acme-f', 'zz-acme-w') AND organization_id = ? AND gone = 0", h.box).Scan(&theirs); err != nil || theirs != 2 {
		t.Errorf("ORG-AC31 of the two addresses %d are left to who has them, %v", theirs, err)
	}
}

// TestAnAddressThatCanNotBeLookedUpIsNotGuessed: a page that is shown all the same says neither
// that a form has no address when it has one, nor an address that may be somebody else's. What
// can be read is shown, and that the address can't be.
func TestAnAddressThatCanNotBeLookedUpIsNotGuessed(t *testing.T) { // ORG-AC31, E3
	t.Parallel()
	for _, path := range []string{
		"/admin/forms/zz-own-f", "/admin/forms/zz-acme-f", "/admin/forms/zz-own-f/connect", "/admin/forms/zz-acme-f/connect", "/admin/forms/zz-own-f/ready", "/admin/forms/zz-acme-f/ready",
		"/admin/waitlists/zz-own-w", "/admin/waitlists/zz-acme-w", "/admin/waitlists/zz-own-w/edit", "/admin/waitlists/zz-acme-w/edit",
		"/admin/waitlists", "list_forms",
	} {
		t.Run(strings.ReplaceAll(strings.TrimPrefix(path, "/admin/"), "/", " "), func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) {
				return
			}
			h := lostAddresses(t)
			ada, token := h.as(h.ada, h.acme), h.token(h.ada, h.acme)
			h.sendsNoMore(h.acme)
			main := dbfail.Watch(t, h.main.DB())
			status := http.StatusOK
			var body, words string
			said := 0 // how often it is shown, and says that it can't say
			asked := main.Each(t, func() {
				defer h.settled() // while a note is being written, a page doesn't ask whether it needs one
				if path == "list_forms" {
					body = h.asks(token, path, nil)
					words, status = body, http.StatusOK
					return
				}
				a := ada.get(ada.root + path)
				body, words, status = a.body, a.words, a.status
			}, func(refused string) {
				where := "ORG-AC31 " + path + ", " + refused
				if strings.Contains(body, dbfail.Word) {
					t.Errorf("%s: it shows the database's own words", where)
				}
				if status != http.StatusOK {
					return
				}
				for _, one := range []string{"/f/zz-acme-f", "/w/zz-acme-w", "/f/zz-bare-f", "/w/zz-bare-w"} {
					if strings.Contains(body, one) {
						t.Errorf("%s: it shows %s, which is somebody else's", where, one)
					}
				}
				if strings.Contains(words, cannotBeShown) {
					said++
				}
				if strings.Contains(path, "zz-own") && strings.Contains(words, "no address") {
					t.Errorf("%s: it says that a form has no address, and it has one", where)
				}
			})
			if asked == 0 {
				t.Errorf("%s asks the main database nothing, so it can't know whose the address is", path)
			}
			if said == 0 {
				t.Errorf("ORG-AC31 %s never says that the address %s", path, cannotBeShown)
			}
		})
	}
}

// TestAnEmailOfAFormWithoutItsAddress has the message, and no address that is somebody else's.
func TestAnEmailOfAFormWithoutItsAddress(t *testing.T) { // ORG-AC31
	t.Parallel()
	h, box, _ := goesOut(t, 0)
	thanked(t, "a message", writes(t, h, 0, "/f/f1", chrome, "message=zz-waited."))
	h.settled()
	if n := emailed(box, ""); n != 0 {
		t.Fatalf("%d emails before there is room", n)
	}
	h.losesAddress("f1", false)
	h.allows(plan.Change{Messages: number(20)})
	h.behind.Round(context.Background())
	h.behind.SendMail(context.Background())
	h.settled()
	if n := emailed(box, "zz-waited."); n != 1 {
		t.Fatalf("ORG-AC31 its message is in %d emails, want 1", n)
	}
	if n := emailed(box, "/f/f1"); n != 0 {
		t.Errorf("ORG-AC31 the email has the address, which is somebody else's")
	}
}

// TestAnInstallKnowsNothingOfLostAddresses: its forms have their address, always, and its pages
// ask the database no more for it than they did: the counts are those of the pages without
// what a restore brought.
func TestAnInstallKnowsNothingOfLostAddresses(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "zz-f", "Quotes")
	aWaitlist(t, s, "zz-w", "Launch", 1)
	q := watchQueries(t, s)
	for page, want := range map[string]struct {
		queries int
		has     string
	}{
		"/admin/forms/zz-f":          {8, "/f/zz-f"}, // one fewer since: a page that has the whole inbox counts the unread itself (TAG-AC2)
		"/admin/forms/zz-f/edit":     {6, "/f/zz-f"},
		"/admin/waitlists/zz-w":      {7, "/w/zz-w"}, // one more since: how many left the list (ACT-AC42)
		"/admin/waitlists/zz-w/edit": {7, "/w/zz-w"}, // one more since: the forms that add to it, which the question before it is deleted names (ACT-R11)
		"/admin/waitlists":           {4, "/w/zz-w"},
	} {
		must(t, v.get(page), http.StatusOK) // the first time marks as seen
		var a answer
		if n := q.During(nil, func() { a = must(t, v.get(page), http.StatusOK) }); n != want.queries {
			t.Errorf("ORG-AC29 %s asks %d times, and asked %d", page, n, want.queries)
		}
		if !strings.Contains(a.body, want.has) || strings.Contains(a.words, "no address") {
			t.Errorf("ORG-AC29 %s has its address: %v; says that there is none: %v", page, strings.Contains(a.body, want.has), strings.Contains(a.words, "no address"))
		}
	}
}
