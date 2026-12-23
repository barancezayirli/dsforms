package handler

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// The answers to somebody whose role is too small. The whole of them, through the service,
// is in the tests beside main.go.

// team is who else is in the organization, or that it can't be read.
type team struct {
	can []string
	err error
}

func (o team) Organization() (string, []string, error) { return "Acme", o.can, o.err }

// refusedBy asks for a page and a deed that only owners and admins may have, as a member.
func refusedBy(t *testing.T, of Team) (b *Base, ask func(method string, cookies ...*http.Cookie) *httptest.ResponseRecorder) {
	t.Helper()
	b = &Base{SecretKey: testSecretKey, Templates: allTemplates(t), Team: of}
	r := chi.NewRouter()
	never := func(http.ResponseWriter, *http.Request) { t.Error("ORG-AC12 a member gets through to what is refused") }
	b.Asking(r, roles.Rules, nil).Get("/admin/rules", never)
	b.Asking(r, roles.Rules, nil).Post("/admin/rules", never)
	return b, func(method string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/admin/rules", nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req.WithContext(roles.With(req.Context(), roles.As(roles.Member))))
		return w
	}
}

// TestARefusalThatCanNotSayWhoCouldIsTrouble: no half of a sentence, and nothing of why.
func TestARefusalThatCanNotSayWhoCouldIsTrouble(t *testing.T) { // ORG-AC12, E15
	t.Parallel()
	_, ask := refusedBy(t, team{can: []string{"ada@people.example"}, err: errors.New("zz-disk")})
	for _, method := range []string{"GET", "POST"} {
		w := ask(method)
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "Something went wrong") ||
			strings.Contains(w.Body.String(), "zz-disk") || strings.Contains(w.Body.String(), "ada@") || len(w.Result().Cookies()) > 0 {
			t.Errorf("E15 %s answers %d with %v: %.300s", method, w.Code, w.Header(), w.Body)
		}
	}
}

// TestEveryoneWhoCanHelpIsNamedInOneSentence.
func TestEveryoneWhoCanHelpIsNamedInOneSentence(t *testing.T) { // ORG-AC12, role.no.page
	t.Parallel()
	tags := regexp.MustCompile(`<[^>]*>`)
	for want, can := range map[string][]string{
		"mark them. ada@a.example can change your role.":                                                  {"ada@a.example"},
		"mark them. ada@a.example and ben@a.example can change your role.":                                {"ada@a.example", "ben@a.example"},
		"mark them. ada@a.example, ben@a.example and cleo@a.example can change your role.":                {"ada@a.example", "ben@a.example", "cleo@a.example"},
		"mark them. ada@a.example, ben@a.example, cleo@a.example and dan@a.example can change your role.": {"ada@a.example", "ben@a.example", "cleo@a.example", "dan@a.example"},
	} {
		_, ask := refusedBy(t, team{can: can})
		if said := strings.Join(strings.Fields(tags.ReplaceAllString(ask("GET").Body.String(), "")), " "); !strings.Contains(said, want) {
			t.Errorf("ORG-AC12 with %d who can help the page does not say %q: %q", len(can), want, said)
		}
	}
}

// TestARefusalHasTheMarkOfAWarning, on the ground of a notice that is no failure, as
// role.no.action is drawn.
func TestARefusalHasTheMarkOfAWarning(t *testing.T) { // role.no.action
	t.Parallel()
	b, ask := refusedBy(t, team{})
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/admin", nil)
	for _, c := range ask("POST").Result().Cookies() {
		req.AddCookie(c)
	}
	b.send(w, "role_no.html", "base", http.StatusOK, refusedPage{PageData: b.Shell(w, req, "Home", "home")})
	before, after, _ := strings.Cut(w.Body.String(), "Nothing was changed.")
	notice := before[strings.LastIndex(before, `<div class="notice `)+len(`<div class="notice `):]
	if !strings.HasPrefix(notice, `notice-info"`) || !strings.Contains(notice, `role="status"`) || !strings.Contains(notice, `href="#ph-warning"`) || after == "" {
		t.Errorf("role.no.action is shown as %q", notice)
	}
}

// TestTheAddressesOfAFormAreTakenOut before a page has the form, so that no template can
// show one by mistake.
func TestTheAddressesOfAFormAreTakenOut(t *testing.T) { // ORG-AC12
	t.Parallel()
	whole := store.Form{ID: "f1", Name: "Contact", EmailTo: "zz@a.example", WebhookURL: "https://hooks.example/zz", WebhookFormat: "slack", Redirect: "/thanks"}
	without := whole
	without.EmailTo, without.WebhookURL = "", ""
	for what, tc := range map[string]struct {
		b    Base
		who  roles.Who
		want store.Form
	}{
		"nobody":     {Base{}, roles.Who{}, without},
		"a member":   {Base{}, roles.As(roles.Member), without},
		"an admin":   {Base{}, roles.As(roles.Admin), whole},
		"an owner":   {Base{}, roles.As(roles.Owner), whole},
		"an install": {Base{Everyone: roles.Everything()}, roles.Who{}, whole},
	} {
		r := httptest.NewRequest("GET", "/admin/forms", nil)
		if got := tc.b.shown(r.WithContext(roles.With(r.Context(), tc.who)), whole); got != tc.want {
			t.Errorf("ORG-AC12 %s is shown the form as %+v, want %+v", what, got, tc.want)
		}
	}
}
