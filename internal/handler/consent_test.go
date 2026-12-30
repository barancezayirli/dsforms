package handler

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// The address of a form that has to say yes before messages go there, on the pages of an
// organization. The whole way, with the emails and the main database, is in
// hosted_notify_test.go of the root package.

// asksYes stands for the service, which knows how an address stands.
type asksYes struct {
	is     Consent
	gets   bool
	broken error
	answer LinkAnswer
	asked  []string // each time a link was asked for: the address, by whom, and "again"
	came   []time.Time
}

func (y *asksYes) Of(string) (Consent, error) { return y.is, y.broken }

func (y *asksYes) Gets(_ string, came time.Time) (bool, error) {
	y.came = append(y.came, came)
	return y.gets, y.broken
}

func (y *asksYes) Ask(address, by string, again bool) (LinkAnswer, string) {
	one := address + " by " + by
	if again {
		one += " again"
	}
	y.asked = append(y.asked, one)
	return y.answer, address
}

// organization is the forms of one organization of the hosted service, with the real pages.
type organization struct {
	t *testing.T
	h *AdminHandler
	s *store.Store
	r *chi.Mux
}

const elsewhere = "sam@elsewhere.example"

func anOrganization(t *testing.T, y *asksYes) organization {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	b := onTheService(&aPlan{now: time.Date(2027, 3, 11, 9, 0, 0, 0, time.UTC)})
	b.SecretKey, b.Templates, b.Nav, b.BaseURL = testSecretKey, allTemplates(t), s, "https://forms.example"
	h := &AdminHandler{Base: *b, Store: s, Limits: NoLimits{}, Webhook: &noopWebhookSender{}}
	if y != nil {
		h.Consents = y
	}
	r := chi.NewRouter()
	r.Post("/admin/forms/new", h.CreateForm)
	r.Get("/admin/forms/{id}/edit", h.EditFormPage)
	r.Post("/admin/forms/{id}/edit", h.EditForm)
	r.Post("/admin/forms/{id}/send-link", h.SendLink)
	return organization{t, h, s, r}
}

func (o organization) has(f store.Form) {
	o.t.Helper()
	if err := o.s.CreateForm(f); err != nil {
		o.t.Fatal(err)
	}
}

