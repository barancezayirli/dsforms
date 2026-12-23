package access

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// apps registers and looks for the apps of a shared database, by name.
type apps struct {
	*Accounts
	t   *testing.T
	ids map[string]string
	all int // how many of every place together are kept
}

// theApps has the people ada, ben and eve.
func theApps(t *testing.T) *apps {
	t.Helper()
	a := &apps{sharedDB(t), t, map[string]string{}, 10_000}
	for _, name := range []string{"ada", "ben", "eve"} {
		if _, err := a.conn().Exec("INSERT INTO users (id, username, password) VALUES (?, ?, 'none')", name, name+"@people.example"); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

var backTo = []string{"https://claude.example/cb"}

// client is an app as a code for it is asked for.
func (a *apps) client(name string) OAuthClient {
	return OAuthClient{ID: a.ids[name], RedirectURIs: backTo}
}

// looks says that somebody opens the questions of these, one after another.
func (a *apps) looks(who string, names ...string) {
	a.t.Helper()
	for _, name := range names {
		if err := LookedAt(a.Accounts, a.ids[name], who, time.Now().Add(time.Minute)); err != nil {
			a.t.Fatal(err)
		}
	}
}

// refuses fails unless the next app of a place is refused, and nothing changes by it.
func (a *apps) refuses(when, place string, most int) {
	a.t.Helper()
	rows := func() (all string) {
		if err := a.DB().QueryRow("SELECT group_concat(id) FROM (SELECT id FROM oauth_clients ORDER BY id)").Scan(&all); err != nil {
			a.t.Fatal(err)
		}
		return all
	}
	before := rows()
	if c, err := RegisterFrom(a.Accounts, place, "next", backTo, nil, most, a.all); !errors.Is(err, ErrPlaceFull) || c.ID != "" {
		a.t.Errorf("E16 %s the next app of %s is %+v, %v; want it refused", when, place, c, err)
	}
	if after := rows(); after != before {
		a.t.Errorf("E16 %s an app is refused, and there are %s of %s", when, after, before)
	}
}

// ages moves when an app registered into the past.
func (a *apps) ages(name string, by time.Duration) {
	a.t.Helper()
	if _, err := a.conn().Exec("UPDATE oauth_clients SET created_at = datetime(created_at, ?) WHERE id = ?", fmt.Sprint(-int(by.Seconds()), " seconds"), a.ids[name]); err != nil {
		a.t.Fatal(err)
	}
}

func (a *apps) registers(place, name string, most int) {
	a.t.Helper()
	c, err := RegisterFrom(a.Accounts, place, name, backTo, []string{"authorization_code", "refresh_token"}, most, a.all)
	if err != nil || c.ID == "" || c.Name != name {
		a.t.Fatalf("%s registers as %+v, %v", name, c, err)
	}
	a.ids[name] = c.ID
	// One after another, in a database that counts in seconds.
	if _, err := a.conn().Exec("UPDATE oauth_clients SET created_at = datetime(created_at, '-1 second')"); err != nil {
		a.t.Fatal(err)
	}
}

// there are the apps that are known, by name.
func (a *apps) there() (names []string) {
	a.t.Helper()
	for name, id := range a.ids {
		switch c, err := a.GetOAuthClient(id); {
		case err == nil && c.Name == name && slices.Equal(c.RedirectURIs, backTo):
			names = append(names, name)
		case !errors.Is(err, ErrNotFound):
			a.t.Fatalf("%s is %+v, %v", name, c, err)
		}
	}
	slices.Sort(names)
	return names
}

func (a *apps) are(when string, want ...string) {
	a.t.Helper()
	if got := a.there(); !slices.Equal(got, want) {
		a.t.Errorf("E16 %s the apps %q are known, want %q", when, got, want)
	}
}

// TestAPlaceKeepsSoManyAppsThatNobodyLetIn: the oldest of the same place makes room, and never
// one of another, or one that somebody lets in.
func TestAPlaceKeepsSoManyAppsThatNobodyLetIn(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := theApps(t)
	const crowd, most = "203.0.113.9", 3
	a.registers("198.51.100.1", "elsewhere", most)
	for _, name := range []string{"let in", "half", "open", "old-1", "old-2", "old-3"} {
		a.registers(crowd, name, 100)
	}
	issue(t, Of(a.Accounts, "one"), a.client("let in"), "ada")
	code := newCode(t, Of(a.Accounts, "one"), a.client("half"), "ada", nil)
	a.looks("ada", "open")

	a.registers(crowd, "new-1", most)
	a.are("with one more than a place keeps", "elsewhere", "half", "let in", "new-1", "old-3", "open")
	for n := range 20 {
		a.registers(crowd, fmt.Sprintf("new-%d", n+2), most)
	}
	a.are("after twenty more", "elsewhere", "half", "let in", "new-20", "new-21", "open")
	if _, err := a.ExchangeAuthCode(code, acceptAll); err != nil {
		t.Errorf("E16 an app whose code was on its way fetches its access: %v", err)
	}
	if err := LookedAt(a.Accounts, "zz-never", "ada", time.Now().Add(time.Minute)); err != nil && !errors.Is(err, ErrNotFound) {
		t.Errorf("an app that never was is looked at: %v", err)
	}
	a.are("after a look at one that never was", "elsewhere", "half", "let in", "new-20", "new-21", "open")
}

// TestAPlaceWhoseAppsAreAllLookedAtTakesNoMore: until the time for an answer is over. No other
// app goes for the next one, of that place or of another.
func TestAPlaceWhoseAppsAreAllLookedAtTakesNoMore(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := theApps(t)
	const crowd, most = "203.0.113.9", 3
	a.registers("198.51.100.1", "elsewhere", most)
	for _, name := range []string{"one", "two", "three"} {
		a.registers(crowd, name, most)
	}
	a.looks("ada", "one", "two", "three")
	for range 2 {
		a.refuses("with each app of the place looked at", crowd, most)
	}
	a.are("with each of them looked at", "elsewhere", "one", "three", "two")
	a.registers("198.51.100.1", "another place", most)

	// The time to answer is over for one: it goes, and no older one that is still looked at.
	if err := LookedAt(a.Accounts, a.ids["two"], "ada", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	a.registers(crowd, "next", most)
	a.are("after the time of one", "another place", "elsewhere", "next", "one", "three")
}

// TestOnePersonsLookingHoldsTheLastThree: whoever opens more lets the older ones go, so that
// nobody keeps the place that they share with others for themselves.
func TestOnePersonsLookingHoldsTheLastThree(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := theApps(t)
	const crowd, most = "203.0.113.9", 5
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		a.registers(crowd, name, most)
	}
	a.looks("ada", "a", "b", "c", "d", "e")
	a.registers(crowd, "new-1", most)
	a.are("of the five she opened, with one more", "b", "c", "d", "e", "new-1")
	a.registers(crowd, "new-2", most)
	a.are("with one more", "c", "d", "e", "new-1", "new-2")

	// Opened once more, c is the newest of hers, and another one lets d go; but ben looks at it.
	a.looks("ben", "d")
	a.looks("ada", "c", "new-2")
	a.registers(crowd, "new-3", most)
	a.are("with ben looking at d", "c", "d", "e", "new-2", "new-3")
	if err := LetGo(a.Accounts, a.ids["d"], "ben"); err != nil {
		t.Fatal(err)
	}
	a.registers(crowd, "new-4", most)
	a.are("once ben has let d go", "c", "e", "new-2", "new-3", "new-4")
}

// TestWhoeverAnswersNoLetsTheAppGoAtOnce, for themselves and for nobody else.
func TestWhoeverAnswersNoLetsTheAppGoAtOnce(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := theApps(t)
	const crowd, most = "203.0.113.9", 2
	a.registers(crowd, "one", most)
	a.registers(crowd, "two", most)
	a.looks("ada", "one", "two")
	a.looks("ben", "one")
	if err := LetGo(a.Accounts, a.ids["one"], "ada"); err != nil {
		t.Fatal(err)
	}
	a.refuses("with one that ben looks at still", crowd, most)
	// Of what somebody doesn't look at, nothing goes.
	for who, name := range map[string]string{"eve": "one", "ben": "two", "nobody": "two"} {
		if err := LetGo(a.Accounts, a.ids[name], who); err != nil && !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
	}
	a.refuses("after others have let go", crowd, most)
	if err := LetGo(a.Accounts, a.ids["two"], "ada"); err != nil {
		t.Fatal(err)
	}
	a.registers(crowd, "three", most)
	a.are("once she has let two go", "one", "three")
}

// TestNoLookingHoldsAnAppLongerThanAnHour from when it registered, however often it is opened.
func TestNoLookingHoldsAnAppLongerThanAnHour(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := theApps(t)
	const crowd, most = "203.0.113.9", 2
	a.registers(crowd, "old", most)
	a.registers(crowd, "young", most)
	a.ages("old", 61*time.Minute)
	a.ages("young", 55*time.Minute)
	a.looks("ada", "old", "young", "old")
	a.registers(crowd, "new", most)
	a.are("with one looked at that is older than an hour", "new", "young")
	a.looks("ada", "new")
	a.refuses("with two that are looked at", crowd, most)
}

// TestAllPlacesTogetherKeepSoMany: whoever comes from many places takes the room of the place
// that has the most, its oldest first that nobody looks at, and never an app that is let in or
// half connected.
func TestAllPlacesTogetherKeepSoMany(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := theApps(t)
	const crowd, most = "203.0.113.9", 4
	for _, name := range []string{"beside-1", "beside-2"} { // the oldest of all
		a.registers("198.51.100.1", name, most)
	}
	for _, name := range []string{"let in", "half", "open", "crowd-1", "crowd-2", "crowd-3"} {
		a.registers(crowd, name, 100)
	}
	issue(t, Of(a.Accounts, "one"), a.client("let in"), "ada")
	code := newCode(t, Of(a.Accounts, "one"), a.client("half"), "ada", nil)
	a.looks("ada", "open")

	a.all = 6 // which is how many wait
	a.registers("198.51.100.2", "third", most)
	a.are("with one more than all places keep", "beside-1", "beside-2", "crowd-2", "crowd-3", "half", "let in", "open", "third")
	a.registers("198.51.100.3", "fourth", most)
	a.are("with one more", "beside-1", "beside-2", "crowd-3", "fourth", "half", "let in", "open", "third")

	// From many places, each with one.
	for n := range 20 {
		a.registers(fmt.Sprint("192.0.2.", n), fmt.Sprint("one-", n), most)
		if got := a.there(); len(got) != a.all+2 {
			t.Fatalf("E16 after %d more places %d apps are known, want %d that wait and 2 that are let in: %q", n+1, len(got), a.all, got)
		}
	}
	if got := a.there(); !slices.Contains(got, "half") || !slices.Contains(got, "let in") || !slices.Contains(got, "one-19") {
		t.Errorf("E16 after apps of 20 places the ones that are known are %q", got)
	}
	if _, err := a.ExchangeAuthCode(code, acceptAll); err != nil {
		t.Errorf("E16 an app whose code was on its way fetches its access: %v", err)
	}
}

// TestAPlaceThatMakesItsOwnRoomTakesNoOthers: one app comes, so one goes.
func TestAPlaceThatMakesItsOwnRoomTakesNoOthers(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := theApps(t)
	for _, name := range []string{"beside-1", "beside-2", "beside-3"} {
		a.registers("198.51.100.1", name, 100)
	}
	a.registers("203.0.113.9", "own-1", 2)
	a.registers("203.0.113.9", "own-2", 2)
	a.all = 5
	a.registers("203.0.113.9", "own-3", 2)
	a.are("with its own number and that of all reached", "beside-1", "beside-2", "beside-3", "own-2", "own-3")
}

// TestAPlaceWithRoomOfItsOwnIsNeverRefused: where somebody looks at every app there is, the
// oldest of the place with the most goes all the same.
func TestAPlaceWithRoomOfItsOwnIsNeverRefused(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := theApps(t)
	const most = 3
	for _, name := range []string{"beside-1", "beside-2"} {
		a.registers("198.51.100.1", name, most)
	}
	for _, name := range []string{"crowd-1", "crowd-2", "crowd-3"} {
		a.registers("203.0.113.9", name, most)
	}
	a.looks("ada", "crowd-1", "crowd-2", "crowd-3")
	a.looks("ben", "beside-1", "beside-2")
	a.all = 5
	a.registers("198.51.100.2", "third", most)
	a.are("where every one is looked at", "beside-1", "beside-2", "crowd-2", "crowd-3", "third")
}

// TestAppsRegisterFromManyPlacesAtTheSameMoment: the number of all of them holds then too.
func TestAppsRegisterFromManyPlacesAtTheSameMoment(t *testing.T) { // ORG-AC15, E5, E16
	t.Parallel()
	registersAtOnce(t, 24, 4, 8, 8)
}

// TestManyAppsRegisterFromOnePlaceAtTheSameMoment: the number holds then too.
func TestManyAppsRegisterFromOnePlaceAtTheSameMoment(t *testing.T) { // ORG-AC15, E5, E16
	t.Parallel()
	registersAtOnce(t, 2, 4, 10_000, 8)
}

// registersAtOnce has 24 apps register from so many places at the same moment.
func registersAtOnce(t *testing.T, places, most, together, want int) {
	t.Helper()
	s := sharedDB(t)
	var all sync.WaitGroup
	for n := range 24 {
		all.Go(func() {
			if _, err := RegisterFrom(s, fmt.Sprint("place ", n%places), "One", backTo, nil, most, together); err != nil {
				t.Errorf("it is refused: %v", err)
			}
		})
	}
	all.Wait()
	var n int
	if err := s.DB().QueryRow("SELECT count(*) FROM oauth_clients").Scan(&n); err != nil || n != want {
		t.Errorf("E16 of %d places that keep %d each and %d together there are %d apps, %v; want %d", places, most, together, n, err, want)
	}
}

// TestWhatIsNotLetInAnyMoreGoesByAge: an app stays while it has a grant, or a code that can
// still be used, and no longer. That it once had either keeps nothing.
func TestWhatIsNotLetInAnyMoreGoesByAge(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	left := func(name string) func(a *apps, one *Accounts) {
		return map[string]func(a *apps, one *Accounts){
			"forgotten": func(*apps, *Accounts) {},
			"looked at": func(a *apps, _ *Accounts) { a.looks("ada", "looked at") },
			"its code ran out": func(a *apps, one *Accounts) {
				newCode(a.t, one, a.client("its code ran out"), "ada", nil)
				if _, err := a.conn().Exec("UPDATE oauth_auth_codes SET expires_at = datetime('now', '-1 second') WHERE client_id = ?", a.ids["its code ran out"]); err != nil {
					a.t.Fatal(err)
				}
			},
			"its code was refused": func(a *apps, one *Accounts) {
				if _, err := one.ExchangeAuthCode(newCode(a.t, one, a.client("its code was refused"), "ada", nil), func(AuthCode) bool { return false }); !errors.Is(err, ErrCodeRejected) {
					a.t.Fatal(err)
				}
			},
			"disconnected": func(a *apps, one *Accounts) {
				if gone, err := one.RevokeOAuthGrant("ada", issue(a.t, one, a.client("disconnected"), "ada").GrantID); err != nil || !gone {
					a.t.Fatal(gone, err)
				}
			},
			"half":   func(a *apps, one *Accounts) { newCode(a.t, one, a.client("half"), "ada", nil) },
			"let in": func(a *apps, one *Accounts) { issue(a.t, one, a.client("let in"), "ada") },
		}[name]
	}
	names := []string{"forgotten", "looked at", "its code ran out", "its code was refused", "disconnected", "half", "let in"}
	for what, passes := range map[string]func(a *apps){
		"a round": func(a *apps) {
			if err := a.CleanExpiredOAuth(); err != nil {
				a.t.Fatal(err)
			}
		},
		"the next app of its place": func(a *apps) { a.registers("203.0.113.9", "new", 1) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			a := theApps(t)
			for _, name := range names {
				a.registers("203.0.113.9", name, 100)
				a.ages(name, 2*time.Hour)
				left(name)(a, Of(a.Accounts, "one"))
			}
			want := []string{"half", "let in"}
			if what != "a round" {
				want = append(want, "new")
			}
			passes(a)
			a.are("after "+what, want...)
		})
	}
	// A round takes nothing that is younger than an hour, whoever looks at it.
	a := theApps(t)
	a.registers("203.0.113.9", "young", 100)
	a.ages("young", 55*time.Minute)
	if err := a.CleanExpiredOAuth(); err != nil {
		t.Fatal(err)
	}
	a.are("after a round within its hour", "young")
}

// TestAnAppThatCanNotBeKeptIsNone: whichever query is refused, that is an error, and nobody
// made room for it.
func TestAnAppThatCanNotBeKeptIsNone(t *testing.T) { // E15
	t.Parallel()
	a := theApps(t)
	for n := range 3 {
		a.registers("203.0.113.9", fmt.Sprint("old-", n), 3)
	}
	a.looks("ada", "old-1")
	kept := dbfail.Keep(t, a.DB())
	q := dbfail.Watch(t, a.DB())
	registering := func(place string, all int) func() error {
		return func() error {
			_, err := RegisterFrom(a.Accounts, place, "new", backTo, nil, 3, all)
			return err
		}
	}
	for what, do := range map[string]func() error{
		"registering": registering("203.0.113.9", a.all),
		"registering where all places have as many as they may": registering("198.51.100.1", 3),
		"looking at it": func() error { return LookedAt(a.Accounts, a.ids["old-2"], "ada", time.Now().Add(time.Minute)) },
		"letting it go": func() error { return LetGo(a.Accounts, a.ids["old-1"], "ada") },
	} {
		var err error
		if n := q.Each(t, func() { err = do() }, func(refused string) {
			var changed string
			q.Unwatched(func() { changed = kept.Changed() })
			if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrPlaceFull) || changed != "" {
				t.Errorf("E15 %s, %s: %v, and it changed\n%s", refused, what, err, changed)
			}
		}); n == 0 || err != nil {
			t.Errorf("%s asks %d times, and says %v", what, n, err)
		}
		q.Unwatched(kept.Back)
	}
}

// TestAnInstallsFileHasNoPlaces: what is counted by place is of the hosted service alone.
func TestAnInstallsFileHasNoPlaces(t *testing.T) { // ORG-AC29
	t.Parallel()
	columns := func(s *Accounts) (all string) {
		if err := s.DB().QueryRow("SELECT group_concat(name) FROM pragma_table_info('oauth_clients')").Scan(&all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	install, err := New(dbfail.NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { install.Close() })
	if got := columns(install); got != "id,name,redirect_uris,grant_types,created_at" {
		t.Errorf("ORG-AC29 an install keeps of an app %s", got)
	}
	if got := columns(sharedDB(t)); !strings.HasPrefix(got, "id,name,redirect_uris,grant_types,created_at") {
		t.Errorf("the service keeps of an app %s", got)
	}
}
