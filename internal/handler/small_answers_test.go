package handler

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/store"
)

// Home shows the period that was picked, and 30 days when none of its own was.
func TestHomeShowsThePeriodThatIsPicked(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newFilled(t)
	for asked, want := range map[string]int{"": 30, "?range=7": 7, "?range=30": 30, "?range=90": 90, "?range=8": 30, "?range=0": 30, "?range=-7": 30, "?range=all": 30} {
		a := in.get("/admin" + asked)
		if picked := fmt.Sprintf(`href="/admin?range=%d" aria-current="true"`, want); a.code != 200 || strings.Count(a.body, `aria-current="true"`) != 1 || !strings.Contains(a.body, picked) {
			t.Errorf("T15-AC2 %q: %d, and %d days are not what is picked", asked, a.code, want)
		}
	}
}

// Somebody who has just started is shown how to begin, and not figures of nothing.
func TestHomeOfANewInstanceSaysHowToBegin(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	steps := func() bool { return strings.Contains(in.get("/admin").body, `<ol class="steps">`) }
	if a := in.get("/admin"); !steps() || strings.Contains(a.words, "on this instance") {
		t.Errorf("T15-AC2 the first day has no steps, or counts nothing: %s", a.words)
	}
	if err := in.s.CreateWaitlist(store.Waitlist{ID: "w", Name: "Launch"}); err != nil {
		t.Fatal(err)
	}
	if steps() {
		t.Error("T15-AC2 with a waitlist it still says how to begin")
	}
}

func TestTheGreetingFollowsTheClock(t *testing.T) { // T15-AC2
	t.Parallel()
	for clock, want := range map[string]string{"00:00": "Good morning", "11:59": "Good morning", "12:00": "Good afternoon", "17:59": "Good afternoon", "18:00": "Good evening", "23:59": "Good evening"} {
		at, err := time.Parse("15:04", clock)
		if err != nil {
			t.Fatal(err)
		}
		if got := greeting(at); got != want {
			t.Errorf("T15-AC2 at %s: %q, want %q", clock, got, want)
		}
	}
}

