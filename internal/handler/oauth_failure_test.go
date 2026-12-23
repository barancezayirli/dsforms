package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/oauth"
	"github.com/barancezayirli/formward/internal/store"
)

// newConnecting is the way an app is connected, on a data file, with its owner
// signed in already.
func newConnecting(t *testing.T) (*inside, oauthEnv) {
	t.Helper()
	in := newInside(t)
	h := &OAuthHandler{Base: in.forms.Base, Store: in.s, Consent: oauth.NewConsentSigner(testSecretKey, time.Now)}
	h.BaseURL = oauthBase
	as := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), in.me)))
		})
	}
	h.Mount(in.r, as, func(next http.Handler) http.Handler { return next })
	return in, oauthEnv{s: in.s, r: in.r}
}

// An app that connects while the data can't be read is told to try again, never
// that it was refused: refused, it throws away what still works. What it holds
// works afterwards, and nothing was given out meanwhile.
func TestAnAppIsToldToTryAgainWhicheverQueryFails(t *testing.T) { // T15-AC2
	t.Parallel()
	in, e := newConnecting(t)
	form := func(path string, sent url.Values) func() answered {
		return func() answered { return in.post(path, sent) }
	}
	tried := func(a answered) string { // what the app reads
		var said map[string]any
		if json.Unmarshal([]byte(a.body), &said) != nil {
			return ""
		}
		_, some := said["access_token"]
		word, _ := said["error"].(string)
		if _, id := said["client_id"]; id || some {
			word += " and something of use"
		}
		return word
	}

	client := e.client(t)
	code := e.approve(t, client)
	code2 := e.approve(t, client)
	_, pair := e.token(t, codeExchange(client, code2))
	refresh := url.Values{"grant_type": {"refresh_token"}, "client_id": {client}, "refresh_token": {pair["refresh_token"].(string)}}

	kept := dbfail.Keep(t, in.s.DB())
	q := dbfail.Watch(t, in.s.DB())
	registration := `{"client_name":"Another","redirect_uris":["` + oauthRedirect + `"]}`
	for name, ask := range map[string]func() answered{
		"registering": func() answered {
			return in.do(httptest.NewRequest("POST", oauth.PathRegister, strings.NewReader(registration)))
		},
		"a code for a token":         form(oauth.PathToken, codeExchange(client, code)),
		"a refresh token":            form(oauth.PathToken, refresh),
		"a code for the second time": form(oauth.PathToken, codeExchange(client, code2)),
	} {
		var a answered
		q.Each(t, func() { a = ask() }, func(refused string) {
			// Making room for another app may fail without harm, and then it is registered.
			if a.code != 500 || tried(a) != oauth.CodeServerError || strings.Contains(a.body, dbfail.Word) {
				t.Errorf("T15-AC2 %s, %s: %d %s, want 500 and %s alone", name, refused, a.code, a.body, oauth.CodeServerError)
			}
			q.Unwatched(func() {
				if changed := kept.Changed(); changed != "" {
					t.Errorf("T15-AC2 %s, %s: the app is told that it failed, but this changed:\n%s", name, refused, changed)
				}
			})
		})
		// Each has just done it once with every query answered.
		if want := map[bool]int{true: 400, false: 200}[name == "a code for the second time"]; a.code/100 != want/100 {
			t.Errorf("T15-AC2 %s, after the failures: %d %s", name, a.code, a.body)
		}
		q.Unwatched(kept.Back)
	}
}

// The owner who approves an app is told so too, on a page or, when the app is
// known by then, through the app. No code is given out.
func TestAnApprovalThatFailsConnectsNothing(t *testing.T) { // T15-AC2
	t.Parallel()
	in, e := newConnecting(t)
	client := e.client(t)
	if err := in.s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	asked := authorizeQuery(client)
	approved := e.consentForm(t, &http.Cookie{Name: "none", Value: "x"}, asked)
	approved.Set("action", "approve")
	approved["scopes"], approved["reach"], approved["form_ids"] = []string{"read"}, []string{"listed"}, []string{"f1"}

	kept := dbfail.Keep(t, in.s.DB())
	q := dbfail.Watch(t, in.s.DB())
	var a answered
	page := in.get(oauth.PathAuthorize + "?" + asked.Encode())
	q.Each(t, func() { a = in.get(oauth.PathAuthorize + "?" + asked.Encode()) }, func(refused string) {
		if a.words == page.words || a.code/100 == 3 || strings.Contains(a.body, dbfail.Word) {
			t.Errorf("T15-AC2 the page of the app, %s: %d, and nothing says that something is missing: %s", refused, a.code, a.words)
		}
	})
	q.Each(t, func() { a = in.post(oauth.PathAuthorize, approved) }, func(refused string) {
		to, err := url.Parse(a.to)
		if err != nil {
			t.Fatal(err)
		}
		said := to.Query()
		switch {
		case a.code == 302:
			if said.Get("error") != oauth.CodeServerError || said.Get("state") != "st&ate" || said.Get("code") != "" || !strings.HasPrefix(a.to, oauthRedirect) {
				t.Errorf("T15-AC2 approving, %s: the app is told %v, want %s with its state", refused, said, oauth.CodeServerError)
			}
		case a.code != 500 && !strings.Contains(a.words, "could not be read"):
			t.Errorf("T15-AC2 approving, %s: %d, and the owner is not told: %s", refused, a.code, a.words)
		}
		if strings.Contains(a.body+a.to, dbfail.Word) {
			t.Errorf("T15-AC2 approving, %s: the database's own words are shown", refused)
		}
		q.Unwatched(func() {
			if changed := kept.Changed(); changed != "" {
				t.Errorf("T15-AC2 approving, %s: this changed:\n%s", refused, changed)
			}
		})
	})
	if to, _ := url.Parse(a.to); a.code != 302 || to.Query().Get("code") == "" {
		t.Errorf("T15-AC2 with every query answered: %d to %q, want a code", a.code, a.to)
	}
}

// A request that is no form is refused, by the endpoint of the apps as an error
// they know and by the owner's page in words, and neither says whose app it is.
func TestWhatIsNoFormConnectsNothing(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newConnecting(t)
	broken := func(path string) answered {
		r := httptest.NewRequest("POST", path, strings.NewReader("client_id=%zz"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return in.do(r)
	}
	if a := broken(oauth.PathToken); a.code != 400 || !strings.Contains(a.body, `"`+oauth.CodeInvalidRequest+`"`) {
		t.Errorf("T15-AC2 the endpoint of the apps: %d %s, want 400 %s", a.code, a.body, oauth.CodeInvalidRequest)
	}
	if a := broken(oauth.PathAuthorize); a.code != 400 || !strings.Contains(a.words, "could not be read") {
		t.Errorf("T15-AC2 the owner's page: %d %s, want 400 in words", a.code, a.words)
	}
}
