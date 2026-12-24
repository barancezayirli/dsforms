package hosted

// A button pressed twice, from inside the package. What it promises is tested in a whole
// program, in hosted_pressed_twice_test.go.

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// leads sends what a button sends with the cookies the browser has, which stay as they are,
// as for a second press before the first was answered, and fails unless it leads there. To
// "" is to nowhere, with a page that says why.
func (x *tabs) leads(what, path string, form url.Values, to string) {
	x.t.Helper()
	w := x.sends("203.0.113.1", "POST", path, form)
	if got := w.Header().Get("Location"); got != to {
		x.t.Errorf("M6 %s leads to %q (%d), want %q", what, got, w.Code, to)
	}
	if to == "" && w.Code != http.StatusOK {
		x.t.Errorf("M6 %s is answered %d, want a page: %.200q", what, w.Code, w.Body.String())
	}
}

// pressedOn is a page's button with what somebody types.
func (x *tabs) pressedOn(page, button string, typed url.Values) (path string, form url.Values) {
	x.t.Helper()
	path, form = x.form(page, button)
	for name, values := range typed {
		form[name] = values
	}
	return path, form
}

const signInFirst = "/admin/login"

func TestAButtonOfAnInviteLeadsOnTwice(t *testing.T) { // M6, ORG-AC11
	t.Parallel()
	t.Run("Join", func(t *testing.T) {
		t.Parallel()
		x := newTabs(t)
		jon := x.account("jon@people.example")
		x.become(jon)
		path, form := x.pressedOn(x.sees(x.link(x.id, "jon@people.example")), "Join", nil)
		home := "/o/" + x.id + "/admin"
		x.leads("the first press", path, form, home)
		x.leads("the second", path, form, home)
		x.leads("the other button after it", path, url.Values{"do": {"no"}, "id": form["id"]}, "")
		x.must(x.main.RemoveMember(x.id, jon.ID, x.ada.ID))
		x.leads("a press once he is out", path, form, "")
	})
	t.Run("No, thanks", func(t *testing.T) {
		t.Parallel()
		x := newTabs(t)
		x.become(x.account("jon@people.example"))
		path, form := x.pressedOn(x.sees(x.link(x.id, "jon@people.example")), "No, thanks", nil)
		x.leads("the first press", path, form, "/admin")
		x.leads("the second", path, form, "/admin")
	})
	t.Run("Create account and join", func(t *testing.T) {
		t.Parallel()
		x := newTabs(t)
		x.jar = map[string]string{}
		path, form := x.pressedOn(x.sees(x.link(x.id, "ivy@people.example")), "Create account and join", filledIn())
		with := func(typed string) url.Values {
			return url.Values{"do": form["do"], "id": form["id"], "terms": form["terms"], "password": {typed}}
		}
		home := "/o/" + x.id + "/admin"
		x.leads("the first press", path, form, home)
		x.leads("the second, from a browser that is signed in as nobody yet", path, form, home)
		x.leads("with another password", path, with("another long passphrase"), signInFirst)
		x.leads("with none", path, with(""), signInFirst)
		x.main.says = errors.New("the database can't be read")
		if w := x.sends("203.0.113.1", "POST", path, form); w.Code != http.StatusInternalServerError {
			t.Errorf("E15 with a password that can't be compared it answers %d to %q", w.Code, w.Header().Get("Location"))
		}
		x.main.says = nil
		for range 5 {
			x.sends("203.0.113.1", "POST", path, with("another long passphrase"))
		}
		x.leads("with the right one after five wrong", path, form, signInFirst)
		x.later(time.Hour)
		if code, _ := x.ask("POST", path, form); code != http.StatusOK || x.signedInNow() {
			t.Errorf("M6 an hour later it answers %d, and somebody is signed in: %v", code, x.signedInNow())
		}
	})
	t.Run("and then signed in", func(t *testing.T) {
		t.Parallel()
		x := newTabs(t)
		x.jar = map[string]string{}
		path, form := x.pressedOn(x.sees(x.link(x.id, "ivy@people.example")), "Create account and join", filledIn())
		home := "/o/" + x.id + "/admin"
		ivys := x.sends("203.0.113.1", "POST", path, form)
		for _, c := range ivys.Result().Cookies() {
			x.jar[c.Name] = c.Value
		}
		x.leads("a press once the first answer is there", path, form, home)
		x.become(x.ben)
		x.leads("a press by somebody else who is signed in", path, form, "")
	})
}

func TestTheSameNameAgainMakesOne(t *testing.T) { // M6, ORG-AC35
	t.Parallel()
	x := newTabs(t)
	x.become(x.account("jon@people.example"))
	name := url.Values{"name": {"Twice"}}
	at := x.at("/organizations/new")
	first := x.sends("203.0.113.1", "POST", at, name).Header().Get("Location")
	if !strings.HasPrefix(first, "/o/") {
		t.Fatalf("M6 naming one leads to %q", first)
	}
	x.leads("the same name again", at, name, first)
	x.later(namedAgain + time.Second)
	x.leads("the same name later", at, name, "")
}