// as sends a request of ada in this role, with what is typed where there is something.
func (o organization) as(role roles.Role, path string, typed url.Values) *httptest.ResponseRecorder {
	o.t.Helper()
	method := http.MethodGet
	if typed != nil {
		method = http.MethodPost
	}
	req := httptest.NewRequest(method, path, strings.NewReader(typed.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	ctx := roles.With(auth.WithUser(req.Context(), access.User{ID: "ada"}), roles.As(role))
	o.r.ServeHTTP(w, req.WithContext(ctx))
	return w
}

// told is the notice that the next page of the organization has.
func (o organization) told(w *httptest.ResponseRecorder) string {
	d := nextPage(&o.h.Base, w)
	if d.Flash == nil {
		return ""
	}
	return d.Flash.Type + ": " + d.Flash.Message
}

// TestTheSettingsSayHowTheAddressStands, and offer the link only where one can help.
func TestTheSettingsSayHowTheAddressStands(t *testing.T) { // ORG-AC36, ORG-R20
	t.Parallel()
	const none, link = elsewhere + " gets no emails yet.", `action="/o/a/admin/forms/f/send-link"`
	needed := Consent{Address: elsewhere, Needed: true}
	for what, tc := range map[string]struct {
		is      Consent
		broken  error
		says    []string
		notSaid []string
	}{
		"it said yes, or is one of theirs": {is: Consent{Address: elsewhere}, notSaid: []string{none, link, "can&#39;t be read"}},
		"no link is out":                   {is: needed, says: []string{none, link, "Send the link<"}, notSaid: []string{"We sent a link", "Send the link again"}},
		"a link is out": {is: Consent{Address: elsewhere, Needed: true, LinkOut: true},
			says: []string{none, link, "We sent a link there.", "Until then they are only in the inbox.", "Send the link again<"}},
		"the last could not be sent": {is: Consent{Address: elsewhere, Needed: true, Failed: true},
			says: []string{none, link, "The link could not be sent. Try again."}, notSaid: []string{"We sent a link"}},
		"nothing can be sent there": {is: Consent{Address: elsewhere, Needed: true, Nowhere: true},
			says: []string{"No email can be sent to this address. Check that it is written in full."}, notSaid: []string{none, link, "Send the link"}},
		"it can't be read": {broken: errors.New("zz-disk"), notSaid: []string{none, link, "zz-disk"}},
	} {
		o := anOrganization(t, &asksYes{is: tc.is, broken: tc.broken})
		o.has(store.Form{ID: "f", Name: "Contact", EmailTo: elsewhere})
		w := o.as(roles.Owner, "/admin/forms/f/edit", nil)
		page := strings.ReplaceAll(w.Body.String(), "<wbr>", "")
		if w.Code != http.StatusOK {
			t.Fatalf("ORG-AC36 where %s it answers %d", what, w.Code)
		}
		for _, want := range tc.says {
			if !strings.Contains(page, want) {
				t.Errorf("ORG-AC36 where %s the settings do not say %q", what, want)
			}
		}
		for _, not := range tc.notSaid {
			if strings.Contains(page, not) {
				t.Errorf("ORG-AC36 where %s the settings say %q", what, not)
			}
		}
		if box, degraded := o.h.yesBox("f", elsewhere); degraded != (tc.broken != nil) || degraded && box != nil {
			t.Errorf("ORG-AC36 where %s the page is told that something is missing: %v, with the box %v", what, degraded, box)
		}
	}
	y := &asksYes{is: needed}
	if box, degraded := anOrganization(t, y).h.yesBox("f", ""); box != nil || degraded {
		t.Errorf("ORG-AC36 a form without an address has the notice %v", box)
	}
	if box, degraded := anOrganization(t, nil).h.yesBox("f", elsewhere); box != nil || degraded {
		t.Errorf("ORG-AC29 an install has the notice %v", box)
	}
}

// TestSavingAFormSaysWhatBecameOfTheLink, and never that one was sent which was not.
func TestSavingAFormSaysWhatBecameOfTheLink(t *testing.T) { // ORG-AC36, ORG-R20
	t.Parallel()
	for answer, words := range map[LinkAnswer][2]string{
		NoLink:       {"success", ""},
		LinkSent:     {"success", "We sent a link to " + elsewhere + "."},
		NoMoreLinks:  {"refused", "This address got its emails for today. Try again tomorrow."},
		LinkFailed:   {"error", "The link could not be sent. Try again."},
		TooManyLinks: {"refused", "Too many links were sent. Try again later."},
	} {
		y := &asksYes{answer: answer}
		o := anOrganization(t, y)
		o.has(store.Form{ID: "f", Name: "Contact"})
		typed := url.Values{"name": {"Contact"}, "email_to": {elsewhere}}
		saved := func(done string) string { return words[0] + ": " + strings.TrimSpace(done+" "+words[1]) }
		if got := o.told(o.as(roles.Owner, "/admin/forms/new", typed)); got != saved("Form created.") {
			t.Errorf("ORG-AC36 after a new form with the answer %d it says %q, want %q", answer, got, saved("Form created."))
		}
		if got := o.told(o.as(roles.Owner, "/admin/forms/f/edit", typed)); got != saved("Saved.") {
			t.Errorf("ORG-AC36 after a change with the answer %d it says %q, want %q", answer, got, saved("Saved."))
		}
		// The button: where there is nothing to say of a link, nothing is said.
		want := ""
		if words[1] != "" {
			want = words[0] + ": " + words[1]
		}
		w := o.as(roles.Owner, "/admin/forms/f/send-link", url.Values{"email_to": {"typed@other.example"}})
		if got := o.told(w); got != want || w.Code != http.StatusFound || w.Header().Get("Location") != "/o/a/admin/forms/f/edit" {
			t.Errorf("ORG-AC36 after the button with the answer %d it says %q at %d %s, want %q", answer, got, w.Code, w.Header().Get("Location"), want)
		}
		asked := strings.Join(y.asked, ", ")
		if want := elsewhere + " by ada, " + elsewhere + " by ada, " + elsewhere + " by ada again"; asked != want {
			t.Errorf("ORG-R20 links were asked for %s, want %s: the saved address, and only the button asks again", asked, want)
		}
	}
}

// TestNoLinkIsAskedForWithoutAnAddressOrAForm.
func TestNoLinkIsAskedForWithoutAnAddressOrAForm(t *testing.T) { // ORG-AC36, ORG-AC29
	t.Parallel()
	y := &asksYes{answer: LinkSent}
	o := anOrganization(t, y)
	o.has(store.Form{ID: "f", Name: "Contact"})
	if got := o.told(o.as(roles.Owner, "/admin/forms/f/edit", url.Values{"name": {"Contact"}})); got != "success: Saved." {
		t.Errorf("ORG-AC36 a form without an address is saved with %q", got)
	}
	if w := o.as(roles.Owner, "/admin/forms/nope/send-link", url.Values{}); w.Code != http.StatusNotFound {
		t.Errorf("ORG-AC36 the link of a form that is not there answers %d", w.Code)
	}
	if len(y.asked) != 0 {
		t.Errorf("ORG-AC36 links were asked for all the same: %q", y.asked)
	}
	install := anOrganization(t, nil)
	install.has(store.Form{ID: "f", Name: "Contact"})
	if got := install.told(install.as(roles.Owner, "/admin/forms/f/edit", url.Values{"name": {"Contact"}, "email_to": {elsewhere}})); got != "success: Saved." {
		t.Errorf("ORG-AC29 where nobody is asked a form is saved with %q", got)
	}
}

// TestAPagePromisesNoEmailThatDoesNotGo: what can't be read is no promise.
func TestAPagePromisesNoEmailThatDoesNotGo(t *testing.T) { // ORG-AC36, ORG-AC29
	t.Parallel()
	came := time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC)
	for what, tc := range map[string]struct {
		y    *asksYes
		want bool
	}{
		"it said yes before":     {&asksYes{gets: true}, true},
		"it did not":             {&asksYes{}, false},
		"it can't be read":       {&asksYes{broken: errors.New("zz")}, false},
		"it can't, and says yes": {&asksYes{gets: true, broken: errors.New("zz")}, false},
	} {
		if got := emailGoes(tc.y, elsewhere, came); got != tc.want || len(tc.y.came) != 1 || !tc.y.came[0].Equal(came) {
			t.Errorf("ORG-AC36 where %s an email is promised: %v; it was asked of %v", what, got, tc.y.came)
		}
	}
	if !emailGoes(nil, elsewhere, came) {
		t.Error("ORG-AC29 an install writes to whomever it is told, and the page says that it does not")
	}
}

// TestAnAddressThatCanNotBeReadIsNotCalledWrong: whether it was changed is not known.
func TestAnAddressThatCanNotBeReadIsNotCalledWrong(t *testing.T) { // ORG-AC36, T15-AC2
	t.Parallel()
	const old = "Sam <sam@elsewhere.example>, zz"
	saved := func() (string, error) { return old, nil }
	broken := errors.New("zz-disk")
	for what, tc := range map[string]struct {
		typed string
		was   func() (string, error)
		to    string
		wrong bool
		err   error
	}{
		"one address":                       {elsewhere, saved, elsewhere, false, nil},
		"none":                              {" ", saved, "", false, nil},
		"what an older version let through": {" " + old + " ", saved, old, false, nil},
		"another that is none":              {"sam, zz", saved, "sam, zz", true, nil},
		"one that is none, on a new form":   {old, nil, old, true, nil},
		"one that can't be compared":        {old, func() (string, error) { return "", broken }, old, false, broken},
	} {
		to, wrong, err := setup.Address(tc.typed, false, tc.was)
		if to != tc.to || wrong != tc.wrong || !errors.Is(err, tc.err) {
			t.Errorf("ORG-AC36 of %s it says %q, wrong: %v, %v; want %q, %v, %v", what, to, wrong, err, tc.to, tc.wrong, tc.err)
		}
	}
}
