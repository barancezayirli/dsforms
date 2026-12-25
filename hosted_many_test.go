package main

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

// How many connected apps and tokens somebody has in one organization (T11 of phase 2). That
// the number holds when several come at once is in internal/access/shared_many_test.go.

const (
	manyApps   = "You have 50 connected apps here. Disconnect one first."
	manyTokens = "You have 100 tokens here. Revoke one first."
)

// connects gives somebody so many connected apps in an organization.
func (h *hosted) connects(who access.User, id string, n int) {
	h.t.Helper()
	const numbers = " WITH RECURSIVE n(value) AS (SELECT 1 UNION ALL SELECT value + 1 FROM n WHERE value < ?) SELECT "
	if _, err := h.main.DB().Exec("INSERT INTO oauth_clients (id, name, redirect_uris)"+numbers+"'robot-' || value, 'Robot', ? FROM n", n, callback); err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.main.DB().Exec("INSERT INTO oauth_grants (id, client_id, user_id, organization_id, redirect_uri, scopes)"+numbers+"'grant-' || value, 'robot-' || value, ?, ?, ?, 'read' FROM n",
		n, who.ID, id, callback); err != nil {
		h.t.Fatal(err)
	}
}

// TestSomebodyWithManyConnectedAppsIsToldToEndOne, on the page of approving, before anything is
// allowed; and an app that is connected already takes its own place.
func TestSomebodyWithManyConnectedAppsIsToldToEndOne(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	onAHeldClock(t, func(t *testing.T) {
		h := theService(t, withApps)
		if err := h.main.SetLastUsed(h.acme, h.mia.ID); err != nil {
			t.Fatal(err)
		}
		mia := h.as(h.mia, h.acme)
		first, has := h.connected(h.mia, h.acme)
		h.connects(h.mia, h.acme, 48)
		next, late := h.app("Next"), h.app("Late")
		from := mia.askedBy(next) // the page of before
		from.saysNone(t, "E16", "Disconnect one first")
		if from.buttonOf("Allow") == nil {
			t.Fatal("E16 with 49 connected apps she can allow no more")
		}
		code, half := late.lets(mia, h.acme), h.app("Half connected")
		second := half.lets(mia, h.acme)
		h.sees(t, "the fiftieth", late.fetches(code).Access, h.acme)

		before := h.granted()
		page := mia.askedBy(next)
		page.saysAll(t, "E16", manyApps)
		if page.buttonOf("Allow") != nil || page.buttonOf("Don't allow") == nil || len(scopesOn(page)) > 0 {
			t.Errorf("E16 with 50 connected apps the page has the buttons %q and the rights %q", buttonsOf(page), scopesOn(page))
		}
		if c := page.organizations(t); c.chosen != "Acme zz-acme" || len(c.names) != 2 {
			t.Errorf("E16 she can choose %q, and %q is chosen", c.names, c.chosen)
		}
		got := mia.answers(from, "Allow", nil)
		if got.to != "" || got.status >= 500 || h.granted() != before {
			t.Errorf("E16 with 50 connected apps one more is let in: %d, to %q", got.status, got.to)
		}
		got.saysAll(t, "E16", manyApps)
		// One that she allowed before that, and that comes for its access now.
		if p := half.fetches(second); p.status < 400 || p.status >= 500 || p.Access != "" {
			t.Errorf("E16 with 50 connected apps an app that comes with a code is answered %d %q", p.status, p.said)
		}

		// The same one again, another organization, and another person.
		h.sees(t, "allowed once more", first.in(h.mia, h.acme).Access, h.acme)
		h.ended(t, "allowed once more", has.Access)
		h.sees(t, "in her other organization", next.fetches(codeOf(t, mia.answers(mia.shows(page, "Boxworks zz-box"), "Allow", nil))).Access, h.box)
		h.connected(h.ada, h.acme)
		mia.askedBy(next).saysAll(t, "E16", manyApps)

		list := must(t, mia.get(mia.root+"/admin/tokens"), http.StatusOK)
		said(t, mia, press(t, mia, list, wholeMain, "Disconnect Late"))
		again := mia.askedBy(next)
		again.saysNone(t, "E16", "Disconnect one first")
		h.sees(t, "once one is disconnected", next.fetches(codeOf(t, mia.answers(again, "Allow", nil))).Access, h.acme)
	})
}

// TestSomebodyWithManyTokensIsToldToEndOne, where the next one would be made.
func TestSomebodyWithManyTokensIsToldToEndOne(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	h := theService(t, withApps)
	ada := h.as(h.ada, h.acme)
	at := ada.root + "/admin/tokens"
	form := filled(t, must(t, ada.get(at+"/new"), http.StatusOK), at)
	form.Set("name", "One more")
	h.token(h.mia, h.acme) // which ada sees too
	h.tokenNamed(h.ada, h.acme, "Oldest")
	if _, err := h.main.DB().Exec("INSERT INTO api_tokens (id, user_id, organization_id, name, token_hash, scopes) WITH RECURSIVE n(value) AS (SELECT 1 UNION ALL SELECT value + 1 FROM n WHERE value < 98) "+
		"SELECT 'laptop-' || value, ?, ?, 'Laptop', 'hash-' || value, 'read' FROM n", h.ada.ID, h.acme); err != nil {
		t.Fatal(err)
	}
	makes := func() answer { return ada.lands(ada.post(at, form)) }
	mine := func() string {
		return value(t, h.main.DB(), "SELECT count(*) FROM api_tokens WHERE user_id = ? AND organization_id = ? AND grant_id = ''", h.ada.ID, h.acme)
	}
	makes().saysNone(t, "E16", "Revoke one first")
	if n := mine(); n != "100" {
		t.Fatalf("E16 the hundredth token is made, and she has %s", n)
	}
	page := makes()
	page.saysAll(t, "E16", manyTokens)
	if n := mine(); page.status >= 500 || n != "100" || aToken.MatchString(page.body) {
		t.Errorf("E16 she has 100 tokens, one more is answered %d, and she has %s", page.status, n)
	}
	list := must(t, ada.get(at), http.StatusOK)
	said(t, ada, press(t, ada, list, wholeMain, "Revoke Oldest"))
	makes().saysNone(t, "E16", "Revoke one first")
	if n := mine(); n != "100" {
		t.Errorf("E16 one is revoked and another made, and she has %s", n)
	}
}

// TestAnInstallHasNoNumberForSomebodysApps: whoever has many lets in one more.
func TestAnInstallHasNoNumberForSomebodysApps(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v, who := admin(t, r), theAdmin(t, s)
	for n := range 51 {
		connectsAs(t, s.Accounts, who.ID, fmt.Sprint("robot-", n))
	}
	page := must(t, v.get(askForAccess(t, v)), http.StatusOK)
	page.saysNone(t, "ORG-R18", "Disconnect one first")
	if page.buttonOf("Allow") == nil {
		t.Error("ORG-R18 with 51 connected apps the admin of an install can allow no more")
	}
}
