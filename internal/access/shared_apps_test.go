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
}

func (a apps) registers(place, name string, most int) {
	a.t.Helper()
	c, err := RegisterFrom(a.Accounts, place, name, []string{"https://claude.example/cb"}, []string{"authorization_code", "refresh_token"}, most)
	if err != nil || c.ID == "" || c.Name != name {
		a.t.Fatalf("%s registers as %+v, %v", name, c, err)
	}
	a.ids[name] = c.ID
	// One after another, in a database that counts in seconds.
	if _, err := a.conn().Exec("UPDATE oauth_clients SET created_at = datetime(created_at, '-1 minute')"); err != nil {
		a.t.Fatal(err)
	}
}

// there are the apps that are known, by name.
func (a apps) there() (names []string) {
	a.t.Helper()
	for name, id := range a.ids {
		switch c, err := a.GetOAuthClient(id); {
		case err == nil && c.Name == name && slices.Equal(c.RedirectURIs, []string{"https://claude.example/cb"}):
			names = append(names, name)
		case !errors.Is(err, ErrNotFound):
			a.t.Fatalf("%s is %+v, %v", name, c, err)
		}
	}
	slices.Sort(names)
	return names
}

func (a apps) are(when string, want ...string) {
	a.t.Helper()
	if got := a.there(); !slices.Equal(got, want) {
		a.t.Errorf("E16 %s the apps %q are known, want %q", when, got, want)
	}
}

