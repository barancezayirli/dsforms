package handler

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"html/template"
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
	"github.com/barancezayirli/formward/internal/oldname"
	"github.com/barancezayirli/formward/internal/store"
)

// standalonePageData is populatedPageData for the pages that do not use the
// shell, each with every state it has.
func standalonePageData() map[string][]any { return standalonePageDataAt("") }

// standalonePageDataAt is that for the pages of the organization at root.
func standalonePageDataAt(root string) map[string][]any {
	wrong := map[string]any{"AssetVer": "a", "Root": root}
	ofTheWebsite := map[string]any{"AssetVer": "a", "Site": "https://forms.example.com"}
	aText := map[string]any{"Path": "/terms", "Title": "Terms", "Changed": "The first version.", "From": time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC), "HTML": template.HTML("<p>These are the terms.</p>")}
	aLegalPage := map[string]any{"AssetVer": "a", "Site": "https://forms.example.com", "Page": aText, "Pages": []any{aText}}
	return map[string][]any{
		"login.html": {LoginData{LoginError: true, Failed: true, LogoutIncomplete: true, PasswordChanged: true, Username: "admin", Version: "v1", AssetVer: "a",
			Host: "forms.example.com", Next: root + "/admin/tokens", Root: root}},
		"service_approve.html": {
			consentData{AssetVer: "a", ClientName: "Claude", RedirectHost: "client.example.com", RedirectURI: oauthRedirect,
				Rights: []rightBox{{Right{Value: "look", Label: "Look things up", Text: "t"}, true}}},
			consentData{AssetVer: "a", ClientName: "Claude", Wrong: "bad", Rights: []rightBox{{Right{Value: "look", Label: "Look things up", Text: "t"}, false}}},
		},
		"service_delete.html": {
			DeletionData{AssetVer: "a", Tab: "T", Ask: &DeletionAsk{ID: "q1", Title: "T", Button: "B", Facts: []Fact{{Key: "Email", Value: "a@x.example"}}, Days: 14, Until: "u",
				PasswordWrong: "bad", TooMany: "bad"}},
			DeletionData{AssetVer: "a", Tab: "T", Icon: "check-circle", Title: "T", Words: "a@x.example", Back: "/"},
		},
		"oauth_consent.html": {
			consentData{Version: "v1", AssetVer: "a", Username: "admin", ClientName: "Claude",
				RedirectHost: "client.example.com", RedirectURI: oauthRedirect, AskedFor: "read, write",
				accessFields: newAccessFields(accessChoice{Scopes: []string{"read"}, Forms: []string{"f1"}},
					[]store.FormSummary{{Form: store.Form{ID: "f1", Name: "Contact"}}})},
			consentData{Version: "v1", AssetVer: "a", Fatal: "bad"},
		},
		"signup.html": {SignUpData{AssetVer: "a", Root: root, Terms: []Piece{{Text: "I accept the "}, {Text: "terms", Href: "https://x.example/t"}},
			Error: "bad", Mistakes: Mistakes{{Field: "email", Text: "bad"}}}},
		"forgot.html": {ForgotData{AssetVer: "a", Root: root, Email: "a@x.example", Error: "bad"}},
		"reset.html":  {ResetData{AssetVer: "a", Root: root, Secret: "s", Mistakes: Mistakes{{Field: "new_password", Text: "bad"}}}},
		"terms.html": {TermsData{Send: "/account/terms", AssetVer: "a", Day: "January 15", Changed: "zz", Version: "2030-01-15", To: root + "/admin", Export: root + "/admin/organization/data",
			Delete: root + "/admin/account/delete", Words: []Piece{{Text: "I accept the new "}, {Text: "terms", Href: "/terms"}}},
			TermsData{Send: "/account/terms", AssetVer: "a", Day: "January 15", Changed: "zz", Version: "2030-01-15", To: root + "/admin", Wrong: "bad", Delete: root + "/admin/account/delete"}},
		"account_state.html": {
			StateData{AssetVer: "a", Root: root, Tab: "T", Title: "T", Icon: "check-circle", Do: "logout", Button: "Sign out", Foot: "f"},
			StateData{AssetVer: "a", Root: root, Tab: "T", Title: "T", Icon: "envelope-open", Words: []Piece{{Text: "a@x.example", Strong: true}},
				Link: root + "/admin", LinkText: "Go on", AskPassword: true, Do: "again", Button: "B"},
		},
		"organization_name.html": {NameData{AssetVer: "a", Root: root, Notice: "n", Typed: "t", Mistakes: Mistakes{{Field: "name", Text: "bad"}}},
			NameData{AssetVer: "a", Root: root, Box: MoreBox("buildings", "", "t", "a@x.example")},
			NameData{AssetVer: "a", Root: root, Agents: []grantRow{{ID: "g1", ClientName: "Claude", RedirectHost: "x.example", Connected: "Dec 30, 2026 09:00", LastUsed: "Never", End: "/service/apps/g1/disconnect"}}}},
		"invite.html": {
			InviteData{AssetVer: "a", Root: root, State: "join", ID: "i1", Title: "T", Icon: "envelope-open", Words: []Piece{{Text: "a@x.example", Strong: true}}, SignedInAs: "a@x.example"},
			InviteData{AssetVer: "a", Root: root, State: "new", Title: "T", Icon: "envelope-open", Email: "a@x.example", Terms: []Piece{{Text: "terms"}},
				Mistakes: Mistakes{{Field: "password", Text: "bad"}}},
			InviteData{AssetVer: "a", Root: root, State: "other", Title: "T", Icon: "user-circle"},
			InviteData{AssetVer: "a", Root: root, State: "sign-in", Title: "T", Icon: "envelope-open", SignIn: root + "/admin/login"},
		},
		"404.html": {nil, wrong}, "500.html": {nil, wrong}, "success.html": {nil},
		"thanks.html": {thanksPage{AssetVer: "a", Icon: "check-circle", Title: cameThrough, Text: hereItIs, Words: []Piece{{Text: "a@x.example", Strong: true}},
			Gift: &giftShown{Icon: "file", Name: "a.pdf", Says: "1 MB", To: "/f/f1/thanks/k/file", Button: "Download", ButtonIcon: "download-simple"}},
			thanksPage{AssetVer: "a", Title: "This is no longer given"}},
		"form_gone.html": {map[string]any{"AssetVer": "a", "Title": "This form is no longer here", "Text": "Your message was not sent."}},
		"public_form.html": {readyPage{AssetVer: "a", State: "form", ID: "f1", Button: "Send", Thanks: "Thanks", KeyName: "_sent", Key: "k", Trap: "_honeypot",
			Fields: []readyField{{ID: "f0", Name: "name", Label: "Name", Type: "text", Required: true}}},
			readyPage{AssetVer: "a", State: "closed"}, readyPage{AssetVer: "a", State: "unshown"}},
		"leave.html": {LeavePage{AssetVer: "a", Named: true, State: LeaveAsks, List: "Launch", From: "Acme"}, LeavePage{AssetVer: "a", Named: true, State: LeaveDone, List: "Launch", Email: "a@x.example"},
			LeavePage{AssetVer: "a", Named: true, State: LeaveBack, List: "Launch"}, LeavePage{AssetVer: "a", Named: true, State: LeaveNoOne}},
		// What internal/website gives each of its pages, by the names it has there.
		"web_home.html": {ofTheWebsite}, "web_selfhost.html": {ofTheWebsite}, "web_legal.html": {aLegalPage},
		"web_dontcount.html": {ofTheWebsite, map[string]any{"AssetVer": "a", "Site": "https://forms.example.com", "Paused": true}},
		"web_pricing.html": {map[string]any{"AssetVer": "a", "Site": "https://x.example", "ForSale": ForSale{}},
			map[string]any{"AssetVer": "a", "Site": "https://x.example", "Own": []PlanLine{{Text: "No limits", In: true}}, "ForSale": ForSale{OwnPrice: "$0",
				Plans:  []PlanCard{{ID: "p0", Name: "Small", Price: "$0", Free: true, Choose: "/signup", Lines: []PlanLine{{Text: "Agents"}}}},
				Extras: []ExtraOffer{{ID: "x0", Icon: "envelope-simple", Name: "Email", Gives: "5 emails", Price: "$1.00"}}}}},
	}
}

