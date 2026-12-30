package handler

import (
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/oauth"
	"github.com/barancezayirli/formward/internal/store"
)

func TestConsentPageShowsWhoAndWhere(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)

	req := httptest.NewRequest("GET", oauth.PathAuthorize+"?"+authorizeQuery(clientID).Encode(), nil)
	req.AddCookie(e.cookie(t, "admin"))
	w := e.do(t, req)
	body := strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(w.Body.String(), "")), " ")

	for _, want := range []string{"Let Claude in?", "client.example.com", "acts as admin"} {
		if !strings.Contains(body, want) {
			t.Errorf("consent page does not show %q", want)
		}
	}
}

// The consent page starts at read, whatever the client asked for — the rule
// the token form follows. Clients routinely ask for every scope the server
// advertises, and pre-ticking the request made granting delete the path of
// least resistance. What was asked for is shown, so the operator ticks the
// rest deliberately.
func TestConsentStartsAtReadWhateverTheClientAsks(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)

	for _, asked := range []string{"read write delete", "write", ""} {
		q := authorizeQuery(clientID)
		q.Set("scope", asked)
		req := httptest.NewRequest("GET", oauth.PathAuthorize+"?"+q.Encode(), nil)
		req.AddCookie(e.cookie(t, "admin"))
		body := e.do(t, req).Body.String()

		for scope, want := range map[string]bool{"read": true, "write": false, "delete": false} {
			ticked := regexp.MustCompile(`name="scopes" value="` + scope + `"[^>]*checked`).MatchString(body)
			if ticked != want {
				t.Errorf("asked %q: scope %s ticked = %v, want %v", asked, scope, ticked, want)
			}
		}
		if asked == "read write delete" && !strings.Contains(body, "asked for Read, Write, Delete. Only") {
			t.Errorf("asked %q: the page does not say what the client asked for", asked)
		}
	}
}

func TestConsentRefusesATamperedForm(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	c := e.cookie(t, "admin")

	cases := []struct {
		name   string
		mutate func(url.Values)
	}{
		// Both registered, so only the signature can tell them apart.
		{"another registered redirect", func(f url.Values) { f.Set("redirect_uri", "https://client.example.com/other") }},
		{"swapped challenge", func(f url.Values) { f.Set("code_challenge", strings.Repeat("A", 43)) }},
		{"changed state", func(f url.Values) { f.Set("state", "other") }},
		{"no signature", func(f url.Values) { f.Del("consent") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			form := e.consentForm(t, c, authorizeQuery(clientID))
			form.Set("action", "approve")
			form["scopes"] = []string{"read"}
			tc.mutate(form)
			w := e.postConsent(t, c, form)
			if w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
				t.Errorf("status %d, Location %q; want 400 and no redirect", w.Code, w.Header().Get("Location"))
			}
			if !strings.Contains(w.Body.String(), "expired or was not issued to you") {
				t.Error("the page does not say why")
			}
			if n := e.codes(t); n != 0 {
				t.Errorf("a tampered form issued %d codes", n)
			}
		})
	}
}

// A consent page rendered for one operator cannot be submitted by another: the
// signature binds the user, so a page left open on a shared machine, or one
// fetched by somebody else, approves nothing.
func TestConsentIsBoundToTheOperatorItWasShownTo(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)

	form := e.consentForm(t, e.cookie(t, "admin"), authorizeQuery(clientID))
	form.Set("action", "approve")
	form["scopes"] = []string{"read"}
	w := e.postConsent(t, e.cookie(t, "someone"), form)
	if w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
		t.Errorf("status %d, Location %q", w.Code, w.Header().Get("Location"))
	}
	if n := e.codes(t); n != 0 {
		t.Errorf("another operator's post issued %d codes", n)
	}
}

func TestConsentDeny(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	c := e.cookie(t, "admin")

	form := e.consentForm(t, c, authorizeQuery(clientID))
	form.Set("action", "deny")
	loc := redirectTo(t, e.postConsent(t, c, form))
	q := loc.Query()
	if q.Get("error") != oauth.CodeAccessDenied || q.Get("state") != "st&ate" || q.Get("iss") != oauthBase || q.Get("code") != "" {
		t.Errorf("deny redirect = %s", loc)
	}
}

