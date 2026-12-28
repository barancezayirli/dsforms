package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/ownprocess"
)

// TestTheLogOfTheServiceHasNoNameOfAKey: somebody types it, and it can be an address. A key is named by its id
// alone as it is made, used and deleted, and also where the data refuses that.
func TestTheLogOfTheServiceHasNoNameOfAKey(t *testing.T) { // ORG-AC34, decided at the end of phase 3
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	h := theService(t, withApps)
	ada, mia := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	form := url.Values{"name": {vi}, "scopes": {"read"}, "reach": {"all"}}
	breaks := func(name, when string) func() {
		if _, err := h.main.DB().Exec("CREATE TRIGGER " + name + " BEFORE " + when + " ON api_tokens BEGIN SELECT RAISE(ABORT, 'zz-refused'); END"); err != nil {
			t.Fatal(err)
		}
		return func() {
			if _, err := h.main.DB().Exec("DROP TRIGGER " + name); err != nil {
				t.Fatal(err)
			}
		}
	}
	id := ""
	// step does one thing with the key, and fails where its lines have the name, or not one of what they are to have.
	step := func(what string, has func() string, does func()) {
		t.Helper()
		h.settled()
		said.Reset()
		does()
		h.settled()
		lines := said.String()
		if strings.Contains(strings.ToLower(lines), vi) || strings.Contains(lines, "vi.visitor") {
			t.Errorf("ORG-AC34 as a key is %s the log has its name: %s", what, lines)
		}
		if want := has(); !strings.Contains(lines, want) {
			t.Errorf("ORG-AC34 as a key is %s the log doesn't have %q: %s", what, want, lines)
		}
	}
	itsID := func() string { return id }
	refused := func() string { return "zz-refused" }

	step("made, and the data refuses it", refused, func() {
		mends := breaks("zz_made", "INSERT")
		must(t, mia.post(mia.root+"/admin/tokens", form), http.StatusInternalServerError)
		mends()
	})
	var raw string
	step("made", itsID, func() {
		a := must(t, mia.post(mia.root+"/admin/tokens", form), http.StatusSeeOther)
		raw = onlyToken(t, must(t, mia.get(a.to), http.StatusOK))
		id = value(t, h.main.DB(), "SELECT id FROM api_tokens WHERE name = ?", vi)
	})
	if id == "" || !strings.HasPrefix(raw, access.APITokenPrefix) {
		t.Fatal("no key was made, so this tests nothing")
	}
	step("used, and the data can't note it", itsID, func() {
		mends := breaks("zz_used", "UPDATE")
		h.sees(t, "with the key", raw, h.acme)
		h.settled()
		mends()
	})
	step("used", func() string { return "" }, func() { h.sees(t, "with the key", raw, h.acme) })
	at := ada.root + "/admin/tokens/" + id + "/delete"
	step("deleted, and the data refuses it", itsID, func() {
		mends := breaks("zz_gone", "DELETE")
		must(t, ada.post(at, nil), http.StatusSeeOther)
		mends()
		if n := value(t, h.main.DB(), "SELECT count(*) FROM api_tokens WHERE id = ?", id); n != "1" {
			t.Fatalf("of the key there is %s left, so nothing refused it", n)
		}
	})
	step("deleted by a colleague", itsID, func() { must(t, ada.post(at, nil), http.StatusSeeOther) })
	if n := value(t, h.main.DB(), "SELECT count(*) FROM api_tokens WHERE id = ?", id); n != "0" {
		t.Errorf("ORG-AC15 of the key that was deleted there is %s left", n)
	}
}

// TestTheLogOfAnInstallNamesAKey as before: its log is its owner's.
func TestTheLogOfAnInstallNamesAKey(t *testing.T) { // decided at the end of phase 3
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	r, s := oauthRouter(t, site, true)
	makesToken(t, admin(t, r), "Script")
	if id := value(t, s.DB(), "SELECT id FROM api_tokens"); !strings.Contains(said.String(), "tokens: created "+id+` ("Script", scopes `) {
		t.Errorf("an install says of a new key: %s", said)
	}
}
