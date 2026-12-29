package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// inside is the program behind the sign-in, without the backups: the shipped
// pages, the actions, and the two public addresses, on a data file. Who asks is
// always the first user, and a request never waits for a sign-in to be looked up.
type inside struct {
	t *testing.T
	s *store.Store
	r *chi.Mux
	// me is who asks, as the database has them.
	me         access.User
	as         roles.Role // of them in an organization, "" at an install
	limiter    *ratelimit.Limiter
	submit     *SubmitHandler
	quarantine *QuarantineHandler
	forms      *AdminHandler
	signup     *WaitlistSubmitHandler
	waitlists  *WaitlistHandler
}

func newInside(t *testing.T) *inside {
	t.Helper()
	return insideOf(t, dbfail.NewFile(t))
}

// newFilled is one with the rows of fill, which are made once and copied: a sweep
// has a set of its own for each page and action.
func newFilled(t *testing.T) (*inside, ids) {
	t.Helper()
	made.Do(func() {
		in := newInside(t)
		made.ids = in.fill()
		whole := filepath.Join(t.TempDir(), "whole.db")
		if _, err := in.s.DB().Exec("VACUUM INTO ?", whole); err != nil {
			t.Fatal(err)
		}
		made.file, made.err = os.ReadFile(whole)
	})
	if made.err != nil || len(made.file) == 0 {
		t.Fatalf("the rows of every test could not be made: %v", made.err)
	}
	address := dbfail.NewFile(t)
	path, _, _ := sqlfile.Parse(address)
	if err := os.WriteFile(path, made.file, 0o600); err != nil {
		t.Fatal(err)
	}
	return insideOf(t, address), made.ids
}

var made struct {
	sync.Once
	file []byte
	ids  ids
	err  error
}

