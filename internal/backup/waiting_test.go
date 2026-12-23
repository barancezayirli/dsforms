package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// An email to a waitlist that was under way when a backup was made. The backup doesn't
// know whom it reached after that, so nobody who waits in it is sent one by a restore:
// each is marked as not sent, and why. What the worker does then is in the root package.

const maybeSent = "Restored from a backup, so it may have been sent already."

// theEmails are the emails to waitlists in the database at path, a text for each
// person: "b1 p1@example.com sent 0 ", with the tries and the reason.
func theEmails(t *testing.T, path string) []string {
	t.Helper()
	return asked(t, path, "SELECT concat_ws(' ', broadcast_id, email, status, attempts, error) FROM deliveries ORDER BY broadcast_id, email")
}

func states(t *testing.T, path string) []string {
	t.Helper()
	return asked(t, path, "SELECT id || ' ' || status FROM broadcasts ORDER BY id")
}

// anEmail makes an email to the waitlist of the database at path, one person for each
// of these states: a status, the number of tries, and the reason.
func anEmail(t *testing.T, path, id string, states ...[3]string) {
	t.Helper()
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	list := "of-" + id
	if err := s.CreateWaitlist(store.Waitlist{ID: list, Name: "Launch"}); err != nil {
		t.Fatal(err)
	}
	do := func(query string, args ...any) {
		if _, err := s.DB().Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	do("INSERT INTO broadcasts (id, waitlist_id, subject, body, status) VALUES (?, ?, 'News', 'We open soon.', 'sending')", id, list)
	for i, one := range states {
		do("INSERT INTO deliveries (id, broadcast_id, email, status, attempts, error) VALUES (?, ?, ?, ?, ?, ?)",
			fmt.Sprint(id, "-", i), id, fmt.Sprintf("p%d@example.com", i), one[0], one[1], one[2])
	}
}

// What versions keep beside someone's email. The first is of 1.3.0, which knew that
// the email had gone; the second is of an email that is with the mail server.
const (
	goneUnsaved = "delivered, but the result could not be saved (database is locked) — this address may receive the broadcast more than once"
	withServer  = "The mail server has not confirmed this email yet, so it may have arrived."
	unconfirmed = "The mail server did not confirm this email, so it may have arrived."
	refused     = "send mail: RCPT: 550 no such mailbox"
	later       = "send mail: RCPT: 451 try again later"
)

// TestAnEmailThatWasUnderWayInABackupHasEndedAfterTheRestore is for each state that
// someone's email can have, in the same file as one that had ended.
func TestAnEmailThatWasUnderWayInABackupHasEndedAfterTheRestore(t *testing.T) { // GRD-AC14, F7, fix-end R1
	t.Parallel()
	live, path, uploaded := data(t, made{word: old, messages: 5}, made{word: restored, messages: 5})
	anEmail(t, uploaded, "ended", [3]string{"sent", "0", ""}, [3]string{"failed", "3", refused})
	anEmail(t, uploaded, "going",
		[3]string{"sent", "0", ""},
		[3]string{"sent", "2", ""},
		[3]string{"failed", "3", refused},
		[3]string{"failed", "1", unconfirmed},
		[3]string{"pending", "0", ""},
		[3]string{"pending", "1", later},
		[3]string{"pending", "2", refused},
		[3]string{"pending", "1", goneUnsaved},
		[3]string{"failed", "1", withServer},
	)
	anEmail(t, uploaded, "new", [3]string{"pending", "0", ""}, [3]string{"pending", "0", ""})
	anEmail(t, uploaded, "nobody") // all were removed from the waitlist meanwhile
	change(t, uploaded, "UPDATE broadcasts SET status = 'done' WHERE id = 'ended'")
	if err := Restore(live, uploaded); err != nil {
		t.Fatal(err)
	}

	if got, want := states(t, path), []string{"ended done", "going done", "new done", "nobody done"}; !slices.Equal(got, want) {
		t.Errorf("F7 the emails are %q, want %q", got, want)
	}
	got := theEmails(t, path)
	want := []string{
		"ended p0@example.com sent 0 ", "ended p1@example.com failed 3 " + refused,
		"going p0@example.com sent 0 ", "going p1@example.com sent 2 ",
		"going p2@example.com failed 3 " + refused, "going p3@example.com failed 1 " + unconfirmed,
		"going p4@example.com failed 0 " + maybeSent, "going p5@example.com failed 1 " + maybeSent, "going p6@example.com failed 2 " + maybeSent,
		"", "", // below
		"new p0@example.com failed 0 " + maybeSent, "new p1@example.com failed 0 " + maybeSent,
	}
	if len(got) != len(want) {
		t.Fatalf("F7 there are %d people, want %d: %q", len(got), len(want), got)
	}
	for i := range want {
		if want[i] != "" && got[i] != want[i] {
			t.Errorf("F7 it is %q, want %q", got[i], want[i])
		}
	}
	// It is known that the first of these had it. Of the other nobody knows, and either
	// sentence says so.
	if known := got[9]; !strings.HasPrefix(known, "going p7@example.com sent ") && known != "going p7@example.com failed 1 "+goneUnsaved {
		t.Errorf("F7 of one that is known to have gone out it says %q", known)
	}
	if open := got[10]; open != "going p8@example.com failed 1 "+unconfirmed && open != "going p8@example.com failed 1 "+maybeSent {
		t.Errorf("F7 of one that was with the mail server it says %q", open)
	}
}

// TestAnEmailThatWasUnderWayIn130HasEndedAfterTheRestore is for the data file that
// 1.3.0 left, stopped in the middle of an email to a waitlist.
func TestAnEmailThatWasUnderWayIn130HasEndedAfterTheRestore(t *testing.T) { // GRD-AC14, F7, fix-end R1
	t.Parallel()
	live, path, uploaded := data(t, made{word: old}, made{word: restored})
	content, err := os.ReadFile(filepath.Join("..", "..", "testdata", "upgrade", "v1.3.0.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(uploaded, content, 0o600); err != nil {
		t.Fatal(err)
	}
	was := theEmails(t, uploaded)
	if err := Restore(live, uploaded); err != nil {
		t.Fatal(err)
	}
	now := theEmails(t, path)
	if len(now) != len(was) {
		t.Fatalf("F7 there are %d people, want %d", len(now), len(was))
	}
	waited := 0
	for i, one := range was {
		start, _, waits := strings.Cut(one, " pending ")
		if !waits {
			if now[i] != one {
				t.Errorf("F7 %q became %q", one, now[i])
			}
			continue
		}
		waited++
		if !strings.HasPrefix(now[i], start+" failed ") || !strings.HasSuffix(now[i], " "+maybeSent) {
			t.Errorf("F7 %q became %q, want it not sent, with %q", one, now[i], maybeSent)
		}
	}
	if waited == 0 {
		t.Fatal("nobody waits in that file, so this is not what it is about")
	}
	for _, one := range states(t, path) {
		if !strings.HasSuffix(one, " done") {
			t.Errorf("F7 an email goes on after the restore: %q", one)
		}
	}
}

// TestARefusedRestoreEndsNoEmail: what waits in the data in use goes on as it was.
func TestARefusedRestoreEndsNoEmail(t *testing.T) { // F6, F7, fix-end R1
	t.Parallel()
	dir := t.TempDir()
	path, uploaded := filepath.Join(dir, "live.db"), filepath.Join(dir, "upload.db")
	made{word: old}.at(t, path)
	made{word: restored}.at(t, uploaded)
	anEmail(t, path, "going", [3]string{"sent", "0", ""}, [3]string{"pending", "1", later}, [3]string{"pending", "0", ""})
	anEmail(t, uploaded, "theirs", [3]string{"pending", "0", ""})
	without(t, uploaded, []string{"users.password"})
	live, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	was := append(theEmails(t, path), states(t, path)...)
	blamesTheUpload(t, Restore(live, uploaded))
	if now := append(theEmails(t, path), states(t, path)...); !slices.Equal(now, was) {
		t.Errorf("F6 it was refused, and the emails are %q, want %q", now, was)
	}
}

// TestAFileWhoseEmailsCanNotBeEndedIsRefused, and the upload is the reason: its tables
// don't take what has to be written. Without an email that is under way it is restored.
func TestAFileWhoseEmailsCanNotBeEndedIsRefused(t *testing.T) { // F6, F7, fix-end Q3
	t.Parallel()
	for name, tc := range map[string]struct {
		table, takes string
		waits        [3]string
	}{
		"nobody can be marked as not sent": {"deliveries", "status <> 'failed'", [3]string{"pending", "0", ""}},
		"nobody can be marked as sent":     {"deliveries", "status <> 'sent'", [3]string{"pending", "1", goneUnsaved}},
		"no reason can be kept":            {"deliveries", "length(error) < 9", [3]string{"pending", "0", ""}},
		"no email can end":                 {"broadcasts", "status <> 'done'", [3]string{"pending", "0", ""}},
	} {
		for _, waits := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, and one waits: %v", name, waits), func(t *testing.T) {
				t.Parallel()
				before := made{word: old, messages: 5}
				live, path, uploaded := data(t, before, made{word: restored, messages: 5})
				table := asked(t, uploaded, "SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?", tc.table)[0]
				change(t, uploaded, "DROP TABLE "+tc.table, table[:strings.LastIndex(table, ")")]+", CHECK ("+tc.takes+"))")
				if !waits {
					if err := Restore(live, uploaded); err != nil {
						t.Fatalf("F6 nothing waits in it, and it is refused: %v", err)
					}
					return
				}
				anEmail(t, uploaded, "going", tc.waits)
				err := Restore(live, uploaded)
				blamesTheUpload(t, err)
				before.serves(t, live, path, filepath.Base(uploaded))
			})
		}
	}
}

// closesTheFile is a store beside whom the upload can no longer be written, from when
// it was found to be usable: something of this computer is the reason.
type closesTheFile struct{ *store.Store }

func (s closesTheFile) Usable(path string) error {
	return errors.Join(s.Store.Usable(path), os.Chmod(path, 0o400))
}

func TestAnEmailThatCanNotBeEndedBecauseOfThisComputerIsNotTheFilesFault(t *testing.T) { // F6, F7, fix-end Q3
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root writes to every file")
	}
	before := made{word: old, messages: 5}
	live, path, uploaded := data(t, before, made{word: restored, messages: 5})
	anEmail(t, uploaded, "going", [3]string{"pending", "0", ""})
	if err := Restore(closesTheFile{live}, uploaded); !errors.Is(err, ErrRejected) || !errors.Is(err, ErrNotAttempted) {
		t.Errorf("F6 it is refused with %v, want this computer to be the reason", err)
	}
	// What SQLite keeps beside the upload can't be written into it either.
	name := filepath.Base(uploaded)
	before.serves(t, live, path, name, name+"-wal", name+"-shm")
}
