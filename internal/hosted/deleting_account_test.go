package hosted

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Somebody deletes their account (T30 of phase 3), against the pages alone: what the question
// says, whose password is taken, and what happens at the same moment. A whole program is asked the
// same in hosted_deleting_test.go.

const (
	goodbye   = "/admin/account/delete"
	noWayBack = "This can't be undone."
	itIsGone  = "Your account is deleted"
)

// leaver is Acme with Mia signed in, who may delete her account.
type leaver struct {
	*team
	left [][]string // whose forms are seen to afterwards, for each account that was deleted
}

func newLeaver(t *testing.T) *leaver {
	t.Helper()
	o := &leaver{team: newTeam(t)}
	o.a.Left = func(organizations []string) { o.left = append(o.left, organizations) }
	o.a.Open = func(_ context.Context, id string, do func(*orgs.Org) error) error {
		if id != o.id {
			return errors.New("open " + id + ": there is no place")
		}
		return do(&orgs.Org{ID: id, Store: o.forms})
	}
	signedIn := o.r.With(auth.RequireAuth(o.main, "", nil))
	signedIn.Get(goodbye, o.a.AskDelete(o.a.BareQuestion))
	signedIn.Post(goodbye, o.a.Delete(o.a.BareQuestion))
	o.as(o.mia)
	return o
}

// question is what somebody reads who asks to delete their account.
func (o *leaver) question() string {
	o.t.Helper()
	code, page := o.ask("GET", goodbye, nil)
	if code != http.StatusOK {
		o.t.Errorf("PAY-AC38 the question is answered %d", code)
	}
	return seen(page)
}

// deletes sends a password from the browser, which keeps its cookies as they are.
func (o *leaver) deletes(password string) *httptest.ResponseRecorder {
	return o.sends("203.0.113.1", "POST", goodbye, typing(password))
}

// there says whether somebody has an account.
func (o *leaver) there(u access.User) bool {
	o.t.Helper()
	_, err := o.main.Main.GetUserByID(u.ID)
	if err != nil && !errors.Is(err, service.ErrNotFound) {
		o.t.Fatal(err)
	}
	return err == nil
}

// isGone says whether an answer leads to the page that says so.
func isGone(w *httptest.ResponseRecorder) bool {
	return w.Code == http.StatusFound && w.Header().Get("Location") == "/account/deleted"
}

// TestTheQuestionSaysWhatIsLeftInOneSentence: none, one, two and three organizations, then the
// forms that will write to nobody, and last that there is no way back. An organization that can't
// be opened just then is named, and its forms are not.
func TestTheQuestionSaysWhatIsLeftInOneSentence(t *testing.T) { // PAY-AC38, ORG-D15
	t.Parallel()
	const tokens, forms = ", and your access tokens stop working.", " Your address is taken off hers and too, which then send no email. "
	o := newLeaver(t)
	more := func(name, owner string) {
		t.Helper()
		jon := o.account(owner + "@people.example")
		one, err := o.main.CreateOrganization(name, jon.ID)
		o.must(err)
		o.must(joins(o.main.Main, one.ID, jon, o.mia))
		_, err = o.main.DB().Exec("UPDATE members SET since = datetime('now', '+' || (SELECT count(*) FROM organizations) || ' days') WHERE organization_id = ?", one.ID)
		o.must(err)
	}
	says := func(want string) {
		t.Helper()
		if got := o.question(); !strings.Contains(got, "Delete your account? "+want+" Your password") {
			t.Errorf("PAY-AC38 the question reads\n%s, want\n%s", got, want)
		}
	}
	says("You leave Acme" + tokens + forms + noWayBack)
	more("Boxworks", "ben")
	says("You leave Acme and Boxworks" + tokens + forms + noWayBack)
	more("Harbour <b>", "jon")
	says("You leave Acme, Boxworks and Harbour <b>" + tokens + forms + noWayBack)
	_, err := o.forms.DB().Exec(support.NoEmail + " AND form_id = 'too'")
	o.must(err)
	says("You leave Acme, Boxworks and Harbour <b>" + tokens + " Your address is taken off hers, which then sends no email. " + noWayBack)
	_, err = o.main.DB().Exec("DELETE FROM members WHERE user_id = ?", o.mia.ID)
	o.must(err)
	says(noWayBack)
}