func insideOf(t *testing.T, address string) *inside {
	t.Helper()
	s, err := store.New(address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	me, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	in := &inside{t: t, s: s, r: chi.NewRouter(), me: me, limiter: ratelimit.NewLimiter(1000, 1000, time.Now)}

	base := Base{Nav: s, Everyone: roles.Everything(), SecretKey: testSecretKey, BaseURL: "https://forms.example", Templates: allTemplates(t)}
	forms := &AdminHandler{Limits: NoLimits{}, Base: base, Store: s, Webhook: &noopWebhookSender{}}
	overview := &OverviewHandler{Base: base, Store: s, Limiter: in.limiter, RateBurst: 5, RatePerMinute: 6}
	quarantine := &QuarantineHandler{Limits: NoLimits{}, Base: base, Store: s, RetentionDays: 30, DefaultThreshold: 6}
	users := &UsersHandler{Base: base, Store: s}
	tokens := &TokensHandler{Base: base, Store: s, MCPEnabled: true, OAuthEnabled: true, TTLDays: 90}
	waitlists := &WaitlistHandler{Limits: NoLimits{}, Base: base, Store: s, Broadcaster: nopNotifier{}, Tries: 3}
	visitors := VisitorPages{Templates: base.Templates}
	submit := &SubmitHandler{Limits: NoLimits{}, Store: s, BaseURL: base.BaseURL, Screener: screen.New(100), DefaultThreshold: 6, Pages: visitors}
	signup := &WaitlistSubmitHandler{Limits: NoLimits{}, Store: s, BaseURL: base.BaseURL, Pages: visitors}

	in.submit, in.signup, in.quarantine, in.forms, in.waitlists = submit, signup, quarantine, forms, waitlists
	// What runs after an answer has ended before the file is closed and removed.
	submit.Work = new(underway.Work)
	quarantine.Work = submit.Work
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		submit.Work.Wait(ctx)
	})

	in.r.HandleFunc("/f/{formID}", visitors.NotAPost)
	in.r.Post("/f/{formID}", submit.Handle)
	in.r.Post("/w/{waitlistID}", signup.Handle)
	in.r.Group(func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := auth.WithUser(r.Context(), in.me)
				if in.as != "" {
					ctx = roles.With(ctx, roles.As(in.as))
				}
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
		r.Use(ReadableForm(base.Templates, "", "", func(string) bool { return false }))
		r.Get("/success", forms.Success)
		r.Get("/admin", overview.Page)
		r.Get("/admin/search", (&SearchHandler{Base: base, Store: s}).Page)

		r.Get("/admin/forms", forms.Dashboard)
		r.Get("/admin/forms/new", forms.NewFormPage)
		r.Post("/admin/forms/new", forms.CreateForm)
		r.Get("/admin/forms/{id}/edit", forms.EditFormPage)
		r.Post("/admin/forms/{id}/edit", forms.EditForm)
		r.Get("/admin/forms/{id}/spam", forms.SpamPage)
		r.Post("/admin/forms/{id}/delete", forms.DeleteForm)
		r.Get("/admin/forms/{id}", forms.FormDetail)
		r.Post("/admin/forms/{id}/read-all", forms.MarkAllRead)
		r.Post("/admin/forms/{id}/submissions/bulk-delete", forms.BulkDeleteSubmissions)
		r.Post("/admin/forms/{id}/test-webhook", forms.TestWebhook)
		r.Get("/admin/forms/{id}/export", forms.ExportCSV)
		r.Get("/admin/forms/{formID}/submissions/{subID}", forms.SubmissionDetail)
		r.Post("/admin/submissions/{id}/delete", forms.DeleteSubmission)

		r.Get("/admin/quarantine", quarantine.Page)
		r.Post("/admin/quarantine/{id}/restore", quarantine.Restore)
		r.Post("/admin/quarantine/{id}/report", quarantine.Report)
		r.Post("/admin/quarantine/delete", quarantine.Delete)
		r.Post("/admin/quarantine/picked", quarantine.Picked)
		r.Post("/admin/quarantine/empty", quarantine.Empty)
		r.Get("/admin/rules", quarantine.RulesPage)
		r.Post("/admin/rules", quarantine.AddRule)
		r.Post("/admin/rules/{id}/delete", quarantine.DeleteRule)

		r.Get("/admin/waitlists", waitlists.List)
		r.Get("/admin/waitlists/new", waitlists.NewPage)
		r.Post("/admin/waitlists/new", waitlists.Create)
		r.Get("/admin/waitlists/{id}/edit", waitlists.EditPage)
		r.Post("/admin/waitlists/{id}/edit", waitlists.Edit)
		r.Post("/admin/waitlists/{id}/delete", waitlists.Delete)
		r.Get("/admin/waitlists/{id}", waitlists.Detail)
		r.Get("/admin/waitlists/{id}/export", waitlists.ExportCSV)
		r.Post("/admin/waitlists/{id}/entries/{entryID}/delete", waitlists.DeleteEntry)
		r.Get("/admin/waitlists/{id}/broadcast", waitlists.BroadcastPage)
		r.Post("/admin/waitlists/{id}/broadcast", waitlists.CreateBroadcast)
		r.Get("/admin/waitlists/{id}/broadcasts/{bid}", waitlists.BroadcastDetail)

		r.Get("/admin/users", users.ListUsers)
		r.Get("/admin/users/new", users.NewUserPage)
		r.Post("/admin/users/new", users.CreateUser)
		r.Post("/admin/users/{id}/delete", users.DeleteUser)
		r.Get("/admin/account", users.AccountPage)
		r.Post("/admin/account/password", users.UpdatePassword)
		r.Get("/admin/tokens", tokens.Page)
		r.Get("/admin/tokens/new", tokens.NewPage)
		r.Post("/admin/tokens", tokens.Create)
		r.Post("/admin/tokens/{id}/delete", tokens.Delete)
		r.Post("/admin/tokens/grants/{id}/delete", tokens.RevokeGrant)
	})
	return in
}

// answered is one answer, with what the next page would be told.
type answered struct {
	code       int
	to         string // where it sends the browser
	body       string
	words      string // of the page
	kind, told string // the message for the next page
	header     http.Header
}

func (in *inside) do(r *http.Request) answered {
	in.t.Helper()
	w := httptest.NewRecorder()
	in.r.ServeHTTP(w, r)
	a := answered{code: w.Code, to: w.Header().Get("Location"), body: w.Body.String(), words: shownText(w.Body.String()), header: w.Header()}
	next := httptest.NewRequest("GET", "/", nil)
	for _, c := range w.Result().Cookies() {
		next.AddCookie(c)
	}
	a.kind, a.told = flash.Get(next, httptest.NewRecorder(), testSecretKey, "")
	wrong := wentWrong(a.code, a.to)
	if a.kind == "error" {
		wrong = "is told " + a.told
	}
	astcheck.Seen(in.t, 0, r.Method+" "+r.URL.Path, wrong)
	return a
}

