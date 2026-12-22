package store

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// What the store makes of data that is damaged, old, or put in from another file.

// TestARowThatCanNotBeReadIsAnError: a list that left it out would be shorter without a
// word. Each column gets a text that its field can't hold, in one row of several.
func TestARowThatCanNotBeReadIsAnError(t *testing.T) { // T15-AC2
	t.Parallel()
	w := aWorld(t)
	kept := dbfail.Keep(t, w.DB())
	all := methods()
	for _, c := range []struct{ names, damage string }{
		{"ListAPITokens GetAPIToken", "UPDATE api_tokens SET created_at = 'zz'"},
		{"ListBroadcasts GetBroadcast GetBroadcastSummary", "UPDATE broadcasts SET created_at = 'zz'"},
		{"ListFailedDeliveries NextPendingDeliveries", "UPDATE deliveries SET attempts = 'zz'"},
		{"ListFilterRules", "UPDATE filter_rules SET hits = 'zz'"},
		{"GetForm ListForms Forms", "UPDATE forms SET spam_threshold = 'zz', created_at = 'zz' WHERE id = 'f1'"},
		{"GetForm ListForms Forms", "UPDATE forms SET email_to = x'00' WHERE id = 'f1'"},
		{"GetOAuthClient", "UPDATE oauth_clients SET created_at = 'zz'"},
		{"ListOAuthGrants", "UPDATE oauth_grants SET created_at = 'zz'"},
		{"HeldSubmissions HeldSubmissionsWhere GetHeldSubmission", "UPDATE submissions SET spam_score = 'zz' WHERE id = 'h1'"},
		{"ListSubmissions ListSubmissionsFiltered ListSubmissionsPaged GetSubmission RecentSubmissions SearchSubmissions", "UPDATE submissions SET spam_score = 'zz' WHERE id = 's1'"},
		{"SubmissionSignals", "UPDATE spam_signals SET weight = 'zz'"},
		{"GetUserByUsername GetUserByID ListUsers CheckPassword HasDefaultPassword", "UPDATE users SET is_default_password = 'zz', created_at = 'zz' WHERE username = 'ada'"},
		{"GetWaitlist ListWaitlists", "UPDATE waitlists SET created_at = 'zz'"},
		{"ListEntries ListEntriesPaged", "UPDATE waitlist_entries SET created_at = 'zz' WHERE id = 'bea'"},
	} {
		if _, err := w.DB().Exec(c.damage); err != nil {
			t.Fatal(err)
		}
		for _, name := range strings.Fields(c.names) {
			if err := all[name].ask(w); err == nil || errors.Is(err, ErrNotFound) {
				t.Errorf("T15-AC2 %s after %s answers %v, want an error that is no 'not found'", name, c.damage, err)
			}
		}
		kept.Back()
	}
}