func TestConsentWithNothingChosenAsksAgain(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	c := e.cookie(t, "admin")

	form := e.consentForm(t, c, authorizeQuery(clientID))
	form.Set("action", "approve")
	w := e.postConsent(t, c, form)
	if w.Code != http.StatusOK || w.Header().Get("Location") != "" {
		t.Fatalf("status %d, Location %q; want the page again", w.Code, w.Header().Get("Location"))
	}
	if !strings.Contains(w.Body.String(), "Pick at least one thing it may do.") {
		t.Error("no message saying what is missing")
	}

	// The page that comes back is still a working, signed approval: tick
	// something and it goes through, state and all.
	again := url.Values{}
	for _, m := range hiddenField.FindAllStringSubmatch(w.Body.String(), -1) {
		again.Set(m[1], html.UnescapeString(m[2]))
	}
	again.Set("action", "approve")
	again["scopes"] = []string{"read"}
	loc := redirectTo(t, e.postConsent(t, c, again))
	if loc.Query().Get("code") == "" || loc.Query().Get("state") != "st&ate" {
		t.Errorf("approving the re-rendered page redirected to %s", loc)
	}
}

func TestConsentApproveIssuesACode(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	c := e.cookie(t, "admin")

	form := e.consentForm(t, c, authorizeQuery(clientID))
	form.Set("action", "approve")
	form["scopes"] = []string{"read"}
	loc := redirectTo(t, e.postConsent(t, c, form))
	q := loc.Query()
	if q.Get("code") == "" || q.Get("state") != "st&ate" || q.Get("iss") != oauthBase {
		t.Errorf("approve redirect = %s", loc)
	}
}

// A consent page left open past its lifetime approves nothing, through the
// real handler and clock, not just through the signer.
func TestAnExpiredConsentPageApprovesNothing(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	c := e.cookie(t, "admin")

	form := e.consentForm(t, c, authorizeQuery(clientID))
	*e.now = e.now.Add(oauth.ConsentTTL + time.Second)
	form.Set("action", "approve")
	form["scopes"] = []string{"read"}

	w := e.postConsent(t, c, form)
	if w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
		t.Errorf("status %d, Location %q; want 400 and no redirect", w.Code, w.Header().Get("Location"))
	}
	if n := e.codes(t); n != 0 {
		t.Errorf("an expired page issued %d codes", n)
	}
}

// The client is checked again on submit: it may have been evicted or pruned
// while the page sat open.
func TestConsentForAClientRemovedSinceThePageRendered(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	c := e.cookie(t, "admin")

	form := e.consentForm(t, c, authorizeQuery(clientID))
	if _, err := e.s.DB().Exec("DELETE FROM oauth_clients WHERE id = ?", clientID); err != nil {
		t.Fatal(err)
	}
	form.Set("action", "approve")
	form["scopes"] = []string{"read"}

	w := e.postConsent(t, c, form)
	if w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
		t.Errorf("status %d, Location %q; want 400 and no redirect", w.Code, w.Header().Get("Location"))
	}
	if n := e.codes(t); n != 0 {
		t.Errorf("a removed client was issued %d codes", n)
	}
}

// Consent can bound a client to particular forms, by the same rules as the
// token form — and the token issued holds exactly that bound.
func TestConsentBindsTheClientToTheFormsChosen(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		reach string
		forms []string
		want  []string
	}{
		{"listed forms", "listed", []string{"f1"}, []string{"f1"}},
		// A ticked form binds whatever the radio says, as on the token form.
		{"ticked form with the radio left at all", "all", []string{"f2"}, []string{"f2"}},
		{"all forms", "all", nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := setupOAuth(t)
			for _, f := range []store.Form{{ID: "f1", Name: "Contact", EmailTo: "a@b.com"}, {ID: "f2", Name: "Careers", EmailTo: "a@b.com"}} {
				if err := e.s.CreateForm(f); err != nil {
					t.Fatal(err)
				}
			}
			clientID := e.client(t)
			c := e.cookie(t, "admin")

			form := e.consentForm(t, c, authorizeQuery(clientID))
			form.Set("action", "approve")
			form["scopes"] = []string{"read"}
			form.Set("reach", tc.reach)
			form["form_ids"] = tc.forms
			code := redirectTo(t, e.postConsent(t, c, form)).Query().Get("code")

			_, body := e.token(t, codeExchange(clientID, code))
			tok, err := e.s.GetAPIToken(body["access_token"].(string))
			if err != nil {
				t.Fatalf("issued token does not verify: %v", err)
			}
			if !slices.Equal(tok.FormIDs, tc.want) {
				t.Errorf("token reaches %v, want %v", tok.FormIDs, tc.want)
			}
		})
	}
}

func TestConsentRefusesAnUnknownForm(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	c := e.cookie(t, "admin")

	form := e.consentForm(t, c, authorizeQuery(clientID))
	form.Set("action", "approve")
	form["scopes"] = []string{"read"}
	form.Set("reach", "listed")
	form["form_ids"] = []string{"no-such-form"}

	w := e.postConsent(t, c, form)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "form with id no-such-form") {
		t.Errorf("status %d; want the page again naming the form", w.Code)
	}
	if n := e.codes(t); n != 0 {
		t.Errorf("an unknown form still issued %d codes", n)
	}
}