// TestAPlaceKeepsSoManyAppsThatNobodyLetIn: the oldest of the same place makes room, and never
// one of another, or one that somebody lets in.
func TestAPlaceKeepsSoManyAppsThatNobodyLetIn(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := apps{sharedDB(t), t, map[string]string{}}
	ada, err := CreateUserWith(a.Accounts, "ada@x.example", "a long passphrase", time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	const crowd, most = "203.0.113.9", 3
	a.registers("198.51.100.1", "elsewhere", most)
	for _, name := range []string{"let in", "half", "open", "old-1", "old-2", "old-3"} {
		a.registers(crowd, name, 100)
	}
	client := func(name string) OAuthClient {
		return OAuthClient{ID: a.ids[name], RedirectURIs: []string{"https://claude.example/cb"}}
	}
	issue(t, Of(a.Accounts, "one"), client("let in"), ada.ID)
	code := newCode(t, Of(a.Accounts, "one"), client("half"), ada.ID, nil)
	if err := LookedAt(a.Accounts, a.ids["open"], time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	a.registers(crowd, "new-1", most)
	a.are("with one more than a place keeps", "elsewhere", "half", "let in", "new-1", "old-3", "open")
	for n := range 20 {
		a.registers(crowd, fmt.Sprintf("new-%d", n+2), most)
	}
	a.are("after twenty more", "elsewhere", "half", "let in", "new-20", "new-21", "open")
	if _, err := a.ExchangeAuthCode(code, acceptAll); err != nil {
		t.Errorf("E16 an app whose code was on its way fetches its access: %v", err)
	}
	if err := LookedAt(a.Accounts, "zz-never", time.Now().Add(time.Minute)); err != nil && !errors.Is(err, ErrNotFound) {
		t.Errorf("an app that never was is looked at: %v", err)
	}
}

// TestAPlaceWhoseAppsAreAllLookedAtTakesNoMore: until the time for an answer is over. No other
// app goes for the next one, of that place or of another.
func TestAPlaceWhoseAppsAreAllLookedAtTakesNoMore(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := apps{sharedDB(t), t, map[string]string{}}
	const crowd, most = "203.0.113.9", 3
	a.registers("198.51.100.1", "elsewhere", most)
	for _, name := range []string{"one", "two", "three"} {
		a.registers(crowd, name, most)
	}
	looks := func(name string, until time.Duration) {
		t.Helper()
		if err := LookedAt(a.Accounts, a.ids[name], time.Now().Add(until)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"one", "two", "three"} {
		looks(name, time.Minute)
	}
	for range 2 {
		if c, err := RegisterFrom(a.Accounts, crowd, "next", []string{"https://claude.example/cb"}, nil, most); !errors.Is(err, ErrPlaceFull) || c.ID != "" {
			t.Errorf("E16 each app of the place is being looked at, and the next is %+v, %v", c, err)
		}
	}
	a.are("with each of them looked at", "elsewhere", "one", "three", "two")
	var n int
	if err := a.DB().QueryRow("SELECT count(*) FROM oauth_clients").Scan(&n); err != nil || n != 4 {
		t.Errorf("E16 the one that was refused is kept: there are %d, %v", n, err)
	}
	a.registers("198.51.100.1", "another place", most)

	// The time to answer is over for one: it goes, and no older one that is still looked at.
	looks("two", -time.Minute)
	a.registers(crowd, "next", most)
	a.are("after the time of one", "another place", "elsewhere", "next", "one", "three")
}

// TestManyAppsRegisterFromOnePlaceAtTheSameMoment: the number holds then too.
func TestManyAppsRegisterFromOnePlaceAtTheSameMoment(t *testing.T) { // ORG-AC15, E5, E16
	t.Parallel()
	s := sharedDB(t)
	var all sync.WaitGroup
	for n := range 24 {
		all.Go(func() {
			if _, err := RegisterFrom(s, fmt.Sprint("place ", n%2), "One", []string{"https://claude.example/cb"}, nil, 4); err != nil {
				t.Errorf("it is refused: %v", err)
			}
		})
	}
	all.Wait()
	var n int
	if err := s.DB().QueryRow("SELECT count(*) FROM oauth_clients").Scan(&n); err != nil || n != 8 {
		t.Errorf("E16 of two places that keep 4 each there are %d apps, %v", n, err)
	}
}

// TestTheRoundKeepsAnAppThatIsBeingLetIn: the others that nobody let in go after their time.
func TestTheRoundKeepsAnAppThatIsBeingLetIn(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := apps{sharedDB(t), t, map[string]string{}}
	ada, err := CreateUserWith(a.Accounts, "ada@x.example", "a long passphrase", time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"forgotten", "half", "open", "looked at before"} {
		a.registers("203.0.113.9", name, 100)
	}
	if _, err := a.conn().Exec("UPDATE oauth_clients SET created_at = ?", "2020-01-01 00:00:00"); err != nil {
		t.Fatal(err)
	}
	newCode(t, Of(a.Accounts, "one"), OAuthClient{ID: a.ids["half"], RedirectURIs: []string{"https://claude.example/cb"}}, ada.ID, nil)
	if err := LookedAt(a.Accounts, a.ids["open"], time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := LookedAt(a.Accounts, a.ids["looked at before"], time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	a.registers("203.0.113.9", "new", 100)
	if err := a.CleanExpiredOAuth(); err != nil {
		t.Fatal(err)
	}
	a.are("after a round", "half", "new", "open")
}

// TestAnAppThatCanNotBeKeptIsNone: whichever query is refused, that is an error, and nobody
// made room for it.
func TestAnAppThatCanNotBeKeptIsNone(t *testing.T) { // E15
	t.Parallel()
	a := apps{sharedDB(t), t, map[string]string{}}
	for n := range 3 {
		a.registers("203.0.113.9", fmt.Sprint("old-", n), 3)
	}
	kept := dbfail.Keep(t, a.DB())
	q := dbfail.Watch(t, a.DB())
	for what, do := range map[string]func() error{
		"registering": func() error {
			_, err := RegisterFrom(a.Accounts, "203.0.113.9", "new", []string{"https://claude.example/cb"}, nil, 3)
			return err
		},
		"looking at it": func() error { return LookedAt(a.Accounts, a.ids["old-2"], time.Now().Add(time.Minute)) },
	} {
		var err error
		if n := q.Each(t, func() { err = do() }, func(refused string) {
			var changed string
			q.Unwatched(func() { changed = kept.Changed() })
			if err == nil || errors.Is(err, ErrNotFound) || changed != "" {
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
