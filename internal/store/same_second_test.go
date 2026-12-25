package store

import (
	"fmt"
	"slices"
	"testing"
)

// What was made in the same second has one order, always: whichever way it came
// into the database, a page shows it as it did the time before (decided for T13).
func TestWhatWasMadeInTheSameSecondKeepsOneOrder(t *testing.T) { // GRD-AC27, GRD-AC28
	t.Parallel()
	for _, list := range []struct {
		name        string
		table       string
		make        func(s *Store, id string) error
		ids         func(s *Store) ([]string, error)
		newestFirst bool
	}{
		{"waitlists", "waitlists",
			func(s *Store, id string) error { return s.CreateWaitlist(Waitlist{ID: id, Name: "Name " + id}) },
			func(s *Store) (ids []string, err error) {
				all, err := s.ListWaitlists()
				for _, one := range all {
					ids = append(ids, one.ID)
				}
				return ids, err
			}, true},
		{"emails to a waitlist", "broadcasts",
			func(s *Store, id string) error {
				_, err := s.BroadcastToWaitlist(Broadcast{ID: id, WaitlistID: "list", Subject: "x", Body: "x"}, nil)
				return err
			},
			func(s *Store) (ids []string, err error) {
				all, err := s.ListBroadcasts("list")
				for _, one := range all {
					ids = append(ids, one.ID)
				}
				return ids, err
			}, true},
		{"users", "users",
			func(s *Store, id string) error {
				_, err := s.DB().Exec("INSERT INTO users (id, username, password) VALUES (?, ?, 'x')", id, "Name "+id)
				return err
			},
			func(s *Store) (ids []string, err error) {
				all, err := s.ListUsers()
				for _, one := range all {
					ids = append(ids, one.ID)
				}
				return ids, err
			}, false},
		{"tokens", "api_tokens",
			func(s *Store, id string) error {
				_, err := s.DB().Exec("INSERT INTO api_tokens (id, user_id, name, token_hash, scopes) VALUES (?, 'me', ?, ?, 'read')", id, "Name "+id, "hash "+id)
				return err
			},
			func(s *Store) (ids []string, err error) {
				all, err := s.ListAPITokens("me")
				for _, one := range all {
					ids = append(ids, one.ID)
				}
				return ids, err
			}, true},
		{"connected apps", "oauth_grants",
			func(s *Store, id string) error {
				_, err := s.DB().Exec("INSERT INTO oauth_grants (id, client_id, user_id, scopes) VALUES (?, 'app', 'me', 'read')", id)
				return err
			},
			func(s *Store) (ids []string, err error) {
				all, err := s.ListOAuthGrants("me")
				for _, one := range all {
					ids = append(ids, one.ID)
				}
				return ids, err
			}, true},
	} {
		t.Run(list.name, func(t *testing.T) {
			t.Parallel()
			same := []string{"m", "c", "x", "a", "q", "e"}
			var before []string
			for _, made := range [][]string{same, {"a", "c", "e", "m", "q", "x"}, {"x", "q", "m", "e", "c", "a"}} {
				s := mustNew(t)
				for _, q := range []string{"DELETE FROM users", "INSERT INTO users (id, username, password) VALUES ('me', 'me', 'x')",
					"INSERT INTO oauth_clients (id, name, redirect_uris) VALUES ('app', 'App', '')"} {
					if _, err := s.DB().Exec(q); err != nil {
						t.Fatal(err)
					}
				}
				if err := s.CreateWaitlist(Waitlist{ID: "list", Name: "List"}); err != nil {
					t.Fatal(err)
				}
				if _, err := s.TakeEntry(WaitlistEntry{ID: "one", WaitlistID: "list", Email: "a@example.com"}, NoLimit()); err != nil {
					t.Fatal(err)
				}
				for _, id := range append([]string{"older"}, append(slices.Clone(made), "newer")...) {
					if err := list.make(s, id); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := s.DB().Exec(fmt.Sprintf(`UPDATE %s SET created_at = CASE id
					WHEN 'older' THEN '2026-12-20 10:00:00' WHEN 'newer' THEN '2026-12-22 10:00:00' ELSE '2026-12-21 10:00:00' END`, list.table)); err != nil {
					t.Fatal(err)
				}
				order, err := list.ids(s)
				if err != nil {
					t.Fatal(err)
				}
				order = slices.DeleteFunc(order, func(id string) bool { return id == "me" || id == "list" })
				if len(order) != len(same)+2 {
					t.Fatalf("%d of %d are listed: %v", len(order), len(same)+2, order)
				}
				first, last := order[0], order[len(order)-1]
				if list.newestFirst && (first != "newer" || last != "older") || !list.newestFirst && (first != "older" || last != "newer") {
					t.Errorf("made as %v: the order is %v, want by time (the newest first: %v)", made, order, list.newestFirst)
				}
				if before != nil && !slices.Equal(order, before) {
					t.Errorf("made as %v the order is %v, and made another way it was %v", made, order, before)
				}
				before = order
			}
		})
	}
}

func TestPeopleOfTheSameSecondStandInTheOrderTheyJoined(t *testing.T) { // GRD-AC27
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateWaitlist(Waitlist{ID: "list", Name: "List"}); err != nil {
		t.Fatal(err)
	}
	joined := []string{"m@example.com", "c@example.com", "x@example.com", "a@example.com"}
	for i, email := range joined {
		if j, err := s.TakeEntry(WaitlistEntry{ID: fmt.Sprint(9 - i), WaitlistID: "list", Email: email}, NoLimit()); err != nil || j.Position != i+1 {
			t.Fatalf("%s got position %d, want %d (%v)", email, j.Position, i+1, err)
		}
	}
	if _, err := s.DB().Exec("UPDATE waitlist_entries SET created_at = '2026-12-21 10:00:00'"); err != nil {
		t.Fatal(err)
	}
	for size := 1; size <= len(joined); size++ { // also over the edge of a page
		var seen []string
		for from := 0; from < len(joined); from += size {
			page, err := s.ListEntriesPaged("list", size, from)
			if err != nil {
				t.Fatal(err)
			}
			for _, one := range page {
				seen = append(seen, fmt.Sprintf("%d %s", one.Position, one.Email))
			}
		}
		if want := []string{"1 m@example.com", "2 c@example.com", "3 x@example.com", "4 a@example.com"}; !slices.Equal(seen, want) {
			t.Errorf("in pages of %d they are %v, want %v", size, seen, want)
		}
	}
}
