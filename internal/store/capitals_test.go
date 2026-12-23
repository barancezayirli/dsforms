package store

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Two addresses of a waitlist are one person's when they differ only in A to Z and a to
// z, before the @ and after it. Every other letter is itself: some have no other size, or
// one that depends on the language, and two people must never become one.
func TestWhoIsOnAWaitlistAlreadyInOtherCapitals(t *testing.T) { // L2
	t.Parallel()
	for _, tt := range []struct {
		first, again string
		same         bool
		what         string
	}{
		{"Ann@Example.com", "ann@example.com", true, "the letters a to z"},
		{"ann@example.com", "ANN@EXAMPLE.COM", true, "all of them"},
		{"ann@example.com", "ann@Example.COM", true, "the domain alone"},
		{"ann@example.com", "aNN@example.com", true, "the name alone"},
		{"Zoe.Q-9+Shop@Mail.Example", "zOE.q-9+sHOP@mAIL.eXAMPLE", true, "between other signs"},
		{"Jürgen@example.com", "jüRGEN@EXAMPLE.com", true, "beside another letter"},
		{"ann@München.example", "ANN@müNCHEN.EXAMPLE", true, "beside one in the domain"},

		{"jürgen@example.com", "jÜrgen@example.com", false, "Ü and ü"},
		{"ann@münchen.example", "ann@mÜnchen.example", false, "Ü and ü in the domain"},
		{"иван@example.com", "Иван@example.com", false, "Cyrillic"},
		{"isil@example.com", "ısıl@example.com", false, "the Turkish ı, whose capital is I"},
		{"isil@example.com", "İsil@example.com", false, "the Turkish İ, whose small letter is i"},
		{"ken@example.com", "\u212Aen@example.com", false, "the sign for kelvin, whose small letter is k"},
		{"susi@example.com", "\u017Fusi@example.com", false, "the long s, whose capital is S"},
		{"weiss@example.com", "weiß@example.com", false, "ß and ss"},
		{"weiß@example.com", "wei\u1E9E@example.com", false, "ß and its capital"},
		{"ren\u00E9@example.com", "rene\u0301@example.com", false, "é in one piece and in two"},
		{"ann@example.com", "\uFF41nn@example.com", false, "a wide a"},
		{"ann@example.com", "\u0430nn@example.com", false, "a Cyrillic а"},

		{"jo_e@example.com", "joXe@example.com", false, "_ in place of any letter"},
		{"jo%e@example.com", "joanne@example.com", false, "% in place of any letters"},
		{"jo*e@example.com", "joanne@example.com", false, "* in place of any letters"},
		{"jo?e@example.com", "joXe@example.com", false, "? in place of any letter"},
		{"jo^e@example.com", "jo~e@example.com", false, "signs that are as far apart as a letter and its capital"},
		{"jo{e@example.com", "jo[e@example.com", false, "more of these"},
		{"joe@example.com", "jo.e@example.com", false, "a dot"},
		{"joe@example.com", "joe+shop@example.com", false, "a tag"},
	} {
		for _, pair := range [][2]string{{tt.first, tt.again}, {tt.again, tt.first}} {
			s := mustNew(t)
			seedWaitlist(t, s, "before@example.com", pair[0], "after@example.com")
			if err := s.CreateWaitlist(Waitlist{ID: "other", Name: "Other"}); err != nil {
				t.Fatal(err)
			}
			wantAt, there := 4, []string{"before@example.com", pair[0], "after@example.com", pair[1]}
			if tt.same {
				wantAt, there = 2, there[:3] // as it was typed first
			}
			j, err := s.TakeEntry(WaitlistEntry{ID: "again", WaitlistID: "wl", Email: pair[1], RawData: `{"name":"Again"}`}, NoLimit())
			if err != nil || j.Position != wantAt || j.Already != tt.same {
				t.Errorf("L2 %s: %q joins after %q and is told position %d, there already: %v (%v); want %d, %v", tt.what, pair[1], pair[0], j.Position, j.Already, err, wantAt, tt.same)
			}
			if got := spelled(t, s, "wl"); !slices.Equal(got, there) {
				t.Errorf("L2 %s: %q joins after %q and the list has %q, want %q", tt.what, pair[1], pair[0], got, there)
			}
			if j, err := s.TakeEntry(WaitlistEntry{ID: "elsewhere", WaitlistID: "other", Email: pair[1]}, NoLimit()); err != nil || j.Position != 1 || j.Already {
				t.Errorf("L2 %q joins another waitlist and is told position %d, there already: %v (%v); want 1, false", pair[1], j.Position, j.Already, err)
			}
		}
	}
}

