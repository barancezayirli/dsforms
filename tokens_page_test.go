package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// Tokens and connected apps, and letting an app in (T13).

const (
	newToken   = "/admin/tokens/new"
	addToken   = "/admin/tokens"
	nothingMay = "Pick at least one thing it may do."
	noFormMay  = "Choose at least one form, or allow every form."
	noList     = "The list of forms could not be loaded, so access cannot be limited to particular forms right now. Reload to try again."
)

// aToken is the pattern of a token's value.
var aToken = regexp.MustCompile(access.APITokenPrefix + `[A-Za-z0-9_-]{16,}`)

// theAdmin is the first person of the install.
func theAdmin(t *testing.T, s *store.Store) access.User {
	t.Helper()
	u, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// tokensOf are the tokens of the first person: the name, what each may, and its forms.
func tokensOf(t *testing.T, s *store.Store) (out []string) {
	t.Helper()
	all, err := s.ListAPITokens(theAdmin(t, s).ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range all {
		out = append(out, fmt.Sprintf("%s: %s, %s", one.Name, strings.Join(one.Scopes, "+"), strings.Join(one.FormIDs, "+")))
	}
	return out
}

// anApp connects the app "Assistant", as a person who lets it in does.
func anApp(t *testing.T, v *visitor) {
	t.Helper()
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	asks := strings.Replace(askForAccess(t, v), strings.Repeat("a", 43), base64.RawURLEncoding.EncodeToString(sum[:]), 1)
	form := filled(t, must(t, v.get(asks), 200), "/oauth/authorize")
	form.Set("action", "approve")
	a := must(t, v.post("/oauth/authorize", form), 302)
	to, err := url.Parse(a.to)
	if err != nil || to.Query().Get("code") == "" {
		t.Fatalf("the app was not let in: %q (%v)", a.to, err)
	}
	// The app turns its code into a token, and is connected then.
	req := httptest.NewRequest("POST", site+"/oauth/token", strings.NewReader(url.Values{"grant_type": {"authorization_code"}, "code": {to.Query().Get("code")},
		"client_id": {form.Get("client_id")}, "redirect_uri": {form.Get("redirect_uri")}, "code_verifier": {verifier}, "resource": {form.Get("resource")}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if got := v.send(req); got.status != 200 {
		t.Fatalf("the app got no token: %d %s", got.status, got.body)
	}
}

// onlyToken is the one box of the page that has a token in it.
func onlyToken(t *testing.T, a answer) string {
	t.Helper()
	for _, box := range regexp.MustCompile(`(?s)<pre\b[^>]*>(.*?)</pre>`).FindAllStringSubmatch(a.body, -1) {
		if text := strings.TrimSpace(box[1]); aToken.FindString(text) == text && text != "" {
			return text
		}
	}
	t.Fatalf("GRD-AC28 the page shows no token to copy: %.400q", mainOf(a).words)
	return ""
}

func TestTheTokensSayWhatEachMayDoAndUntilWhen(t *testing.T) { // GRD-AC28, settings.tokens, none and filled
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	none := must(t, v.get(addToken), 200)
	if !strings.Contains(none.words, "No agent has access") || !strings.Contains(none.words, "/mcp") || !slices.Contains(hrefs(none, "New token"), newToken) {
		t.Errorf("GRD-AC28 without a token the page is %q", mainOf(none).words)
	}
	aForm(t, s, "f1", "Quote request")
	me := theAdmin(t, s)
	for name, token := range map[string]struct {
		forms  []string
		scopes []string
		lasts  time.Duration
	}{"Morning summary": {nil, []string{"read"}, 0}, "Message sorter": {[]string{"f1"}, []string{"read", "write"}, 48 * time.Hour}, "Old laptop": {nil, []string{"read"}, time.Hour}} {
		if _, _, err := s.CreateAPIToken(me.ID, name, token.scopes, token.forms, token.lasts); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DB().Exec("UPDATE api_tokens SET expires_at = '2020-01-01 00:00:00' WHERE name = 'Old laptop'"); err != nil {
		t.Fatal(err)
	}
	anApp(t, v)
	a := must(t, v.get(addToken), 200)
	ends := time.Now().Add(48 * time.Hour)
	until := "(?:" + ends.UTC().Format("Jan 2, 2006") + "|" + ends.Local().Format("Jan 2, 2006") + ")"
	for name, want := range map[string]string{
		"Morning summary": `(?i)^Morning summary read All(?: forms)? Never No end\b`,
		"Message sorter":  `(?i)^Message sorter read, write Quote request Never ` + until,
		"Old laptop":      `(?i)^Old laptop read All(?: forms)? Never (?:.* )?ended\b`,
		"Assistant":       `(?i)^Assistant 127\.0\.0\.1:9 read All(?: forms)? `,
	} {
		row := rowWith(t, a, name)
		if !regexp.MustCompile(want).MatchString(row.words) {
			t.Errorf("GRD-AC28 the row of %s says %q, want %s", name, row.words, want)
		}
		action, button := "", "Revoke "+name
		for _, el := range row.elements {
			if el.name == "form" {
				action = el.attr("action")
			}
		}
		if name == "Assistant" {
			button = "Disconnect Assistant"
		}
		if b := buttonsOf(row); len(b) != 1 || b[0] != button {
			t.Errorf("GRD-AC28 the button in the row of %s is called %q, want %q", name, b, button)
		}
		if title, text := questionBefore(row, action); title != button+"?" || !strings.Contains(text, "stops working") {
			t.Errorf("GRD-AC28 before %s goes it is asked %q, %q", name, title, text)
		}
		if after := must(t, said(t, v, v.post(action, nil)), 200); strings.Contains(mainOf(after).words, name) || strings.Contains(after.body, "notice-error") {
			t.Errorf("GRD-AC28 %s is still there: %q", name, mainOf(after).words)
		}
		// Again, by another window: gone is no failure.
		if again := must(t, said(t, v, v.post(action, nil)), 200); strings.Contains(again.body, "notice-error") || !strings.Contains(again.words, "already") {
			t.Errorf("GRD-AC28 %s, taken away twice, says %.200q", name, mainOf(again).words)
		}
	}
}

// rowWith is the row of a list that begins with a name.
func rowWith(t *testing.T, a answer, name string) answer {
	t.Helper()
	for _, row := range regexp.MustCompile(`(?s)<tr\b.*?</tr>`).FindAllString(a.body, -1) {
		if one := piece(a, "the row of "+name, row); strings.HasPrefix(one.words, name) {
			return one
		}
	}
	t.Fatalf("%s has no row of %q: %q", a.path, name, mainOf(a).words)
	return answer{}
}

func TestWithAgentsSwitchedOffAnAppCanStillBeDisconnected(t *testing.T) { // GRD-AC28, settings.tokens, switched off
	t.Parallel()
	on, s := oauthRouter(t, site, true)
	v := admin(t, on)
	anApp(t, v)
	const off = "Agents are switched off on this server, so these tokens do nothing. Set MCP_ENABLED=true to turn them on."
	if a := must(t, v.get(addToken), 200); strings.Contains(a.words, "MCP_ENABLED") {
		t.Errorf("GRD-AC28 agents are on, and the page says %q", off)
	}
	templates := shippedTemplates(t)
	// The same data, started again without them.
	v.r = routes(serverDeps{store: s, templates: templates, everyone: roles.Everything(), limits: handler.NoLimits{}, cfg: config.Config{BaseURL: site, SecretKey: strings.Repeat("a", 32), RateBurst: 100, RatePerMinute: 600}})
	a := must(t, v.get(addToken), 200)
	if !strings.Contains(a.words, off) {
		t.Errorf("GRD-AC28 agents are off, and the page does not say %q: %q", off, mainOf(a).words)
	}
	if to := hrefs(a, "New token"); len(to) != 0 { // decided for T13: C13
		t.Errorf("GRD-AC28 agents are off, and the page leads %d times to a new token", len(to))
	}
	if b := must(t, v.get(newToken), 200); !strings.Contains(b.words, "MCP_ENABLED=true") {
		t.Errorf("GRD-AC28 agents are off, and making a token does not say so: %q", mainOf(b).words)
	}
	after := must(t, said(t, v, press(t, v, a, regexp.MustCompile(`<main\b`), "Disconnect Assistant")), 200)
	if strings.Contains(after.words, "Assistant") {
		t.Errorf("GRD-AC28 the app is still connected: %q", mainOf(after).words)
	}
	var left int
	if err := s.DB().QueryRow("SELECT count(*) FROM oauth_grants").Scan(&left); err != nil || left != 0 {
		t.Errorf("GRD-AC28 %d apps are connected in the database, want none (%v)", left, err)
	}
}

// ticked are the choices of a form that are picked, by the name of the field.
func ticked(a answer, action string) (out []string) {
	form := 0
	for _, el := range a.elements {
		if el.name == "form" && el.attr("action") == action {
			form = el.form
		}
		if form != 0 && el.form == form && el.name == "input" && el.has("checked") {
			out = append(out, el.attr("name")+"="+el.attr("value"))
		}
	}
	return out
}

func TestATokenThatCantBeMadeKeepsEveryChoice(t *testing.T) { // GRD-AC28, settings.newtoken: empty, errors, no forms
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	fresh := must(t, v.get(newToken), 200)
	if got := ticked(fresh, addToken); !slices.Equal(got, []string{"scopes=read", "reach=all"}) {
		t.Errorf("GRD-AC28 a new token starts with %q, want read and all forms", got)
	}
	focusOn(t, "GRD-AC28 a new token", fresh, "name")
	const noForms = "No forms yet, so it will reach every form you create."
	if !strings.Contains(fresh.words, noForms) || strings.Contains(fresh.words, noList) {
		t.Errorf("GRD-AC28 without a form the page does not say %q: %q", noForms, mainOf(fresh).words)
	}
	aForm(t, s, "f1", "Quote request")
	aForm(t, s, "f2", "Contact")
	if a := must(t, v.get(newToken), 200); strings.Contains(a.words, "No forms yet") {
		t.Error("GRD-AC28 there are two forms, and the page says that there are none")
	}
	for _, tt := range []struct {
		what   string
		sent   url.Values
		says   []string
		ticked []string
	}{
		{"no form ticked", url.Values{"name": {"Sorter"}, "scopes": {"read", "delete"}, "reach": {"listed"}}, []string{noFormMay}, []string{"scopes=read", "scopes=delete", "reach=listed"}},
		{"nothing it may do", url.Values{"name": {"Sorter"}, "reach": {"listed"}, "form_ids": {"f2"}}, []string{nothingMay}, []string{"reach=listed", "form_ids=f2"}},
		{"no name", url.Values{"name": {" \u00a0 "}, "scopes": {"write"}, "reach": {"listed"}, "form_ids": {"f1", "f2"}}, []string{typeAName}, []string{"scopes=write", "reach=listed", "form_ids=f1", "form_ids=f2"}},
		{"nothing at all", url.Values{"reach": {"listed"}}, []string{typeAName, nothingMay, noFormMay}, []string{"reach=listed"}},
	} {
		a := v.post(addToken, tt.sent)
		where := "GRD-AC28 " + tt.what
		if a.to != "" || a.status != 200 {
			t.Errorf("%s: it answers %d, to %q", where, a.status, a.to)
			continue
		}
		for _, says := range tt.says {
			if n := strings.Count(a.words, says); n != 1 {
				t.Errorf("%s: %q is there %d times, want once: %q", where, says, n, mainOf(a).words)
			}
		}
		for _, other := range []string{typeAName, nothingMay, noFormMay} {
			if !slices.Contains(tt.says, other) && strings.Contains(a.words, other) {
				t.Errorf("%s: it says %q, which is not so", where, other)
			}
		}
		got := ticked(a, addToken)
		slices.Sort(got)
		slices.Sort(tt.ticked)
		if !slices.Equal(got, tt.ticked) {
			t.Errorf("%s: the choices are %q now, want %q", where, got, tt.ticked)
		}
		if is := filled(t, a, addToken).Get("name"); strings.TrimSpace(is) != strings.TrimSpace(tt.sent.Get("name")) {
			t.Errorf("%s: the name is %q now", where, is)
		}
		if made := tokensOf(t, s); len(made) != 0 {
			t.Errorf("%s: a token was made: %q", where, made)
		}
	}
	// Then it works, with what was picked and nothing more.
	must(t, said(t, v, v.post(addToken, url.Values{"name": {"Sorter"}, "scopes": {"read"}, "reach": {"listed"}, "form_ids": {"f2"}})), 200)
	if made := tokensOf(t, s); !slices.Equal(made, []string{"Sorter: read, f2"}) {
		t.Errorf("GRD-AC28 the tokens are %q", made)
	}
}

func TestHowLongANewTokenLastsIsSaidBeforeItIsMade(t *testing.T) { // GRD-AC28, as today
	t.Parallel()
	for days, says := range map[int]string{0: `(?i)does not expire|no end`, 90: `(?i)(?:expires|ends) after 90 days`} {
		r, _ := testRouterWith(t, func(d *serverDeps) { d.cfg.MCPEnabled, d.cfg.MCPTokenTTLDays = true, days })
		if a := must(t, admin(t, r).get(newToken), 200); !regexp.MustCompile(says).MatchString(a.words) {
			t.Errorf("GRD-AC28 with %d days the page does not say %s: %q", days, says, mainOf(a).words)
		}
	}
}

func TestWhenTheFormsCantBeReadNobodyIsToldThatThereAreNone(t *testing.T) { // GRD-AC28, GRD-D22
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	aForm(t, s, "f1", "Quote request")
	v := admin(t, r)
	app := askForAccess(t, v)
	q := watchQueries(t, s)
	for _, path := range []string{newToken, app} {
		unread := 0
		q.eachRefused(v, func() answer { return v.get(path) }, func(where string, a answer) {
			where = "GRD-AC28 " + where
			if strings.HasPrefix(a.to, "http") {
				t.Errorf("%s: the browser is sent to the app", where)
			}
			if strings.Contains(a.words, "No forms yet") || regexp.MustCompile(`(?i)not registered|does not belong|did not register`).MatchString(a.words) {
				t.Errorf("%s: it says what is not so: %q", where, a.words)
			}
			if a.status != 200 {
				if a.status < 500 || !strings.Contains(a.body, "</html>") || !regexp.MustCompile(`Something went wrong|right now`).MatchString(a.words) {
					t.Errorf("%s: %d %.200q, want 500 and that it can't be done right now", where, a.status, a.words)
				}
				return
			}
			if !strings.Contains(a.words, "Quote request") {
				unread++
				if !strings.Contains(a.words, noList) {
					t.Errorf("%s: the forms are not there, and it does not say %q: %q", where, noList, a.words)
				}
			}
		})
		if unread == 0 {
			t.Errorf("GRD-AC28 %.40s: the forms were always there, whichever query failed", path)
		}
	}
}

func TestLettingAnAppInShowsWhereItGoesAndWhatEachPermissionCosts(t *testing.T) { // GRD-AC28, GRD-D21, settings.approve, normal
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	aForm(t, s, "f1", "Quote request")
	v := admin(t, r)
	const back = "http://127.0.0.1:9/callback"
	asks := askForAccess(t, v)
	for _, scope := range []string{"", "read write delete"} {
		path := asks
		if scope != "" {
			path += "&scope=" + url.QueryEscape(scope)
		}
		a := must(t, v.get(path), 200)
		if got := ticked(a, "/oauth/authorize"); !slices.Equal(got, []string{"scopes=read", "reach=all"}) {
			t.Errorf("GRD-AC28 an app asks for %q, and what is picked is %q; want read, and all forms", scope, got)
		}
		for _, says := range []string{"Let Assistant in?", "It acts as admin", back, "Quote request", "You can disconnect it at any time in API tokens."} {
			if !strings.Contains(a.words, says) {
				t.Errorf("GRD-D21 the page does not say %q: %q", says, a.words)
			}
		}
		if scope != "" && !regexp.MustCompile(`asked for read, write, delete\b`).MatchString(a.words) {
			t.Errorf("GRD-D21 the page does not say what the app asked for: %q", a.words)
		}
		for _, may := range mcpserver.AllScopes {
			if at := strings.Index(a.words, may.Describe()); at < 0 || !strings.HasPrefix(strings.TrimSpace(a.words[at+len(may.Describe()):]), may.Caution()) {
				t.Errorf("GRD-D21 the warning of %s does not stand under it", may)
			}
		}
		if b := buttonsOf(a); !slices.Equal(b, []string{"Allow", "Don't allow"}) {
			t.Errorf("GRD-AC28 the buttons are %q", b)
		}
	}
	// Nothing picked: it asks again, and lets nobody in.
	page := must(t, v.get(asks), 200)
	sent := filled(t, page, "/oauth/authorize")
	sent.Set("action", "approve")
	sent.Del("scopes")
	sent.Set("reach", "listed")
	sent.Set("form_ids", "f1")
	a := v.post("/oauth/authorize", sent)
	if a.status != 200 || a.to != "" || strings.Count(a.words, nothingMay) != 1 || !strings.Contains(a.words, back) {
		t.Errorf("GRD-AC28 with nothing picked it answers %d, to %q: %q", a.status, a.to, a.words)
	}
	if got := ticked(a, "/oauth/authorize"); !slices.Equal(got, []string{"reach=listed", "form_ids=f1"}) {
		t.Errorf("GRD-AC28 the choices are %q now", got)
	}
	sent = filled(t, page, "/oauth/authorize")
	sent.Set("action", "deny")
	if a := must(t, v.post("/oauth/authorize", sent), 302); !strings.HasPrefix(a.to, back+"?") || !strings.Contains(a.to, "error=access_denied") {
		t.Errorf("GRD-AC28 the app is told %q", a.to)
	}
	var codes int
	if err := s.DB().QueryRow("SELECT count(*) FROM oauth_auth_codes").Scan(&codes); err != nil || codes != 0 {
		t.Errorf("GRD-AC28 %d codes were given, want none (%v)", codes, err)
	}
}

func TestAnAppThatIsNotTrustedIsStoppedHere(t *testing.T) { // GRD-AC28, settings.approve, not trusted
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	real := askForAccess(t, v)
	u, err := url.Parse(real)
	if err != nil {
		t.Fatal(err)
	}
	with := func(name, value string) string {
		q := u.Query()
		q.Set(name, value)
		return "/oauth/authorize?" + q.Encode()
	}
	page := must(t, v.get(real), 200)
	old := filled(t, page, "/oauth/authorize")
	old.Set("action", "approve")
	old.Set("consent", old.Get("consent")+"x")
	for what, a := range map[string]answer{
		"an app nobody knows":              v.get(with("client_id", `nobody"><b>`)),
		"an address that isn't its own":    v.get(with("redirect_uri", "https://evil.example/callback")),
		"an address that is a script":      v.get(with("redirect_uri", "javascript:alert(1)")),
		"an answer that was tampered with": v.post("/oauth/authorize", old),
	} {
		where := "GRD-AC28 " + what
		if a.status != http.StatusBadRequest || a.to != "" {
			t.Errorf("%s: it answers %d, to %q", where, a.status, a.to)
		}
		if !strings.Contains(a.words, "We stopped this") || !strings.Contains(a.words, "Start again from the app.") || strings.Contains(a.body, "<form") {
			t.Errorf("%s: the page is %q, want that it was stopped and no button to go on", where, a.words)
		}
		if strings.Contains(a.body, "evil.example") || strings.Contains(a.body, "alert(1)") || strings.Contains(a.body, `nobody"><b>`) {
			t.Errorf("%s: the page has what was sent in it", where)
		}
		if mainHeadings(a) != 1 {
			t.Errorf("%s: %d main headings, want one", where, mainHeadings(a))
		}
	}
	var codes int
	if err := s.DB().QueryRow("SELECT count(*) FROM oauth_auth_codes").Scan(&codes); err != nil || codes != 0 {
		t.Errorf("GRD-AC28 %d codes were given, want none (%v)", codes, err)
	}
}

func TestTheTwoWarningsOfBeforeStandWhereAccessIsGiven(t *testing.T) { // GRD-AC28, decided for T13: the sentences of 1.3.0
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	aForm(t, s, "f1", "Quote request")
	aForm(t, s, "f2", "Contact")
	v := admin(t, r)
	for _, path := range []string{newToken, askForAccess(t, v)} {
		a := must(t, v.get(path), 200)
		for what, is := range map[string]string{
			"that a ticked form limits it also with \"All forms\"": `Ticking any form below limits access to it\.`,
			"that reading is not harmless":                         `(?i)\bread is not the harmless option\b.{0,20}\bit is your whole inbox\b`,
		} {
			if !regexp.MustCompile(is).MatchString(a.words) {
				t.Errorf("GRD-AC28 %.40s does not say %s: %q", path, what, a.words)
			}
		}
	}
	// And the first is true.
	must(t, said(t, v, v.post(addToken, url.Values{"name": {"Sorter"}, "scopes": {"read"}, "reach": {"all"}, "form_ids": {"f2"}})), 200)
	if made := tokensOf(t, s); !slices.Equal(made, []string{"Sorter: read, f2"}) {
		t.Errorf("GRD-AC28 the tokens are %q, want one for the ticked form", made)
	}
}

func TestANameMayHaveAsManyLettersInEveryAlphabet(t *testing.T) { // GRD-AC28, decided for T13: letters, not bytes
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	most := 0
	for _, el := range must(t, v.get(newToken), 200).elements {
		if el.name == "input" && el.attr("name") == "name" {
			fmt.Sscan(el.attr("maxlength"), &most) //nolint:errcheck
		}
	}
	if most != 64 {
		t.Fatalf("GRD-AC28 the field for a token's name takes %d letters, want 64 as today", most)
	}
	const good = "a long password"
	for _, letter := range []string{"m", "\u00e9", "\u05e9", "\u6f22", "\U0001f600"} {
		name := strings.Repeat(letter, most)
		for path, sent := range map[string]url.Values{
			addToken:               {"name": {name}, "scopes": {"read"}, "reach": {"all"}},
			"/admin/forms/new":     {"name": {name}},
			"/admin/waitlists/new": {"name": {name}},
			"/admin/users/new":     {"username": {name}, "password": {good}, "confirm_password": {good}},
		} {
			if a := v.post(path, sent); a.to == "" {
				t.Errorf("GRD-AC28 %s refuses a name of %d times %q: %.200q", path, most, letter, mainOf(a).words)
			}
		}
		a := v.post(addToken, url.Values{"name": {name + letter}, "scopes": {"read"}, "reach": {"all"}})
		if a.to != "" || !strings.Contains(a.words, "64") {
			t.Errorf("GRD-AC28 a token's name of %d times %q is taken, or the page does not say how many it may have", most+1, letter)
		}
	}
	if made := tokensOf(t, s); len(made) != 5 {
		t.Errorf("GRD-AC28 %d tokens were made, want 5", len(made))
	}
}