func (in *inside) get(path string) answered {
	in.t.Helper()
	return in.do(httptest.NewRequest("GET", path, nil))
}

func (in *inside) post(path string, form url.Values) answered {
	in.t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return in.do(r)
}

// ids are the parts of an address that the database chooses.
type ids struct{ omar, token, app, rule string }

// fill puts something in every list there is, the oldest 10 days ago.
func (in *inside) fill() ids {
	t, s := in.t, in.s
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stored := func(_ store.Outcome, err error) {
		t.Helper()
		must(err)
	}
	must(s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: "https://hooks.example/a", WebhookFormat: "slack"}))
	must(s.CreateForm(store.Form{ID: "f2", Name: "Orders"}))
	// Half past an hour, so that "3 hours ago" stays so while a test runs.
	ago := func(hours int) time.Time {
		return time.Now().UTC().Add(-time.Duration(hours)*time.Hour - 30*time.Minute)
	}
	stored(s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{"name":"Ada","email":"ada@example.com","message":"The price list, please."}`, CreatedAt: ago(3)}, store.NoLimit()))
	stored(s.TakeSubmission(store.Submission{ID: "s2", FormID: "f1", RawData: `{"name":"Kenji","message":"About the price list."}`, CreatedAt: ago(2)}, store.NoLimit()))
	stored(s.TakeSubmission(store.Submission{ID: "s3", FormID: "f1", RawData: `{"name":"Zoe","message":"Thank you."}`, CreatedAt: ago(1)}, store.NoLimit()))
	signals := []store.SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 9}}
	for i, id := range []string{"h1", "h2", "h3"} {
		stored(s.TakeHeldSubmission(store.Submission{ID: id, FormID: "f2", RawData: `{"name":"Held ` + id + `","message":"[url=x]buy[/url]"}`, CreatedAt: ago(4 + i)}, 9, 6, signals, store.NoLimit()))
	}
	// It was held and is back, so it has the reasons too.
	stored(s.TakeHeldSubmission(store.Submission{ID: "was", FormID: "f1", RawData: `{"name":"Restored","message":"[url=x]"}`, CreatedAt: ago(200)}, 9, 6, signals, store.NoLimit()))
	_, err := s.ReleaseHeld([]string{"was"}, store.NoLimit())
	must(err)
	must(s.MarkRead("s1"))

	rule, err := s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "example.ru", "")
	must(err)
	_, err = s.AddFilterRule(screen.KindAllow, screen.TypeEmail, "ada@example.com", "a customer")
	must(err)
	_, err = s.AddFilterRule(screen.KindBlock, screen.TypeKeyword, "casino", "")
	must(err)

	must(s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch"}))
	must(s.CreateWaitlist(store.Waitlist{ID: "w2", Name: "Later"}))
	for _, name := range []string{"amir", "bea", "chen"} {
		_, err := s.TakeEntry(store.WaitlistEntry{ID: name, WaitlistID: "w1", Email: name + "@example.com", RawData: `{"name":"` + name + `"}`}, store.NoLimit())
		must(err)
	}
	_, err = s.BroadcastToWaitlist(store.Broadcast{ID: "b1", WaitlistID: "w1", Subject: "News", Body: "We open soon."}, nil)
	must(err)
	waiting, err := s.NextPendingDeliveries(10)
	must(err)
	for i, d := range waiting {
		if i == 0 {
			must(s.MarkDeliveryFailed(d.ID, "send mail: RCPT: 550 no such mailbox", 1))
			continue
		}
		must(s.MarkDeliverySent(d.ID))
	}
	must(s.MarkBroadcastDone("b1"))

	must(s.CreateUser("omar", "a long password"))
	omar, err := s.GetUserByUsername("omar")
	must(err)
	_, token, err := s.CreateAPIToken(in.me.ID, "Morning summary", []string{"read"}, []string{"f1"}, 0)
	must(err)
	pair := connect(t, s, in.me.ID, "Assistant", []string{"f1"})
	return ids{omar: omar.ID, token: token.ID, app: pair.GrantID, rule: rule.ID}
}