var (
	pageTitle = regexp.MustCompile(`<title>([^<]*)</title>`)
	pageHead  = regexp.MustCompile(`(?s)^.*</head>`)
)

// TestNoPageShowsTheOldName is GRD-AC1 for the pages as a browser gets them,
// where a name put together from parts, or by the page's own code, is whole.
func TestNoPageShowsTheOldName(t *testing.T) {
	t.Parallel()

	shown := map[string][]string{}
	templates := allTemplates(t)
	for name, data := range populatedPageData() {
		var page bytes.Buffer
		if err := templates[name].ExecuteTemplate(&page, "base", data); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		shown[name] = []string{page.String()}
	}
	for name, states := range standalonePageData() {
		for _, data := range states {
			var page bytes.Buffer
			if err := templates[name].Execute(&page, data); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			shown[name] = append(shown[name], page.String())
		}
	}

	files, err := os.ReadDir(templateDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Name() != "base.html" && !slices.Contains(TemplatePartials, f.Name()) && shown[f.Name()] == nil {
			t.Errorf("GRD-AC1 %s is a page this test does not show; add its data", f.Name())
		}
	}

	for name, pages := range shown {
		for _, page := range pages {
			// Every page of the shell has the shell's own script, which the list
			// keeps for base.html. The website shows the command to install, with the
			// volume that the README has, which the list keeps for that page alone.
			place := "templates/base.html"
			if name == "web_selfhost.html" {
				place = "templates/" + name
			}
			for _, problem := range oldname.Unkept(place, page) {
				t.Errorf("GRD-AC1 %s, shown: %s", name, problem)
			}
			// A visitor's pages do not name the product (GRD-AC29, GRD-D9, GRD-R17;
			// TestTheThankYouPageIsTheVisitorsOwn, visitor_pages_test.go).
			if name == "success.html" || name == "form_gone.html" || name == "public_form.html" || name == "thanks.html" {
				continue
			}
			if title := pageTitle.FindStringSubmatch(page); title == nil || !strings.HasSuffix(title[1], "Formward") {
				t.Errorf("GRD-R1 the title of %s does not end with Formward: %q", name, title)
			}
			if name == "404.html" || name == "500.html" {
				continue // no logo on them
			}
			body := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(pageHead.ReplaceAllString(page, ""), "")
			if !strings.Contains(strings.ToLower(body), "formward") {
				t.Errorf("GRD-R1 %s does not say Formward below its title", name)
			}
		}
	}
}

