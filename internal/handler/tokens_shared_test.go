package handler

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// The tokens and apps of an organization, where more than one person has some. Whose may be
// ended by whom is asked of the service, and is tested in internal/hosted.

// theirs stands for the service: what ada may see and end, by its answers.
type theirs struct {
	noAgents   bool
	planBroken error
	unread     error
	there      bool
	notEnded   error
	ended      []string
}

func (o *theirs) Agents() (bool, More, error) {
	return !o.noAgents, More{Organization: "Boxworks", Contact: "hello@forms.example", Owners: []string{"ben@people.example"}}, o.planBroken
}

func (o *theirs) Tokens(string) ([]OwnedToken, []OwnedApp, error) {
	if o.unread != nil {
		return nil, nil, o.unread
	}
	read := []string{"read"}
	tokens := []OwnedToken{
		{APIToken: access.APIToken{ID: "t1", UserID: "ada", Name: "Laptop", Scopes: read}, Email: "ada@people.example"},
		{APIToken: access.APIToken{ID: "t2", UserID: "mia", Name: "Script", Scopes: read}, Email: "mia@people.example"},
	}
	apps := []OwnedApp{
		{OAuthGrant: access.OAuthGrant{ID: "g1", UserID: "ada", ClientName: "Desk", Scopes: read}, Email: "ada@people.example"},
		{OAuthGrant: access.OAuthGrant{ID: "g2", UserID: "zoe", ClientName: "Phone", Scopes: read}, Email: "zoe@people.example"},
	}
	return tokens, apps, nil
}

func (o *theirs) EndToken(id, by string) (bool, error) { return o.end("token", id, by) }
func (o *theirs) EndApp(id, by string) (bool, error)   { return o.end("app", id, by) }

func (o *theirs) end(what, id, by string) (bool, error) {
	o.ended = append(o.ended, what+" "+id+" by "+by)
	return o.there, o.notEnded
}

// sharedTokens is their page, asked as ada with a role.
func sharedTokens(t *testing.T, of *theirs) (h *TokensHandler, as func(role roles.Role, path string, typed url.Values) *httptest.ResponseRecorder) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	h = &TokensHandler{Store: s, Of: of, MCPEnabled: true, OAuthEnabled: true, Base: Base{
		Nav: s, SecretKey: testSecretKey, Root: "/o/a", Hosted: true, BaseURL: "https://forms.example", Templates: allTemplates(t),
	}}
	r := chi.NewRouter()
	r.Get("/admin/tokens", h.Page)
	r.Get("/admin/tokens/new", h.NewPage)
	r.Post("/admin/tokens", h.Create)
	r.Post("/admin/tokens/{id}/delete", h.Delete)
	r.Post("/admin/tokens/grants/{id}/delete", h.RevokeGrant)
	return h, func(role roles.Role, path string, typed url.Values) *httptest.ResponseRecorder {
		method := http.MethodGet
		if typed != nil {
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, path, strings.NewReader(typed.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req.WithContext(roles.With(auth.WithUser(req.Context(), access.User{ID: "ada"}), roles.As(role))))
		return w
	}
}

func TestAnotherPersonsTokenSaysWhoseItIs(t *testing.T) { // ORG-AC15
	t.Parallel()
	_, as := sharedTokens(t, &theirs{})
	w := as(roles.Owner, "/admin/tokens", nil)
	page := strings.ReplaceAll(w.Body.String(), "<wbr>", "")
	for _, want := range []string{"Laptop", "Script", "Desk", "Phone", "mia@people.example", "zoe@people.example"} {
		if !strings.Contains(page, want) {
			t.Errorf("ORG-AC15 the page of the tokens (%d) has no %q", w.Code, want)
		}
	}
	if strings.Contains(page, "ada@people.example") {
		t.Error("ORG-AC15 one's own token says whose it is")
	}
	_, as = sharedTokens(t, &theirs{unread: errors.New("zz-disk")})
	page = as(roles.Owner, "/admin/tokens", nil).Body.String()
	if !strings.Contains(page, "The tokens can&#39;t be read right now.") && !strings.Contains(page, "The tokens can't be read right now.") ||
		strings.Contains(page, "No agent has access") || strings.Contains(page, "zz-disk") {
		t.Error("ORG-AC15 where they can't be read the page does not say so, or says that there are none")
	}
}

