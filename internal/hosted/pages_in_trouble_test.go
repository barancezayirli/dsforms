package hosted

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
)

// The pages of an organization, of its people and of an invite, with one question of theirs after
// another refused by the main database (E15). A page that says less than there is would be read as
// the truth, and a deed that is said to have failed would be done twice.

// inTrouble is Acme with a further organization that Mia is in, an invite that waits in it, and
// one of Harbour that waits for Mia.
func inTrouble(t *testing.T) (o *team, waits service.Invite) {
	t.Helper()
	o = newTeam(t)
	jon := o.account("jon@people.example")
	for _, name := range []string{"Boxworks", "Harbour"} {
		one, err := o.main.CreateOrganization(name, jon.ID)
		o.must(err)
		if name == "Boxworks" {
			o.must(joins(o.main.Main, one.ID, jon, o.mia))
			_, err := o.main.DB().Exec("UPDATE organizations SET made_by = '' WHERE id = ?", one.ID) // or he makes no other
			o.must(err)
			continue
		}
		_, waits, err = o.main.CreateInvite(service.Invite{Organization: one.ID, Email: o.mia.Username, Role: service.Admin, By: jon.ID, Until: o.now().Add(inviteLife)})
		o.must(err)
	}
	o.invited("ivy@people.example", service.Admin)
	o.r.With(auth.RequireAuth(o.main, "", nil)).Get("/naming", o.a.NoOrganization)
	return o, waits
}

// refusedInTurn does one thing again and again, each time with another of its questions refused,
// and gives check who asked it. What the front door of these tests asks (newTeam) is left out: the
// program has another one.
func refusedInTurn(t *testing.T, q *dbfail.Queries, do func(), check func(refused string)) {
	t.Helper()
	q.OfTheRequestAlone()
	pages := 0
	for n := 1; ; n++ {
		if asked := q.During(func(at int) bool { return at == n }, do); asked < n {
			break
		}
		who := q.Who()[n-1]
		if strings.Contains(who, "newTeam") {
			continue
		}
		pages++
		check(fmt.Sprintf("with question %d refused, of %s,", n, who))
	}
	if pages == 0 {
		t.Error("E15 no question of the page was refused, so this tests nothing")
	}
}

// TestAPageIsWholeOrSaysThatSomethingWentWrong, whichever of its questions is refused. Where it is
// the frame around it that asks, the page is whole and says that something is missing.
func TestAPageIsWholeOrSaysThatSomethingWentWrong(t *testing.T) { // E15, ORG-AC8, ORG-AC10, ORG-AC11
	t.Parallel()
	const missing = "Some data could not be loaded, so counts here may be wrong or missing. Try again in a moment. "
	for what, tt := range map[string]struct {
		mia  bool
		path func(o *team, waits service.Invite) string
		has  string
	}{
		"the settings":             {false, func(o *team, _ service.Invite) string { return o.at("/organization") }, "You are the owner."},
		"the settings of a member": {true, func(o *team, _ service.Invite) string { return o.at("/organization") }, "Leave Acme?"},
		"the people":               {false, func(o *team, _ service.Invite) string { return o.at("/members") }, "ivy@people.example"},
		"whom to invite":           {false, func(o *team, _ service.Invite) string { return o.at("/members/invite") }, "Send invite"},
		"a further organization":   {false, func(o *team, _ service.Invite) string { return o.at("/organizations/new") }, freeOne},
		"an invite":                {true, func(_ *team, waits service.Invite) string { return "/invite?id=" + waits.ID }, "Join Harbour?"},
		"the name of a first one":  {true, func(*team, service.Invite) string { return "/naming" }, "Harbour"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o, waits := inTrouble(t)
			if tt.mia {
				o.as(o.mia)
			}
			path := tt.path(o, waits)
			gets := func() *httptest.ResponseRecorder { return o.sends("203.0.113.1", "GET", path, nil) }
			whole := gets()
			if whole.Code != http.StatusOK || !strings.Contains(plainly(whole.Body.String()), tt.has) {
				t.Fatalf("E15 with nothing refused it is answered %d without %q: %s", whole.Code, tt.has, seen(whole.Body.String()))
			}
			var w *httptest.ResponseRecorder
			refusedInTurn(t, dbfail.Watch(t, o.main.DB()), func() { w = gets() }, func(refused string) {
				body := w.Body.String()
				same := body == whole.Body.String() || strings.Replace(seen(body), missing, "", 1) == seen(whole.Body.String()) && strings.Contains(seen(body), missing)
				if w.Code < 500 && (w.Code != http.StatusOK || !same) || strings.Contains(body, dbfail.Word) {
					t.Errorf("E15 %s it is answered %d %q", refused, w.Code, seen(body))
				}
			})
		})
	}
}