// asks is an element that has to be pressed twice: the script puts the question of its attribute in between.
var asks = regexp.MustCompile(`<[^>]*\sdata-confirm(?:-named)?\s*=[^>]*>`)

// TestEveryPageThatAsksFirstLoadsWhatAsks: a page with a question and without the box or the script for it does at once
// what it should have asked about, and nobody notices. How it asks is e2e/owner.spec.ts, and look.ts for every state.
func TestEveryPageThatAsksFirstLoadsWhatAsks(t *testing.T) { // LCH-AC9, GRD-AC42
	t.Parallel()
	templates, asking := allTemplates(t), 0
	look := func(name, part string, data any) {
		t.Helper()
		var page bytes.Buffer
		if err := templates[name].ExecuteTemplate(&page, part, data); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		first := asks.FindString(page.String())
		if first == "" {
			return
		}
		asking++
		for what, there := range map[string]*regexp.Regexp{
			"the box of the question":     regexp.MustCompile(`<dialog\b[^>]*\bclass="question"[^>]*\shidden`),
			"the script that asks":        regexp.MustCompile(`<script\b[^>]*\bsrc="/static/question\.js`),
			"the script that one goes by": regexp.MustCompile(`<script\b[^>]*\bsrc="/static/app\.js`),
		} {
			if !there.MatchString(page.String()) {
				t.Errorf("LCH-AC9 %s has %.200s and doesn't load %s", name, first, what)
			}
		}
	}
	for name, data := range populatedPageData() {
		look(name, "base", data)
	}
	for name, states := range standalonePageData() {
		for _, data := range states {
			look(name, name, data)
		}
	}
	if asking < 10 {
		t.Errorf("only %d pages ask first, so this test sees too few", asking)
	}
}

// TestAPageShowsAFormsNameAsTyped is GRD-R1.
func TestAPageShowsAFormsNameAsTyped(t *testing.T) {
	t.Parallel()
	data := populatedPageData()["form_detail.html"].(formDetailData)
	data.Form.Name = oldname.TypedFormName
	var page bytes.Buffer
	if err := allTemplates(t)["form_detail.html"].ExecuteTemplate(&page, "base", data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page.String(), oldname.TypedFormName) {
		t.Errorf("GRD-R1 the page does not show the form as %q", oldname.TypedFormName)
	}
}