// TestWhatCanNotBeDecodedIsShownAsItIs: the text is all there is of a message, so nobody
// loses it because it is no JSON.
func TestWhatCanNotBeDecodedIsShownAsItIs(t *testing.T) { // T15-AC2
	t.Parallel()
	w := aWorld(t)
	const damaged = `{"message":"a price`
	for _, table := range []string{"submissions WHERE id = 's1'", "submissions WHERE id = 'h1'", "waitlist_entries WHERE id = 'bea'"} {
		table, where, _ := strings.Cut(table, " ")
		if _, err := w.DB().Exec("UPDATE "+table+" SET data = ? "+where, damaged); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{"_raw": damaged}
	if sub, err := w.GetSubmission("s1"); err != nil || !maps.Equal(sub.Data, want) {
		t.Errorf("T15-AC2 the message has %q, %v; want its text", sub.Data, err)
	}
	if sub, err := w.GetHeldSubmission("h1"); err != nil || !maps.Equal(sub.Data, want) {
		t.Errorf("T15-AC2 the held message has %q, %v; want its text", sub.Data, err)
	}
	entries, err := w.ListEntries("w1")
	if err != nil || len(entries) != 3 {
		t.Fatalf("T15-AC2 the waitlist has %d people, %v; want 3", len(entries), err)
	}
	for _, e := range entries {
		if e.ID == "bea" && !maps.Equal(e.Data, want) {
			t.Errorf("T15-AC2 the person has %q, want the text", e.Data)
		}
	}
}

// TestADeliveryIsGivenUpOnlyWhenNobodyKnows follows one email through what the worker says
// of it. While it is under way it is neither waiting nor failed.
func TestADeliveryIsGivenUpOnlyWhenNobodyKnows(t *testing.T) { // F7
	t.Parallel()
	w := aWorld(t)
	is := func(when, status, reason string, attempts int) {
		t.Helper()
		var gotStatus, gotReason string
		var got int
		if err := w.DB().QueryRow("SELECT status, error, attempts FROM deliveries WHERE id = ?", w.delivery).Scan(&gotStatus, &gotReason, &got); err != nil {
			t.Fatal(err)
		}
		if gotStatus != status || gotReason != reason || got != attempts {
			t.Errorf("F7 %s it is %s after %d tries because of %q; want %s, %d, %q", when, gotStatus, got, gotReason, status, attempts, reason)
		}
	}
	starts := func(want bool) {
		t.Helper()
		if ok, err := w.StartDelivery(w.delivery); err != nil || ok != want {
			t.Errorf("F7 may it be sent: %v, %v; want %v", ok, err, want)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	starts(true)
	starts(false) // the other worker has it
	if failed, err := w.ListFailedDeliveries("b1", 9); err != nil || len(failed) != 1 || failed[0].Email == "" || failed[0].Error != "550 no such mailbox" || failed[0].Attempts != 1 {
		t.Errorf("F7 failed are %+v, %v; want the one that the server refused", failed, err)
	}
	if n, err := w.FailedTries("b1"); err != nil || n != 1 {
		t.Errorf("F7 it was given up after %d tries, %v; want 1", n, err)
	}
	must(w.ReturnDelivery(w.delivery))
	is("returned", "pending", "", 0)
	must(w.ReturnDelivery(w.failed)) // that one was not under way
	starts(true)
	must(w.MarkDeliveryFailed(w.delivery, "451 later", 3))
	is("refused once", "pending", "451 later", 1)
	starts(true)
	must(w.SettleDeliveries())
	is("settled", "failed", ReasonUnconfirmed, 2)
	if n, err := w.FailedTries("b1"); err != nil || n != 0 {
		t.Errorf("F7 after unlike numbers of tries it says %d, %v; want 0, which is none", n, err)
	}
	if any, err := w.HasPendingDeliveries("b1"); err != nil || any {
		t.Errorf("F7 something is still to be sent: %v, %v", any, err)
	}
	if n, err := w.FailedTries("no such"); err != nil || n != 0 {
		t.Errorf("F7 of no email it says %d, %v; want 0", n, err)
	}
}

// TestOnlyWhatWasShownIsCleared: what came since the page was made stays, and a page that
// showed fewer than there would go clears nothing.
func TestOnlyWhatWasShownIsCleared(t *testing.T) { // GRD-R20
	t.Parallel()
	w := aWorld(t)
	fewer := w.mark
	fewer.Count = 2
	var mismatch *CountMismatchError
	if gone, left, err := w.ClearShownHeld(fewer); !errors.As(err, &mismatch) || mismatch.Expected != 2 || mismatch.Actual != 3 || gone != 0 || left != 3 {
		t.Errorf("GRD-R20 with a page of 2 it says %d gone, %d left, %v; want none, 3, and that 3 are not 2", gone, left, err)
	}
	// It is held a second later, however old it says it is.
	if err := w.CreateHeldSubmission(Submission{ID: "new", FormID: "f2", RawData: "{}", CreatedAt: time.Now().Add(time.Second)}, 9, 6, nil); err != nil {
		t.Fatal(err)
	}
	if gone, left, err := w.ClearShownHeld(w.mark); err != nil || gone != 3 || left != 1 {
		t.Errorf("GRD-R20 it says %d gone, %d left, %v; want 3 and 1", gone, left, err)
	}
	if held, err := w.HeldSubmissions(AllForms(), 9, 0); err != nil || len(held) != 1 || held[0].ID != "new" {
		t.Errorf("GRD-R20 held are %+v, %v; want the new one", held, err)
	}
	if _, _, err := w.ClearShownHeld(w.mark); err != nil {
		t.Errorf("GRD-R20 asked again, it says %v", err)
	}
	if _, err := w.DeleteHeld([]string{"new"}, AllForms()); err != nil {
		t.Fatal(err)
	}
	if mark, err := w.NewestHeld(); err != nil || mark != (HeldMark{}) {
		t.Errorf("GRD-R20 with nothing held the mark is %+v, %v; want an empty one", mark, err)
	}
}

// TestAnotherFileIsPutInWhole: after it every connection has the other's data. A file that
// is none changes nothing.
func TestAnotherFileIsPutInWhole(t *testing.T) { // T15-AC2
	t.Parallel()
	dir := t.TempDir()
	w := aWorld(t)
	reads, err := w.DB().Conn(t.Context()) // was open before
	if err != nil {
		t.Fatal(err)
	}
	defer reads.Close()
	before, err := w.Contents()
	if want := (Contents{Forms: 2, Messages: 6, Waitlists: 1}); err != nil || before != want {
		t.Fatalf("T15-AC2 there is %+v, %v; want %+v", before, err, want)
	}

	none := filepath.Join(dir, "none.db")
	if err := os.WriteFile(none, []byte(strings.Repeat("no database ", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{none, filepath.Join(dir, "missing.db")} {
		if err := w.CopyFrom(path); err == nil {
			t.Errorf("T15-AC2 %s was put in", filepath.Base(path))
		}
		if now, err := w.Contents(); err != nil || now != before {
			t.Errorf("T15-AC2 after %s there is %+v, %v; want %+v", filepath.Base(path), now, err, before)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "missing.db")); err == nil {
		t.Error("T15-AC2 the missing file was made")
	}

	other := filepath.Join(dir, "other.db")
	dataFile(t, other, "theirs")
	if err := w.CopyFrom(other); err != nil {
		t.Fatal(err)
	}
	if got := formsIn(t, w.Store); !slices.Equal(got, []string{"theirs"}) {
		t.Errorf("T15-AC2 the forms are %q, want the other's", got)
	}
	var form string
	if err := reads.QueryRowContext(t.Context(), "SELECT group_concat(id) FROM forms").Scan(&form); err != nil || form != "theirs" {
		t.Errorf("T15-AC2 a connection from before reads %q, %v; want the other's", form, err)
	}
	if err := w.CreateForm(Form{ID: "next", Name: "Next"}); err != nil {
		t.Errorf("T15-AC2 nothing can be written any more: %v", err)
	}

	memory, err := New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer memory.Close()
	if err := memory.CopyFrom(other); err == nil {
		t.Error("T15-AC2 a database without a file took another's data without a word")
	}
}

// TestAnOldFileIsBroughtUpToDateBeforeItIsUsed, and one that this can't help is refused.
func TestAnOldFileIsBroughtUpToDateBeforeItIsUsed(t *testing.T) { // T15-AC2
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	w := aWorld(t)
	path := filepath.Join(t.TempDir(), "old.db")
	dataFile(t, path, "old")
	do := func(query string) {
		t.Helper()
		s, _, err := openFile(path)
		if err == nil {
			_, err = s.Exec(query)
			err = errors.Join(err, s.Close())
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	do("ALTER TABLE forms DROP COLUMN webhook_url; DROP TABLE spam_signals")
	if err := w.Usable(path); err == nil || !strings.Contains(err.Error(), "forms.webhook_url") {
		t.Errorf("T15-AC2 of a file without a column it says %v, want its name", err)
	}
	if err := errors.Join(w.BringUpToDate(path), w.Usable(path)); err != nil {
		t.Errorf("T15-AC2 brought up to date it can't be used: %v", err)
	}
	do("DELETE FROM users")
	if err := w.Usable(path); err == nil || !strings.Contains(err.Error(), "anybody in users") {
		t.Errorf("T15-AC2 of a file that nobody can sign in to it says %v", err)
	}
	missing := filepath.Join(t.TempDir(), "missing.db")
	if err := w.BringUpToDate(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("T15-AC2 of a file that isn't there it says %v", err)
	}
	if err := w.Usable(missing); err == nil {
		t.Error("T15-AC2 a file that isn't there can be used")
	}
}

// TestAStartThatFindsTheDiskFullCanBeTriedAgain: wherever in a start the room ends, it is
// an error that says so. With room again a start goes, with all the data and one admin.
func TestAStartThatFindsTheDiskFullCanBeTriedAgain(t *testing.T) { // T15-AC2
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	// A file of an older version has less in it, so a start has much to write.
	old := filepath.Join(t.TempDir(), "old.db")
	dataFile(t, old, "mine")
	db, _, err := openFile(old)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO submissions (id, form_id, data) VALUES ('s1', 'mine', '{"message":"a price list"}');
		DROP TRIGGER submissions_fts_ai; DROP TRIGGER submissions_fts_ad; DROP TRIGGER submissions_fts_au;
		DROP TABLE submissions_fts; DROP TABLE spam_signals; DROP TABLE deliveries; DROP TABLE oauth_grants;
		ALTER TABLE forms DROP COLUMN webhook_url; VACUUM; PRAGMA wal_checkpoint(TRUNCATE)`)
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	filled, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		data  []byte
		forms []string
		found int
	}{{"a new file", nil, nil, 0}, {"a file of an older version", filled, []string{"mine"}, 1}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "data.db")
			failed := 0
			for room := len(c.data)/4096 + 1; ; room++ {
				if err := errors.Join(os.RemoveAll(path+"-wal"), os.RemoveAll(path+"-shm"), os.RemoveAll(path)); err != nil {
					t.Fatal(err)
				}
				if c.data != nil {
					if err := os.WriteFile(path, c.data, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				s, err := New(sqlfile.Address(path, fmt.Sprintf("_pragma=max_page_count(%d)", room)))
				whole := err == nil // there was room for all of it
				if err != nil {
					failed++
					if !strings.Contains(err.Error(), "full") {
						t.Errorf("T15-AC2 with room for %d pages it says %v, want that it is full", room, err)
					}
					if s, err = New(path); err != nil {
						t.Fatalf("T15-AC2 after a start with room for %d pages none goes: %v", room, err)
					}
				}
				users, err := s.ListUsers()
				if err != nil || len(users) != 1 || users[0].Username != "admin" {
					t.Errorf("T15-AC2 after room for %d pages the people are %+v, %v; want one admin", room, users, err)
				}
				if got := formsIn(t, s); !slices.Equal(got, c.forms) {
					t.Errorf("T15-AC2 after room for %d pages the forms are %q, want %q", room, got, c.forms)
				}
				if found, err := s.SearchSubmissions("price", AllForms(), 9); err != nil || len(found) != c.found {
					t.Errorf("T15-AC2 after room for %d pages a search finds %d, %v; want %d", room, len(found), err, c.found)
				}
				if err := s.Close(); err != nil {
					t.Error(err)
				}
				if whole {
					break
				}
			}
			if failed < 5 {
				t.Errorf("the room ended %d times, so this tests little", failed)
			}
			t.Logf("the room ended at %d places", failed)
		})
	}
}

// TestAStartWithoutAnAdminIsNone: without one nobody could sign in, and the log would say
// nothing of it.
func TestAStartWithoutAnAdminIsNone(t *testing.T) { // T15-AC2
	t.Parallel()
	path := filepath.Join(t.TempDir(), "data.db")
	dataFile(t, path, "mine")
	db, _, err := openFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DELETE FROM users; CREATE TRIGGER zz BEFORE INSERT ON users BEGIN SELECT RAISE(ABORT, 'zz-none'); END")
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	if s, err := New(path); err == nil || !strings.Contains(err.Error(), "zz-none") {
		t.Errorf("T15-AC2 the start says %v, want why there is no admin", err)
		if err == nil {
			s.Close()
		}
	}
}

// TestAWriteIsKnownByItsFirstWord: comments stand before many of the store's statements,
// and a write that isn't known as one would not wait for its turn.
func TestAWriteIsKnownByItsFirstWord(t *testing.T) { // T15-AC2
	t.Parallel()
	for query, want := range map[string]bool{
		"INSERT INTO a": true, "\n\t update a": true, "Delete\nFROM a": true, "REPLACE INTO a": true,
		"CREATE TABLE a": true, "DROP TABLE a": true, "ALTER TABLE a": true,
		"-- first\n-- second\nDELETE FROM a": true, "/* why */ /* and */ UPDATE a": true,
		"SELECT 1": false, "/* INSERT */ SELECT 1": false, "-- INSERT\nSELECT 1": false,
		"WITH a AS (SELECT 1) SELECT 1": false, "PRAGMA x": false, "BEGIN": false,
		"": false, "-- DELETE": false, "/* DELETE": false, "INSERTED": false,
	} {
		if got := writes(query); got != want {
			t.Errorf("T15-AC2 %q is a write: %v, want %v", query, got, want)
		}
	}
}

// TestATimeThatIsNoneIsTheZeroTime, whatever type the driver gives it in.
func TestATimeThatIsNoneIsTheZeroTime(t *testing.T) { // T15-AC2
	t.Parallel()
	at := time.Date(2026, 9, 19, 0, 54, 48, 0, time.UTC)
	for _, c := range []struct {
		stored any
		want   time.Time
	}{
		{at.In(time.FixedZone("", 3*3600)), at}, {"2026-09-19 00:54:48", at}, {[]byte("2026-09-19 00:54:48"), at},
		{"", time.Time{}}, {"tomorrow", time.Time{}}, {[]byte("tomorrow"), time.Time{}}, {nil, time.Time{}}, {int64(1), time.Time{}},
	} {
		if got := sqliteTimeValue(c.stored); got != c.want {
			t.Errorf("T15-AC2 %T %v is %v, want %v", c.stored, c.stored, got, c.want)
		}
	}
	for _, c := range []struct {
		ends time.Time
		want bool
	}{{time.Time{}, false}, {at.Add(time.Second), false}, {at, true}, {at.Add(-time.Second), true}} {
		if got := (APIToken{ExpiresAt: c.ends}).Expired(at); got != c.want {
			t.Errorf("T15-AC2 at %v a token that ends %v has ended: %v, want %v", at, c.ends, got, c.want)
		}
	}
}

// TestNamesForPeopleAndForms: what a page and the log call a person and a set of forms.
func TestNamesForPeopleAndForms(t *testing.T) { // T15-AC2
	t.Parallel()
	for name, want := range map[string]string{
		"ada": "AD", "a": "A", "ada lovelace": "AL", "ada.lovelace.king": "AL", "\u00e9mile": "\u00c9M", "\u4f60": "\u4f60", "": "?", " . ": "?",
	} {
		if got := (User{Username: name}).Initials(); got != want {
			t.Errorf("T15-AC2 the initials of %q are %q, want %q", name, got, want)
		}
	}
	for _, c := range []struct {
		scope FormScope
		says  string
		ids   []string
	}{{AllForms(), "all forms", nil}, {FormScope{}, "no forms", nil}, {OnlyForms(nil), "no forms", nil}, {OnlyForms([]string{" f1", "", "f2"}), "f1,f2", []string{"f1", "f2"}}} {
		if got := fmt.Sprint(c.scope); got != c.says || len(c.scope.IDs()) != len(c.ids) || len(c.ids) > 0 && !reflect.DeepEqual(c.scope.IDs(), c.ids) {
			t.Errorf("T15-AC2 a scope is called %q with %q, want %q with %q", got, c.scope.IDs(), c.says, c.ids)
		}
	}
}