// TestAnOnlyOwnerIsAskedForNoPassword, and tells nobody by the answer whether one is right: they
// read what to do first, for each organization, and no try of theirs is counted.
func TestAnOnlyOwnerIsAskedForNoPassword(t *testing.T) { // PAY-AC38, PAY-R22, ORG-AC7
	t.Parallel()
	o := newLeaver(t)
	o.as(o.ada)
	_, page := o.ask("GET", goodbye, nil)
	if says := seen(page); !strings.Contains(says, "Acme needs an owner first") || strings.Contains(says, noWayBack) || strings.Contains(page, `name="password"`) ||
		!strings.Contains(page, `href="/o/`+o.id+`/admin/members"`) {
		t.Errorf("PAY-AC38 the only owner reads %q", says)
	}
	for n := range 2 * wrongForEmail {
		typed := "not hers at all"
		if n%2 == 0 {
			typed = theirPassword
		}
		w := o.deletes(typed)
		if w.Code != http.StatusOK || seen(w.Body.String()) != seen(page) {
			t.Fatalf("PAY-AC38 the only owner who types %q is answered %d, another page than the question", typed, w.Code)
		}
	}
	if !o.there(o.ada) || len(o.left) != 0 {
		t.Error("PAY-AC38 the only owner's account is deleted")
	}
	if w := o.sends("203.0.113.1", "POST", "/admin/login", url.Values{"username": {o.ada.Username}, "password": {theirPassword}}); w.Code != http.StatusFound && w.Code != http.StatusSeeOther {
		t.Errorf("ORG-AC7 what was typed there is counted: signing in is answered %d", w.Code)
	}
	// With a second owner they are asked as anybody.
	o.must(o.main.SetRole(o.id, o.mia.ID, service.Owner, o.ada.ID))
	if says := o.question(); !strings.Contains(says, "You leave Acme") {
		t.Errorf("PAY-AC38 one of two owners reads %q", says)
	}
}

// TestAWrongPasswordIsCountedWithThoseOfSigningIn: nothing typed is none. After the last try the
// right one is refused too, here and at the sign-in, until the wait is over.
func TestAWrongPasswordIsCountedWithThoseOfSigningIn(t *testing.T) { // PAY-AC38, ORG-AC7
	t.Parallel()
	o := newLeaver(t)
	is := func(when, typed string, status int, words string) {
		t.Helper()
		w := o.deletes(typed)
		says := seen(w.Body.String())
		if w.Code != status || !strings.Contains(says, words) || !strings.Contains(says, "You leave Acme") || !strings.Contains(says, "Your address is taken off hers and too") {
			t.Errorf("PAY-AC38 %s it is answered %d, %q; want %d with %q and the question", when, w.Code, says, status, words)
		}
		if strings.Contains(w.Body.String(), "not hers") {
			t.Errorf("PAY-AC38 %s the page has what was typed in it", when)
		}
		if !o.there(o.mia) {
			t.Fatalf("PAY-AC38 %s the account is deleted", when)
		}
	}
	for range 2 * wrongForEmail {
		is("with nothing typed", "", http.StatusOK, handler.NotCurrentPassword)
	}
	for range wrongFromPlace {
		is("with a wrong one", "not hers at all", http.StatusOK, handler.NotCurrentPassword)
	}
	is("with the right one, too late", theirPassword, http.StatusTooManyRequests, handler.TooManyTries)
	if o.signsInHere(o.mia.Username) {
		t.Error("ORG-AC7 tries here are not counted with those of signing in")
	}
	o.later(lockout + time.Minute)
	if w := o.deletes(theirPassword); !isGone(w) || o.there(o.mia) {
		t.Errorf("PAY-AC38 after the wait the right one is answered %d", w.Code)
	}
}

// signsInHere says whether the right password opens an account from the place of these pages.
func (o *leaver) signsInHere(email string) bool {
	w := o.sends("203.0.113.1", "POST", "/admin/login", url.Values{"username": {email}, "password": {theirPassword}})
	return slices.ContainsFunc(w.Result().Cookies(), func(c *http.Cookie) bool { return c.Name == auth.CookieName && c.Value != "" })
}