// TestABackupFromThePageIsNamedAfterFormward is GRD-R1. The command's keeps its
// name, for scripts; nobody's script presses the button.
func TestABackupFromThePageIsNamedAfterFormward(t *testing.T) {
	t.Parallel()
	s, r, _, _ := setupBackup(t)
	w := doAdminRequest(t, s, r, "GET", "/admin/backups/export", "")
	if got := w.Header().Get("Content-Disposition"); !regexp.MustCompile(`^attachment; filename="formward-backup-\d{4}-\d\d-\d\d\.db"$`).MatchString(got) {
		t.Errorf("GRD-R1 Content-Disposition = %q, want a file named formward-backup-<day>.db", got)
	}
}

// TestSignInAnswersSayFormward is GRD-AC2 for a program that comes with a
// registration this server does not know: a page for the person, and a refusal
// for the program.
func TestSignInAnswersSayFormward(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)

	req := httptest.NewRequest("GET", oauth.PathAuthorize+"?"+authorizeQuery("nobody").Encode(), nil)
	req.AddCookie(e.cookie(t, "admin"))
	w := e.do(t, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "This app is not registered with this Formward.") {
		t.Errorf("GRD-AC2 an unknown app: status %d, want 400 and a page that says which server refused:\n%s", w.Code, w.Body)
	}

	elsewhere := authorizeQuery(e.client(t))
	elsewhere.Set("redirect_uri", "https://elsewhere.example/callback")
	req = httptest.NewRequest("GET", oauth.PathAuthorize+"?"+elsewhere.Encode(), nil)
	req.AddCookie(e.cookie(t, "admin"))
	w = e.do(t, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "This request names a return address the app did not register.") {
		t.Errorf("GRD-AC2 an app that wants the answer elsewhere: status %d, want 400 and a page that says so:\n%s", w.Code, w.Body)
	}

	req = httptest.NewRequest("POST", oauth.PathToken, strings.NewReader("grant_type=refresh_token&refresh_token=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth("nobody", "")
	w = e.do(t, req)
	if got := w.Header().Get("WWW-Authenticate"); w.Code != http.StatusUnauthorized || got != `Basic realm="formward"` {
		t.Errorf("GRD-AC2 an unknown app at the token address: %d, WWW-Authenticate = %q; want 401, Basic realm=\"formward\"", w.Code, got)
	}
}

// TestAnAppConnectedBeforeTheNewNameRenewsItsAccess is GRD-D6.
func TestAnAppConnectedBeforeTheNewNameRenewsItsAccess(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	_, first := e.token(t, codeExchange(clientID, e.approve(t, clientID)))
	renew := func(refresh string) (int, map[string]any) {
		w, body := e.token(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {clientID}})
		return w.Code, body
	}

	// As the version before stored it: "dsr_" and the secret, by their SHA-256.
	hash := func(token string) string {
		sum := sha256.Sum256([]byte(token))
		return hex.EncodeToString(sum[:])
	}
	made := first["refresh_token"].(string)
	_, secret, _ := strings.Cut(made, "_")
	if _, err := e.s.DB().Exec("UPDATE oauth_refresh_tokens SET token_hash = ? WHERE token_hash = ?", hash("dsr_"+secret), hash(made)); err != nil {
		t.Fatal(err)
	}

	if status, body := renew("fwr_" + secret); status != http.StatusBadRequest || body["error"] != oauth.CodeInvalidGrant {
		t.Errorf("GRD-D6 with only its prefix changed: %d %v, want 400 invalid_grant", status, body)
	}
	status, renewed := renew("dsr_" + secret)
	if status != http.StatusOK {
		t.Fatalf("GRD-D6 the old one was refused: %d %v", status, renewed)
	}
	access, _ := renewed["access_token"].(string)
	refresh, _ := renewed["refresh_token"].(string)
	if !strings.HasPrefix(access, "fwd_") || !strings.HasPrefix(refresh, "fwr_") {
		t.Errorf("GRD-D6 the new tokens start with %.4q and %.4q, want fwd_ and fwr_", access, refresh)
	}
	tok, err := e.s.GetAPIToken(access)
	if err != nil {
		t.Fatalf("GRD-D6 the new access is not accepted: %v", err)
	}
	if !slices.Equal(tok.Scopes, []string{"read", "write"}) || tok.ExpiresAt.Before(time.Now()) {
		t.Errorf("GRD-D6 the new access has %v until %v, want what was approved", tok.Scopes, tok.ExpiresAt)
	}
	if status, body := renew(refresh); status != http.StatusOK {
		t.Errorf("GRD-D6 it could not renew a second time: %d %v", status, body)
	}
}