// A search shows the newest matches, and says when there are more than it shows.
func TestASearchSaysWhenThereIsMore(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	if err := in.s.CreateForm(store.Form{ID: "f", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	fill := func(from, to int) {
		for i := from; i < to; i++ {
			if _, err := in.s.TakeSubmission(store.Submission{ID: fmt.Sprint("m", i), FormID: "f", RawData: `{"message":"apples"}`}, store.NoLimit()); err != nil {
				t.Fatal(err)
			}
		}
	}
	shown := func() (int, answered) {
		a := in.get("/admin/search?q=+apples+")
		return strings.Count(a.body, "/admin/forms/f/submissions/"), a
	}
	fill(0, shownResults)
	n, exactly := shown()
	fill(shownResults, shownResults+1)
	m, more := shown()
	if n != shownResults || m != shownResults {
		t.Errorf("T15-AC2 %d and %d results are shown, want %d", n, m, shownResults)
	}
	const says = "There are more."
	if strings.Contains(exactly.words, says) || !strings.Contains(more.words, says) {
		t.Errorf("T15-AC2 it says that there are more: %v with exactly as many as are shown, %v with one more; want only the second",
			strings.Contains(exactly.words, says), strings.Contains(more.words, says))
	}
	if a := in.get("/admin/search?q=+++"); a.code != 200 || strings.Contains(a.words, "0 results") {
		t.Errorf("T15-AC2 a search for spaces: %d %s", a.code, a.words)
	}
}

// A threshold that is none of the named ones stays the form's own when its
// settings are saved.
func TestAThresholdOfItsOwnIsOneOfTheChoices(t *testing.T) { // T15-AC2
	t.Parallel()
	for picked, want := range map[int]string{0: "As for every form", 4: "Strict · 4", 9: "Lenient · 9", 7: "Custom · 7"} {
		var got []string
		for _, o := range strictness(picked) {
			if o.Picked {
				got = append(got, o.Value+" "+o.Label)
			}
		}
		if len(got) != 1 || got[0] != itoa(picked)+" "+want {
			t.Errorf("T15-AC2 a threshold of %d: %q is picked, want %q", picked, got, want)
		}
	}
}

// takenMeanwhile says that a name is free, as it was a moment before somebody
// else took it, and that a user can still be deleted who has become the last.
type takenMeanwhile struct{ *store.Store }

func (takenMeanwhile) GetUserByUsername(string) (access.User, error) {
	return access.User{}, store.ErrNotFound
}

func (takenMeanwhile) GetUserByID(id string) (access.User, error) { return access.User{ID: id}, nil }

// Two admins at the same time: the slower one is told what happened, and nothing
// is made twice or lost.
func TestTheSlowerOfTwoAdminsIsToldWhatHappened(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	users := &UsersHandler{Base: in.forms.Base, Store: takenMeanwhile{in.s}}
	in.r.Post("/meanwhile/new", users.CreateUser)
	in.r.Post("/meanwhile/{id}/delete", users.DeleteUser)
	count := func() int {
		list, err := in.s.ListUsers()
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	a := in.post("/meanwhile/new", url.Values{"username": {"admin"}, "password": {"a long password"}, "confirm_password": {"a long password"}})
	if a.code != 200 || !strings.Contains(a.words, "There is already a user with this name.") || !strings.Contains(a.body, `value="admin"`) || count() != 1 {
		t.Errorf("T15-AC2 a name taken meanwhile: %d, %d users, %s", a.code, count(), a.words)
	}
	a = in.post("/meanwhile/"+in.me.ID+"/delete", nil)
	if a.to != "/admin/users" || a.kind != "error" || a.told != "Cannot delete the last user." || count() != 1 {
		t.Errorf("T15-AC2 the last user: to %q, told %q %q, %d users", a.to, a.kind, a.told, count())
	}
}

// A token's name is held to 64 letters, not bytes, and the page of the tokens says
// until when each works.
func TestATokensNameAndItsEnd(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	tokens := func() int {
		list, err := in.s.ListAPITokens(in.me.ID)
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	for _, tt := range []struct {
		name string
		made bool
	}{{"", false}, {" \t ", false}, {strings.Repeat("é", 65), false}, {strings.Repeat("é", 64), true}} {
		had := tokens()
		a := in.post("/admin/tokens", url.Values{"name": {tt.name}, "scopes": {"read"}, "reach": {"all"}})
		if made := tokens() == had+1; made != tt.made || (a.code == 303) != tt.made {
			t.Errorf("T15-AC2 a name of %d letters: %d, made %v, want %v", len([]rune(tt.name)), a.code, made, tt.made)
		}
		if !tt.made && tt.name != "" && strings.TrimSpace(tt.name) != "" && !strings.Contains(a.words, "64 characters at most") {
			t.Errorf("T15-AC2 a name that is too long is refused without the reason: %s", a.words)
		}
	}
	// 90 days from now, on the calendar of the data file.
	end := time.Now().UTC().Add(90 * 24 * time.Hour)
	if a := in.get("/admin/tokens"); !strings.Contains(a.words, end.Format("Jan 2, 2006")) && !strings.Contains(a.words, end.Add(-time.Minute).Format("Jan 2, 2006")) {
		t.Errorf("T15-AC2 the list does not say that the token works until %s: %s", end.Format("Jan 2, 2006"), a.words)
	}
}

// A token waits to be shown, for the session that made it alone and once. When
// too many wait, the oldest makes room and the others are still there.
func TestATokenWaitsForWhoMadeItAlone(t *testing.T) { // T15-AC2
	t.Parallel()
	var m madeTokens
	var ids []string
	for i := range mostWaiting + 1 {
		ids = append(ids, m.keep("mine", fmt.Sprint("raw", i), "a token"))
		// Two may be made in one tick of the clock, and then either is the oldest.
		one := m.waiting[ids[i]]
		one.until = one.until.Add(time.Duration(i-mostWaiting) * time.Millisecond)
		m.waiting[ids[i]] = one
	}
	if len(m.waiting) != mostWaiting {
		t.Errorf("T15-AC2 %d tokens wait, want %d", len(m.waiting), mostWaiting)
	}
	if _, ok := m.take(ids[0], "mine"); ok {
		t.Error("T15-AC2 the oldest did not make room")
	}
	if got, ok := m.take(ids[1], "another"); ok {
		t.Errorf("T15-AC2 another session took %q", got.raw)
	}
	for i := 1; i < len(ids); i++ {
		if got, ok := m.take(ids[i], "mine"); !ok || got.raw != fmt.Sprint("raw", i) {
			t.Errorf("T15-AC2 token %d: %q, %v", i, got.raw, ok)
		}
	}
	if _, ok := m.take(ids[1], "mine"); ok {
		t.Error("T15-AC2 a token is shown twice")
	}
	late := m.keep("mine", "raw", "late")
	one := m.waiting[late]
	one.until = time.Now().Add(-time.Second)
	m.waiting[late] = one
	if _, ok := m.take(late, "mine"); ok {
		t.Error("T15-AC2 a token is shown after its time")
	}
}

// noPost is a mail server that takes nothing.
type noPost struct{ asked chan string }

func (n noPost) SendLetter(to, _ string, _ letter.Letter) error {
	n.asked <- to
	return errors.New("the mail server is away")
}

// Somebody who joins is on the list and is led on with their place, also when the
// confirmation can't be sent.
func TestASignUpStandsWithoutItsConfirmation(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	if err := in.s.CreateWaitlist(store.Waitlist{ID: "w", Name: "Launch", ConfirmSubject: "Welcome", ConfirmBody: "You are in.", Redirect: "https://site.example/thanks?from=form"}); err != nil {
		t.Fatal(err)
	}
	post := noPost{make(chan string, 1)}
	in.signup.Mailer = post
	for i, email := range []string{"ada@example.com", "zoe@example.com"} {
		a := in.post("/w/w", url.Values{"email": {email}})
		if want := fmt.Sprint("https://site.example/thanks?from=form&position=", i+1); a.code != 302 || a.to != want {
			t.Errorf("T15-AC2 %s: %d to %q, want %q", email, a.code, a.to, want)
		}
		select {
		case to := <-post.asked:
			if to != email {
				t.Errorf("T15-AC2 the confirmation of %s goes to %s", email, to)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("no confirmation was tried for %s", email)
		}
	}
	if n, err := in.s.CountEntries("w"); err != nil || n != 2 {
		t.Errorf("T15-AC2 %d people are on the list, %v, want 2", n, err)
	}
}

// An address without a port, as a proxy in the program's own chain leaves it, is
// taken whole.
func TestAnAddressWithoutAPortIsTakenWhole(t *testing.T) { // T15-AC2
	t.Parallel()
	for _, at := range []string{"203.0.113.9", "2001:db8::1"} {
		r := httptest.NewRequest("POST", "/f/f", nil)
		r.RemoteAddr = at
		if got := ExtractIP(r); got != at {
			t.Errorf("T15-AC2 a message from %s is counted for %q", at, got)
		}
	}
}

// What an action says stands on the next page, once, and a failure looks like one.
func TestTheNextPageSaysWhatHappened(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newFilled(t)
	for _, tt := range []struct {
		sent        url.Values
		kind, words string
	}{
		{url.Values{"do": {"delete"}, "ids": {"h1"}}, "notice-info", "1 submission deleted."},
		{url.Values{"do": {"delete"}, "ids": {"h1"}}, "notice-error", "That submission is no longer held."},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/admin/quarantine/picked", strings.NewReader(tt.sent.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		in.r.ServeHTTP(w, r)
		next := httptest.NewRequest("GET", "/admin/quarantine", nil)
		for _, c := range w.Result().Cookies() {
			next.AddCookie(c)
		}
		a := in.do(next)
		if !strings.Contains(a.words, tt.words) || !strings.Contains(a.body, tt.kind) {
			t.Errorf("T15-AC2 after %v the page does not say %q as a %s: %s", tt.sent, tt.words, tt.kind, a.words)
		}
		gone := false
		for _, line := range a.header.Values("Set-Cookie") {
			gone = gone || strings.Contains(line, "Max-Age=0")
		}
		if !gone {
			t.Errorf("T15-AC2 the message %q would stand on every page after it", tt.words)
		}
	}
}

// A token for some forms alone can't be made while nobody can say which forms
// there are. That is a failure, not a mistake of the owner, and it keeps what they
// ticked: never does the page come back with every form allowed.
func TestATokenThatCantBeCheckedKeepsWhatWasTicked(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newFilled(t)
	kept, q := dbfail.Keep(t, in.s.DB()), dbfail.Watch(t, in.s.DB())
	sent := url.Values{"name": {"Weekly report"}, "scopes": {"read", "write"}, "reach": {"listed"}, "form_ids": {"f2"}}
	for _, fragment := range []bool{false, true} {
		var a answered
		q.Each(t, func() {
			q.Unwatched(kept.Back)
			r := httptest.NewRequest("POST", "/admin/tokens", strings.NewReader(sent.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if fragment {
				r.Header.Set("X-Fragment", "1")
			}
			a = in.do(r)
		}, func(refused string) {
			where := fmt.Sprintf("T15-AC2 a token, as a piece of a page %v, %s", fragment, refused)
			if a.code != 500 || strings.Contains(a.body, dbfail.Word) {
				t.Errorf("%s: %d to %q, want 500 without the database's words", where, a.code, a.to)
			}
			q.Unwatched(func() {
				if changed := kept.Changed(); changed != "" {
					t.Errorf("%s: this was made:\n%s", where, changed)
				}
			})
			ticked := func(name, value string) bool {
				return regexp.MustCompile(`name="` + name + `" value="` + value + `"[^>]*\bchecked\b`).MatchString(a.body)
			}
			if !strings.Contains(a.body, `value="Weekly report"`) || !ticked("scopes", "read") || !ticked("scopes", "write") || ticked("scopes", "delete") {
				t.Errorf("%s: the name or what it may do is not as it was sent", where)
			}
			if ticked("reach", "all") || !ticked("reach", "listed") {
				t.Errorf("%s: the page comes back with every form allowed", where)
			}
			if listed := strings.Contains(a.body, `name="form_ids" value="f1"`); listed && (!ticked("form_ids", "f2") || ticked("form_ids", "f1")) {
				t.Errorf("%s: another form is ticked than the one that was", where)
			}
		})
		if a.code != 303 {
			t.Errorf("T15-AC2 with every query answered: %d %s, want the token", a.code, a.words)
		}
	}
}