// TestADeletedAccountLeavesNothingInTheBrowser: the page says that it is gone, to this browser
// alone, and the forms of each organization are seen to.
func TestADeletedAccountLeavesNothingInTheBrowser(t *testing.T) { // PAY-AC38, PAY-AC39
	t.Parallel()
	o := newLeaver(t)
	o.jar[passCookie] = "a count of her own"
	w := o.deletes(theirPassword)
	if !isGone(w) || o.there(o.mia) || !o.there(o.ada) {
		t.Fatalf("PAY-AC38 it is answered %d to %q; her account is there: %v, Ada's: %v", w.Code, w.Header().Get("Location"), o.there(o.mia), o.there(o.ada))
	}
	for _, name := range []string{auth.CookieName, passCookie} {
		if !slices.ContainsFunc(w.Result().Cookies(), func(c *http.Cookie) bool { return c.Name == name && c.Value == "" && c.MaxAge < 0 }) {
			t.Errorf("PAY-AC38 the browser keeps its cookie %s: %v", name, w.Result().Cookies())
		}
	}
	if w.Header().Get("Clear-Site-Data") != `"cache"` {
		t.Error("PAY-AC38 the browser keeps the pages it has seen")
	}
	if len(o.left) != 1 || !slices.Equal(o.left[0], []string{o.id}) {
		t.Errorf("PAY-AC39 the forms of %q are seen to, want those of Acme", o.left)
	}
	o.then("/account/deleted", nil, http.StatusFound) // of another browser
	for _, c := range w.Result().Cookies() {
		o.jar[c.Name] = c.Value
	}
	o.then("/account/deleted", nil, http.StatusOK, itIsGone, "You are signed out everywhere.")
}

// TestWhatHappensAsTheAccountIsDeleted: somebody else, or she herself in another tab, is quicker
// than the button, right before the password is compared or right after it.
func TestWhatHappensAsTheAccountIsDeleted(t *testing.T) { // PAY-AC38, ORG-R8
	t.Parallel()
	goes := func(o *leaver) {
		mia, err := o.main.Main.CheckPassword(o.mia.Username, theirPassword)
		o.must(err)
		o.must(o.main.Main.DeleteAccount(mia))
	}
	for what, tt := range map[string]struct {
		before, after func(o *leaver)
		says          string // "" is that it is gone
		there         bool
	}{
		"another tab, before": {before: goes},
		"another tab, after":  {after: goes},
		"she has another password by now": {after: func(o *leaver) {
			_, err := o.main.DB().Exec("UPDATE users SET password = password || 'x' WHERE id = ?", o.mia.ID)
			o.must(err)
		}, says: handler.NotCurrentPassword, there: true},
		"she is the only owner by now": {after: func(o *leaver) {
			o.must(o.main.SetRole(o.id, o.mia.ID, service.Owner, o.ada.ID))
			o.must(o.main.RemoveMember(o.id, o.ada.ID, o.ada.ID))
		}, says: "Acme needs an owner first", there: true},
		"the address is somebody else's by now": {before: func(o *leaver) { // whose password is the same
			_, err := o.main.DB().Exec("UPDATE users SET username = 'moved@people.example' WHERE id = ?", o.mia.ID)
			o.must(err)
			o.account(o.mia.Username)
		}, says: handler.NotCurrentPassword, there: true},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newLeaver(t)
			if tt.after != nil {
				o.main.after = map[string]func(){"CheckPassword": func() { tt.after(o) }}
			}
			var w *httptest.ResponseRecorder
			o.before("CheckPassword", func() error {
				if tt.before != nil {
					tt.before(o)
				}
				return nil
			}, func() { w = o.deletes(theirPassword) })
			if gone := tt.says == ""; isGone(w) != gone || !gone && (w.Code != http.StatusOK || !strings.Contains(seen(w.Body.String()), tt.says)) {
				t.Errorf("PAY-AC38 it is answered %d %q, want %q", w.Code, seen(w.Body.String()), tt.says)
			}
			if _, err := o.main.GetUserByUsername(o.mia.Username); strings.HasPrefix(what, "the address") && err != nil {
				t.Errorf("PAY-AC38 the account of whoever has the address now is deleted: %v", err)
			}
			if o.there(o.mia) != tt.there || len(o.left) != 0 {
				t.Errorf("PAY-AC38 her account is there: %v, and the forms of %q are seen to by this press", o.there(o.mia), o.left)
			}
		})
	}
}