// spelled is who is on a waitlist, in the order of their position.
func spelled(t *testing.T, s *Store, waitlist string) (emails []string) {
	t.Helper()
	people, err := s.ListEntriesPaged(waitlist, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range people {
		emails = append(emails, one.Email)
	}
	return emails
}

// The store is a real file, so that they do come at once.
func TestTwoWhoJoinAtOnceInOtherCapitalsAreOnePerson(t *testing.T) { // L2
	t.Parallel()
	s := fileStore(t)
	seedWaitlist(t, s, "before@example.com")
	spellings := []string{"ann@example.com", "Ann@example.com", "ANN@example.com", "ann@Example.com", "ann@example.COM", "aNN@example.com", "anN@example.com", "ANN@EXAMPLE.COM"}
	start := make(chan struct{})
	var all sync.WaitGroup
	var mu sync.Mutex
	joined := 0
	for i, email := range spellings {
		all.Go(func() {
			<-start
			j, err := s.TakeEntry(WaitlistEntry{ID: fmt.Sprint("e", i), WaitlistID: "wl", Email: email}, NoLimit())
			mu.Lock()
			defer mu.Unlock()
			if err != nil || j.Position != 2 {
				t.Errorf("L2 %s is told position %d (%v), want 2", email, j.Position, err)
			}
			if !j.Already {
				joined++
			}
		})
	}
	close(start)
	all.Wait()
	if got := spelled(t, s, "wl"); joined != 1 || len(got) != 2 {
		t.Errorf("L2 %d of them are told that they joined, and the list has %q; want one of them, once", joined, got)
	}
}

// anOldList is a data file of version 1.1.0 with these people on its waitlist "wl", which
// took each spelling for another person. No version since has opened it.
func anOldList(t *testing.T, people ...string) (path string) {
	t.Helper()
	old, err := os.ReadFile("../../testdata/upgrade/v1.1.0.db")
	if err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(t.TempDir(), "data.db")
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := support.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO waitlists (id, name) VALUES ('wl', 'Launch')"); err != nil {
		t.Fatal(err)
	}
	for i, email := range people {
		if _, err := db.Exec("INSERT INTO waitlist_entries (id, waitlist_id, email) VALUES (?, 'wl', ?)", fmt.Sprint("p", i), email); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestAListWithBothSpellingsStaysAsItIs(t *testing.T) { // L2
	t.Parallel()
	for _, people := range [][]string{
		{"zoe@example.com", "ann@example.com", "bob@example.com", "Ann@example.com", "ANN@example.com"},
		{"zoe@example.com", "ANN@example.com", "bob@example.com", "Ann@example.com", "ann@example.com"},
		{"zoe@example.com", "Ann@example.com", "bob@example.com", "ann@example.com", "ANN@example.com"},
	} {
		path := anOldList(t, people...)
		for start := range 2 {
			s, err := New(path)
			if err != nil {
				t.Fatalf("L2 start %d with %q: %v", start+1, people, err)
			}
			for _, again := range []string{"ann@example.com", "Ann@example.com", "ANN@example.com", "aNn@Example.COM"} {
				j, err := s.TakeEntry(WaitlistEntry{ID: fmt.Sprint(start, again), WaitlistID: "wl", Email: again}, NoLimit())
				if err != nil || j.Position != 2 || !j.Already {
					t.Errorf("L2 %q joins %q again and is told position %d, there already: %v (%v); want that of the oldest, 2, true", again, people, j.Position, j.Already, err)
				}
			}
			if got := spelled(t, s, "wl"); !slices.Equal(got, people) {
				t.Errorf("L2 after start %d the list has %q, want %q", start+1, got, people)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
		}
		s, err := New(path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.DeleteEntry("wl", "p1"); err != nil { // the oldest of the three
			t.Fatal(err)
		}
		if got, left := spelled(t, s, "wl"), slices.Delete(slices.Clone(people), 1, 2); !slices.Equal(got, left) {
			t.Errorf("L2 with the oldest removed the list has %q, want %q", got, left)
		}
		if j, err := s.TakeEntry(WaitlistEntry{ID: "again", WaitlistID: "wl", Email: people[1]}, NoLimit()); err != nil || j.Position != 3 || !j.Already {
			t.Errorf("L2 with the oldest removed %q is told position %d, there already: %v (%v); want that of the next, 3, true", people[1], j.Position, j.Already, err)
		}
	}
}

// TestSlow_JoiningALongListReadsNoneOfIt holds a sign-up to a list of 100,000 against
// what it takes to count that list, one after the other, so that a busy computer slows
// both. To tell a position is such a count; to look through the addresses takes several.
func TestSlow_JoiningALongListReadsNoneOfIt(t *testing.T) { // L2
	path := anOldList(t)
	// They differ only at the end: no two are told apart by a first letter.
	const long = "somebody.who.waits.for.the.launch.of.the.new.shop"
	db, err := support.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 100000)
		INSERT INTO waitlist_entries (id, waitlist_id, email) SELECT 'p' || n, 'wl', ? || n || '@example.com' FROM i`, long); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	took := func(do func() error) time.Duration {
		from := time.Now()
		if err := do(); err != nil {
			t.Error(err)
		}
		return time.Since(from)
	}
	const most = 3
	joins := 0
	for what, email := range map[string]func(i int) string{
		"somebody new":             func(i int) string { return fmt.Sprint(long, "new", i, "@example.com") },
		"the last of them, again":  func(int) string { return long + "100000@Example.com" },
		"the last, as it is there": func(int) string { return long + "100000@example.com" },
	} {
		count, join := time.Hour, time.Hour
		for i := range 40 {
			count = min(count, took(func() error { _, err := s.CountEntries("wl"); return err }))
			joins++
			join = min(join, took(func() error {
				_, err := s.TakeEntry(WaitlistEntry{ID: fmt.Sprint("new", joins), WaitlistID: "wl", Email: email(i)}, NoLimit())
				return err
			}))
			if i >= 9 && join <= most*count {
				break
			}
		}
		if t.Logf("%s: %v, a count of the list: %v", what, join, count); join > most*count {
			t.Errorf("L2 %s takes %v, and a count of the list %v; want at most %d times that", what, join, count, most)
		}
	}
}
