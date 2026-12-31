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
			says: []string{none, link, "We sent a link there.", "Until then they are only in the inbox.", "Send the link again<"}, notSaid: []string{"You can ask again", "not asked again"}},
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

// What is said of an address that said no, by when it may be asked again.
const (
	itSaidNo   = elsewhere + " said no to these emails"
	itWaits    = itSaidNo + ". You can ask again on January 3, 14:32 UTC."
	askedThree = itSaidNo + ", and we asked three times since. It is not asked again."
)

// TestTheSettingsSayWhenAnAddressMayBeAskedAgain, and have a button only where it may be. A moment is
// said in UTC, and as a minute at which the button works.
func TestTheSettingsSayWhenAnAddressMayBeAskedAgain(t *testing.T) { // LCH-R19, LCH-AC18, E41
	t.Parallel()
	const at, weSent = `action="/o/a/admin/forms/f/send-link"`, "We sent a link there. Once somebody says yes, new messages go there too. Until then they are only in the inbox."
	when := time.Date(2027, 1, 3, 14, 32, 0, 0, time.UTC)
	for what, tc := range map[string]struct {
		is      Consent // of an address that said no
		says    []string
		notSaid []string
	}{
		"it may be asked":                         {Consent{}, []string{itSaidNo + ".", at, "Send the link<"}, []string{"You can ask again", "It is not asked again", "gets no emails yet"}},
		"it waits":                                {Consent{AskAgain: when}, []string{itWaits}, []string{at, "Send the link", "gets no emails yet", "three times"}},
		"it waits until a part of a minute":       {Consent{AskAgain: when.Add(-40 * time.Second)}, []string{itWaits}, []string{at, "Send the link"}},
		"it waits, by the clock of another place": {Consent{AskAgain: when.In(time.FixedZone("zz", -11*3600))}, []string{itWaits}, []string{at, "Send the link"}},
		"it is asked no more":                     {Consent{NeverAgain: true}, []string{askedThree}, []string{at, "Send the link", "You can ask again", "gets no emails yet"}},
		"a link is out, and it may be asked":      {Consent{LinkOut: true}, []string{elsewhere + " gets no emails yet.", weSent, at, "Send the link again<"}, []string{"said no", "You can ask again", "not asked again"}},
		"a link is out, and it waits": {Consent{LinkOut: true, AskAgain: when}, []string{elsewhere + " gets no emails yet.", weSent + " You can ask again on January 3, 14:32 UTC."},
			[]string{at, "Send the link", "said no", "not asked again"}},
		"the last link is out": {Consent{LinkOut: true, NeverAgain: true}, []string{elsewhere + " gets no emails yet.", weSent + " It is not asked again after this."},
			[]string{at, "Send the link", "said no", "You can ask again"}},
		// What was refused does not count, but it is not known of every link that it was.
		"the last could not be sent":                          {Consent{Failed: true}, []string{itSaidNo + ".", "The link could not be sent. Try again.", at, "Send the link<"}, nil},
		"the last could not be sent, and it waits":            {Consent{Failed: true, AskAgain: when}, []string{itWaits}, []string{at, "Send the link", "Try again."}},
		"the last could not be sent, and it is asked no more": {Consent{Failed: true, NeverAgain: true}, []string{askedThree}, []string{at, "Send the link", "Try again."}},
	} {
		tc.is.Address, tc.is.Needed, tc.is.SaidNo = elsewhere, true, true
		o := anOrganization(t, &asksYes{is: tc.is})
		o.has(store.Form{ID: "f", Name: "Contact", EmailTo: elsewhere})
		w := o.as(roles.Owner, "/admin/forms/f/edit", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("LCH-R19 where %s it answers %d", what, w.Code)
		}
		page := strings.ReplaceAll(w.Body.String(), "<wbr>", "")
		for _, want := range tc.says {
			if !strings.Contains(page, want) {
				t.Errorf("LCH-R19 where %s the settings do not say %q", what, want)
			}
		}
		for _, not := range tc.notSaid {
			if strings.Contains(page, not) {
				t.Errorf("LCH-R19 where %s the settings say %q", what, not)
			}
		}
	}
}

// TestAButtonThatSendsNothingSaysWhy: one that a page had which was open since, or a request by hand.
func TestAButtonThatSendsNothingSaysWhy(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	saidNo := Consent{Address: elsewhere, Needed: true, SaidNo: true, LinkOut: true}
	waits, never := saidNo, saidNo
	waits.AskAgain, never.NeverAgain = time.Date(2027, 1, 3, 14, 31, 20, 0, time.UTC), true
	for what, tc := range map[string]struct {
		y    asksYes
		want string // or "" for any that promises nothing
		none bool   // it may say nothing, as where no link is due
	}{
		"while it waits":             {asksYes{is: waits}, "refused: " + itWaits, false},
		"once it is asked no more":   {asksYes{is: never}, "refused: " + askedThree, false},
		"and why can't be read":      {asksYes{broken: errors.New("zz-disk")}, "", false},
		"and it said yes by now":     {asksYes{is: Consent{Address: elsewhere}}, "", true},
		"and it may be asked by now": {asksYes{is: saidNo}, "", false},
	} {
		tc.y.answer = NotAskedNow
		o := anOrganization(t, &tc.y)
		o.has(store.Form{ID: "f", Name: "Contact", EmailTo: elsewhere})
		w := o.as(roles.Owner, "/admin/forms/f/send-link", url.Values{})
		got := o.told(w)
		if w.Code != http.StatusFound || w.Header().Get("Location") != "/o/a/admin/forms/f/edit" {
			t.Errorf("LCH-R19 the button %s leads to %d %s, want the settings", what, w.Code, w.Header().Get("Location"))
		}
		if tc.want != "" && got != tc.want {
			t.Errorf("LCH-R19 the button %s says %q, want %q", what, got, tc.want)
		}
		if got == "" && !tc.none || strings.HasPrefix(got, "success") || strings.Contains(got, "We sent") || strings.Contains(got, "zz-disk") || strings.Contains(got, "January 1") {
			t.Errorf("LCH-R19 the button %s says %q, want that no link went, and nothing that is not so", what, got)
		}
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