func TestEndingATokenOfAnOrganizationSaysWhatHappened(t *testing.T) { // ORG-AC15
	t.Parallel()
	for path, tc := range map[string]struct{ asks, done, not string }{
		"/admin/tokens/t2/delete": {"token t2 by ada", "Token revoked. Any client using it is refused from now on.", "That token could not be revoked."},
		"/admin/tokens/grants/g2/delete": {"app g2 by ada", "App disconnected. It is refused from now on and has to be approved again to reconnect.",
			"That app could not be disconnected."},
	} {
		for what, end := range map[string]struct {
			of   *theirs
			code int
			told string
		}{
			"it was ended":                 {&theirs{there: true}, http.StatusSeeOther, "success: " + tc.done},
			"it could not be":              {&theirs{notEnded: errors.New("zz-disk")}, http.StatusSeeOther, "error: " + tc.not},
			"it is not hers, or was never": {&theirs{}, http.StatusNotFound, ""},
		} {
			h, as := sharedTokens(t, end.of)
			w := as(roles.Admin, path, url.Values{})
			told := organization{h: &AdminHandler{Base: h.Base}}.told(w)
			if w.Code != end.code || told != end.told || strings.Join(end.of.ended, ", ") != tc.asks {
				t.Errorf("ORG-AC15 %s where %s: %d, %q, asked %q; want %d, %q, %q", path, what, w.Code, told, end.of.ended, end.code, end.told, tc.asks)
			}
			if w.Code == http.StatusSeeOther && w.Header().Get("Location") != "/o/a/admin/tokens" {
				t.Errorf("ORG-AC15 %s leads to %s", path, w.Header().Get("Location"))
			}
		}
	}
}

// TestNoTokenIsMadeWithoutAgentsInThePlan, nor where the plan can't be read.
func TestNoTokenIsMadeWithoutAgentsInThePlan(t *testing.T) { // ORG-AC25, ORG-AC15
	t.Parallel()
	typed := url.Values{"name": {"Laptop"}, "scopes": {"read"}, "form_scope": {"all"}}
	for what, tc := range map[string]struct {
		of   *theirs
		code int
		made int
	}{
		"the plan has them": {&theirs{}, http.StatusSeeOther, 1},
		"the plan has none": {&theirs{noAgents: true}, http.StatusSeeOther, 0},
		"it can't be read":  {&theirs{planBroken: errors.New("zz-disk")}, http.StatusInternalServerError, 0},
	} {
		h, as := sharedTokens(t, tc.of)
		if _, err := h.Store.(*store.Store).DB().Exec("INSERT INTO users (id, username, password) VALUES ('ada', 'ada', 'zz')"); err != nil {
			t.Fatal(err)
		}
		w := as(roles.Owner, "/admin/tokens", typed)
		tokens, err := h.Store.ListAPITokens("ada")
		if w.Code != tc.code || err != nil || len(tokens) != tc.made || strings.Contains(w.Body.String(), "zz-disk") {
			t.Errorf("ORG-AC25 where %s it answers %d and %d tokens are made, %v: %.200s", what, w.Code, len(tokens), err, w.Body)
		}
		if open := as(roles.Owner, "/admin/tokens/new", nil); (open.Code == http.StatusOK) != (tc.made == 1) {
			t.Errorf("ORG-AC25 where %s the page for a new one answers %d", what, open.Code)
		}
	}
}

// TestNobodyGivesAnAgentMoreThanTheyMay: a member's token does not delete.
func TestNobodyGivesAnAgentMoreThanTheyMay(t *testing.T) { // ORG-AC15, ORG-R9
	t.Parallel()
	for _, role := range []roles.Role{roles.Member, roles.Owner} {
		b := &Base{}
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r = r.WithContext(roles.With(r.Context(), roles.As(role)))
		if got, want := b.gives(r, false)(roles.Delete), role == roles.Owner; got != want {
			t.Errorf("ORG-AC15 the role %s may let an agent delete: %v", role, got)
		}
		if !b.gives(r, true)(roles.Delete) {
			t.Errorf("ORG-AC29 on an install, which has no roles, %s may not", role)
		}
	}
}
