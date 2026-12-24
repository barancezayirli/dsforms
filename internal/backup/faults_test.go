package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// TestARefusedFileIsTheFilesFault is F6 and GRD-R8: a file that cannot be validated is the
// file's fault, and must not claim otherwise.
func TestARefusedFileIsTheFilesFault(t *testing.T) {
	t.Parallel()
	live, _, _ := data(t, made{word: old, messages: 5}, made{word: restored, messages: 5})

	bad := filepath.Join(t.TempDir(), "not-a-database.db")
	if err := os.WriteFile(bad, []byte("this is not a database"), 0o644); err != nil {
		t.Fatalf("writing the bad upload: %v", err)
	}

	err := Restore(live, bad)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("Restore returned %v, want ErrRejected", err)
	}
	if errors.Is(err, ErrNotAttempted) {
		t.Errorf("Restore returned %v, but this one really is the uploaded file — "+
			"telling the operator otherwise sends them looking at the wrong thing", err)
	}
}

// TestStrippingFailuresAreSortedByWhoseFaultTheyAre is about the step
// after Validate. stripCredentials is the one step that can fail either way, so it is the one
// step that asks. Its VACUUM writes a second copy of the whole database, which
// is where a full disk lands, and reporting that as "that file was rejected"
// sends the operator to re-upload a file that was never the problem — while
// reporting a trigger in their schema as a server obstacle sends them looking
// for something that does not exist.
func TestStrippingFailuresAreSortedByWhoseFaultTheyAre(t *testing.T) {
	t.Parallel()
	live, _, uploadPath := data(t, made{word: old, messages: 5}, made{word: restored, messages: 5})

	// Something else holding the staged file. Not the file's contents, so the
	// operator's copy is fine and re-uploading it cannot help.
	holder, err := sql.Open("sqlite", uploadPath)
	if err != nil {
		t.Fatalf("opening a second connection: %v", err)
	}
	defer holder.Close()
	tx, err := holder.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(
		`INSERT INTO forms (id, name, email_to) VALUES ('pin', 'Pin', 'p@q.com')`,
	); err != nil {
		t.Fatalf("taking the write lock: %v", err)
	}
	defer tx.Rollback()

	err = Restore(live, uploadPath)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("Restore returned %v, want ErrRejected", err)
	}
	if !errors.Is(err, ErrNotAttempted) {
		t.Errorf("Restore returned %v, want it to carry ErrNotAttempted: the file "+
			"is locked, not malformed, so re-exporting and re-uploading it is the "+
			"one thing that cannot help", err)
	}
}

// machineFault decides a claim, so what it does with an answer it does not
// recognise is the whole of it.
func TestMachineFaultClaimsNothingItDoesNotKnow(t *testing.T) {
	t.Parallel()

	coded := func(code int) error {
		return fmt.Errorf("wrapped: %w", &codedError{code: code})
	}

	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"busy is the machine", coded(5), true},
		{"another that is in the way is the machine", coded(15), true},
		{"disk full is the machine", coded(13), true},
		{"io error is the machine", coded(10), true},
		// The extended codes SQLite actually returns, not the bare primaries.
		{"an extended io error is still the machine", coded(10 | 12<<8), true},
		{"an extended full is still the machine", coded(13 | 2<<8), true},
		{"a constraint is the file", coded(19), false},
		{"corruption is the file", coded(11), false},
		{"not a database is the file", coded(26), false},
		{"a code nobody listed is the file", coded(99), false},
		{"an error with no code at all is the file", errors.New("something"), false},
		{"and nil claims nothing", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := machineFault(tc.err); got != tc.want {
				t.Errorf("machineFault(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// codedError carries a SQLite result code the way the driver's own error does.
type codedError struct{ code int }

func (e *codedError) Error() string { return fmt.Sprintf("sqlite error (%d)", e.code) }

func (e *codedError) Code() int { return e.code }

// TestValidationFailuresAreSortedToo closes the mechanism rather than the
// instance.
//
// Validate reads the same staged file stripCredentials does — integrity_check
// walks every page of it — so it fails for the same two kinds of reason, and
// sorting one step while leaving the other to blame the upload leaves the same
// wrong answer one line higher.
func TestValidationFailuresAreSortedToo(t *testing.T) {
	t.Parallel()
	live, _, uploadPath := data(t, made{word: old, messages: 5}, made{word: restored, messages: 5})

	// Out of WAL mode, so a writer blocks the reader integrity_check is. In WAL
	// mode it would read the snapshot happily and this would prove nothing.
	prep, err := sql.Open("sqlite", uploadPath)
	if err != nil {
		t.Fatalf("opening the upload: %v", err)
	}
	var mode string
	if err := prep.QueryRow("PRAGMA journal_mode=DELETE").Scan(&mode); err != nil {
		t.Fatalf("switching journal mode: %v", err)
	}
	if !strings.EqualFold(mode, "delete") {
		t.Fatalf("upload is in %q mode, want delete", mode)
	}
	if err := prep.Close(); err != nil {
		t.Fatalf("closing: %v", err)
	}

	// EXCLUSIVE, not the RESERVED a plain write takes: a reserved lock still lets
	// readers in, and integrity_check is a reader. An earlier version of this
	// test used a plain transaction and Validate sailed straight through it.
	holder, err := sql.Open("sqlite", uploadPath)
	if err != nil {
		t.Fatalf("opening a second connection: %v", err)
	}
	defer holder.Close()
	conn, err := holder.Conn(context.Background())
	if err != nil {
		t.Fatalf("taking a connection: %v", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(context.Background(), "BEGIN EXCLUSIVE"); err != nil {
		t.Fatalf("taking the exclusive lock: %v", err)
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")

	// It really is Validate that refuses, not a later step.
	if err := Validate(uploadPath); err == nil {
		t.Fatal("the fixture does not make Validate fail, so it proves nothing")
	}

	err = Restore(live, uploadPath)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("Restore returned %v, want ErrRejected", err)
	}
	if !errors.Is(err, ErrNotAttempted) {
		t.Errorf("Restore returned %v, want it to carry ErrNotAttempted: the file "+
			"could not be read, which is not the same as it being a bad file, and "+
			"re-uploading the same bytes hits the same wall", err)
	}
}