// TestADeedIsSaidToBeDoneWhereItIsDone, whichever question is refused on the way: whoever reads
// that something went wrong finds everything as it was, and can do it again.
func TestADeedIsSaidToBeDoneWhereItIsDone(t *testing.T) { // E15, ORG-AC8, ORG-AC10 to ORG-AC14
	t.Parallel()
	for what, tt := range map[string]struct {
		as   func(o *team) access.User
		path func(o *team, waits service.Invite) string
		form url.Values
		done string // a question that is true once it is done
	}{
		"another name": {path: func(o *team, _ service.Invite) string { return o.at("/organization") }, form: url.Values{"name": {"Acme Two"}},
			done: "EXISTS (SELECT 1 FROM organizations WHERE name = 'Acme Two')"},
		"another role": {path: func(o *team, _ service.Invite) string { return o.at("/members/" + o.mia.ID + "/role") }, form: url.Values{"role": {"admin"}},
			done: "EXISTS (SELECT 1 FROM members WHERE role = 'admin')"},
		"a removal": {path: func(o *team, _ service.Invite) string { return o.at("/members/" + o.mia.ID + "/remove") }, form: nothing,
			done: "(SELECT count(*) FROM members WHERE organization_id = (SELECT id FROM organizations WHERE name = 'Acme')) = 1"},
		"leaving": {as: func(o *team) access.User { return o.mia }, path: func(o *team, _ service.Invite) string { return o.at("/organization/leave") }, form: nothing,
			done: "(SELECT count(*) FROM members WHERE organization_id = (SELECT id FROM organizations WHERE name = 'Acme')) = 1"},
		"an invite": {path: func(o *team, _ service.Invite) string { return o.at("/members/invite") }, form: url.Values{"email": {"kim@people.example"}, "role": {"member"}},
			done: "EXISTS (SELECT 1 FROM invites WHERE email LIKE 'kim%')"},
		"an invite taken back": {path: func(o *team, _ service.Invite) string {
			return o.at("/members/invites/" + o.waiting("ivy@people.example") + "/back")
		}, form: nothing,
			done: "NOT EXISTS (SELECT 1 FROM invites WHERE email = 'ivy@people.example')"},
		"a yes to an invite": {as: func(o *team) access.User { return o.mia }, path: func(*team, service.Invite) string { return "/invite" }, form: url.Values{"do": {"join"}},
			done: "(SELECT count(*) FROM members WHERE organization_id = (SELECT id FROM organizations WHERE name = 'Harbour')) = 2"},
		"a no to an invite": {as: func(o *team) access.User { return o.mia }, path: func(*team, service.Invite) string { return "/invite" }, form: url.Values{"do": {"no"}},
			done: "NOT EXISTS (SELECT 1 FROM invites WHERE email = 'mia@people.example' COLLATE NOCASE)"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o, waits := inTrouble(t)
			if tt.as != nil {
				o.as(tt.as(o))
			}
			path := tt.path(o, waits)
			form := url.Values{"id": {waits.ID}}
			for name, values := range tt.form {
				form[name] = values
			}
			isDone := func() (done bool) {
				o.must(o.main.DB().QueryRow("SELECT " + tt.done).Scan(&done))
				return done
			}
			if isDone() {
				t.Fatal("E15 it is done before anybody did it, so this tests nothing")
			}
			kept, q := dbfail.Keep(t, o.main.DB()), dbfail.Watch(t, o.main.DB())
			var w *httptest.ResponseRecorder
			round := 0
			presses := func() { // as if nobody had yet
				q.Unwatched(kept.Back)
				o.a.mu.Lock()
				clear(o.a.used)
				o.a.mu.Unlock()
				if round++; form.Has("email") {
					form.Set("email", fmt.Sprintf("kim%d@people.example", round)) // or it is one too many to one address
				}
				w = o.sends("203.0.113.1", "POST", path, form)
			}
			refusedInTurn(t, q, presses, func(refused string) {
				q.Unwatched(func() {
					done := isDone()
					if failed := w.Code >= 500 || strings.Contains(w.Body.String(), "Your changes were not saved. Try again."); failed == done {
						t.Errorf("E15 %s it is done: %v, and it is answered %d to %q: %s", refused, done, w.Code, w.Header().Get("Location"), seen(w.Body.String()))
					}
					if strings.Contains(w.Body.String(), dbfail.Word) {
						t.Errorf("E15 %s the page has the reason in it", refused)
					}
				})
			})
			if presses(); !isDone() {
				t.Error("E15 once nothing is refused it is not done")
			}
		})
	}
}