func TestConsentSaysWhenFormsCannotBeLoaded(t *testing.T) {
	t.Parallel()
	e := setupOAuthWith(t, func(s *store.Store) OAuthStore { return failingStore{Store: s, listForms: errDatabase} })
	clientID := e.client(t)

	req := httptest.NewRequest("GET", oauth.PathAuthorize+"?"+authorizeQuery(clientID).Encode(), nil)
	req.AddCookie(e.cookie(t, "admin"))
	body := e.do(t, req).Body.String()
	if !strings.Contains(body, "could not be loaded") {
		t.Error("the page does not say the forms could not be loaded")
	}
	// The claim it must not make when it simply does not know.
	if strings.Contains(body, "No forms yet") {
		t.Error("the page claims there are no forms")
	}
}

// looking notes who looks at which app, in an organization whose plan has agents.
type looking struct {
	planned
	at     map[string]time.Time // until when, by the app and the person
	let    []string             // which they let go
	broken error
}

func (l *looking) LookedAt(clientID, userID string, until time.Time) error {
	l.at[clientID+" "+userID] = until
	return l.broken
}

func (l *looking) LetGo(clientID, userID string) error {
	l.let = append(l.let, clientID+" "+userID)
	return l.broken
}

// TestAnAppIsLookedAtAsLongAsItsPageCanBeAnswered, by whoever has it open, and no longer once
// they have answered no. An answer that can't be noted goes back to the app all the same.
func TestAnAppIsLookedAtAsLongAsItsPageCanBeAnswered(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	of := &looking{planned: planned{in: true}, at: map[string]time.Time{}}
	e := setupOAuthOf(t, func(s *store.Store) OAuthStore { return s }, of)
	who, err := e.s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	c := e.cookie(t, "admin")
	for _, broken := range []error{nil, errors.New("the disk is gone")} {
		client := e.client(t)
		before := time.Now()
		form := e.consentForm(t, c, authorizeQuery(client))
		until := of.at[client+" "+who.ID]
		if until.Before(before.Add(oauth.ConsentTTL)) || until.After(time.Now().Add(oauth.ConsentTTL)) || len(of.at) != 1 || len(of.let) != 0 {
			t.Fatalf("E16 of the app %s that %s looks at it is noted: %v, and let go is %q; want it for %s", client, who.ID, of.at, of.let, oauth.ConsentTTL)
		}
		form.Set("action", "deny")
		of.broken = broken
		w := e.postConsent(t, c, form)
		if to := w.Header().Get("Location"); w.Code != http.StatusFound || !strings.Contains(to, "error=access_denied") {
			t.Errorf("E16 with %v of noting it, no is answered %d, to %q", broken, w.Code, to)
		}
		if len(of.let) != 1 || of.let[0] != client+" "+who.ID {
			t.Errorf("E16 she has answered no, and let go is %q", of.let)
		}
		of.at, of.let, of.broken = map[string]time.Time{}, nil, nil
	}
}

// TestAnInstallsQuestionIsAsItWas: testdata/consent.html is the page of before there were
// organizations, without its head and its icons, and with a word for what is another at each
// question. The two permissions that came later stand after those of before, and change nothing else.
func TestAnInstallsQuestionIsAsItWas(t *testing.T) { // ORG-R18, TAG-AC6
	t.Parallel()
	e := setupOAuth(t)
	client := e.client(t)
	req := httptest.NewRequest("GET", oauth.PathAuthorize+"?"+authorizeQuery(client).Encode(), nil)
	req.AddCookie(e.cookie(t, "admin"))
	page := e.do(t, req).Body.String()
	from, to := strings.Index(page, "<main"), strings.Index(page, "</main>")
	if from < 0 || to < from {
		t.Fatalf("ORG-R18 the page has no main part: %.300s", page)
	}
	got := strings.ReplaceAll(page[from:to], client, "THE-APP")
	got = regexp.MustCompile(`name="consent" value="[^"]+"`).ReplaceAllString(got, `name="consent" value="SIGNED"`)
	later := regexp.MustCompile(`(?s)\n    <label class="field-pick">\n      <input type="checkbox" name="scopes" value="(?:tag|setup)" *\n[^>]*>.*?</label>\n    `)
	if n := len(later.FindAllString(got, -1)); n != 2 {
		t.Errorf("TAG-AC6 the page has %d of the two permissions that came later, each unticked, want both", n)
	}
	got = later.ReplaceAllString(got, "")
	want, err := os.ReadFile("testdata/consent.html")
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("ORG-R18 the page of an install is not as it was, which is testdata/consent.html:\n%s", got)
	}
}