// TestAnAccountIsWholeOrGoneWhateverIsRefused: each question that the pages have of the main
// database is refused in turn. Whoever reads that their account is deleted has none, whoever reads
// anything else has it still, and trouble with the database is never called a wrong password.
func TestAnAccountIsWholeOrGoneWhateverIsRefused(t *testing.T) { // PAY-AC39, E15
	t.Parallel()
	for what, typed := range map[string]string{"the right password": theirPassword, "a wrong one": "not hers at all"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newLeaver(t)
			kept, q := dbfail.Keep(t, o.main.DB()), dbfail.Watch(t, o.main.DB())
			var w *httptest.ResponseRecorder
			n := q.EachAloneOf(t, 0, 1, func() { o.left = nil; w = o.deletes(typed) }, func(refused string) {
				q.Unwatched(func() {
					says := seen(w.Body.String())
					there := o.there(o.mia)
					seenTo := len(o.left) == 1 && slices.Equal(o.left[0], []string{o.id})
					if there == isGone(w) || there == seenTo || there && len(o.left) > 0 {
						t.Errorf("PAY-AC39 %s the account is there: %v, it is answered %d %q, and the forms of %q are seen to", refused, there, w.Code, says, o.left)
					}
					if said := strings.Contains(says, handler.NotCurrentPassword); said && typed == theirPassword {
						t.Errorf("E15 %s the right password is called wrong", refused)
					}
					if w.Code >= 500 && strings.Contains(w.Body.String(), dbfail.Word) {
						t.Errorf("E15 %s the page has the reason in it: %q", refused, says)
					}
					kept.Back()
					o.later(2 * lockout) // or the tries are used up
				})
			})
			if n < 5 { // the session, whose only owner, the organizations, the password, and the account itself
				t.Errorf("it asks %d questions, so this looks past most of them", n)
			}
		})
	}
}

// TestAnAccountThatIsGoneHasNoWrongPassword, also where the database can't say that it is gone.
func TestAnAccountThatIsGoneHasNoWrongPassword(t *testing.T) { // PAY-AC38, E15
	t.Parallel()
	o := newLeaver(t)
	mia, err := o.main.Main.CheckPassword(o.mia.Username, theirPassword)
	o.must(err)
	kept, q := dbfail.Keep(t, o.main.DB()), dbfail.Watch(t, o.main.DB())
	var w *httptest.ResponseRecorder
	met := 0
	q.EachAloneOf(t, 0, 1, func() {
		o.a.Store = &moment{people: o.main, call: "CheckPassword", before: func() error {
			met++
			q.Unwatched(func() { o.must(o.main.Main.DeleteAccount(mia)) }) // in another tab
			return nil
		}}
		w = o.deletes(theirPassword)
	}, func(refused string) {
		if says := seen(w.Body.String()); strings.Contains(says, handler.NotCurrentPassword) || w.Code == http.StatusOK {
			t.Errorf("PAY-AC38 %s, and the account gone since, it is answered %d %q", refused, w.Code, says)
		}
		q.Unwatched(func() { kept.Back(); o.later(2 * lockout) })
	})
	if met == 0 || !isGone(w) {
		t.Errorf("PAY-AC38 with nothing refused it is answered %d; the account went %d times", w.Code, met)
	}
}

// TestTheQuestionIsNoShorterInTrouble: with any question of it refused it is the whole one, but for
// the forms, or it says that something went wrong. It never names fewer organizations.
func TestTheQuestionIsNoShorterInTrouble(t *testing.T) { // PAY-AC38, E15
	t.Parallel()
	o := newLeaver(t)
	const short = "You leave Acme, and your access tokens stop working. "
	whole := short + "Your address is taken off hers and too, which then send no email. " + noWayBack
	q := dbfail.Watch(t, o.main.DB())
	var w *httptest.ResponseRecorder
	asked := 0
	q.EachAloneOf(t, 0, 1, func() { w = o.sends("203.0.113.1", "GET", goodbye, nil) }, func(refused string) {
		says := seen(w.Body.String())
		if w.Code == http.StatusOK {
			if asked++; !strings.Contains(says, whole) && !strings.Contains(says, short+noWayBack) {
				t.Errorf("PAY-AC38 %s the question reads %q", refused, says)
			}
		} else if w.Code < 500 || strings.Contains(says, "Delete your account?") {
			t.Errorf("E15 %s it is answered %d %q", refused, w.Code, says)
		}
	})
	if asked == 0 {
		t.Error("PAY-AC38 the question is asked with no question of the forms refused: this looks past it")
	}
}
