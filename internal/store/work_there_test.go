package store

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/barancezayirli/formward/internal/sqlfile"
)

// TestOnlyADatabaseThatWasMadeIsOpenedThere: a database that is gone, or emptied, must not
// be made anew, or all of it would look deleted (design of phase 2, E3).
func TestOnlyADatabaseThatWasMadeIsOpenedThere(t *testing.T) { // ORG-AC19, E3
	t.Parallel()
	dir := t.TempDir()
	missing, empty, madeOne := filepath.Join(dir, "missing.db"), filepath.Join(dir, "empty.db"), filepath.Join(dir, "made.db")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{missing, empty} {
		if s, err := OpenWorkThere(path); err == nil {
			s.Close()
			t.Errorf("E3 %s is opened", filepath.Base(path))
		}
	}
	if _, err := os.Stat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("E3 a file was made: %v", err)
	}
	if info, err := os.Stat(empty); err != nil || info.Size() != 0 {
		t.Errorf("E3 the empty file holds something now: %v, %v", info, err)
	}
	s, err := OpenWork(madeOne)
	if err == nil {
		err = s.Close()
	}
	if err == nil {
		s, err = OpenWorkThere(madeOne)
	}
	if err != nil {
		t.Fatalf("E3 one that was made is not opened: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestAnOrganizationKeepsFewPagesInMemory: hundreds of them are open at once, and SQLite never
// gives back a page that a connection has read. So each connection keeps few, whichever it is of
// its pool. An install has one database, and keeps what SQLite keeps by itself.
func TestAnOrganizationKeepsFewPagesInMemory(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	const few = 10
	// PRAGMA cache_size is of one connection: pages, or KiB where it is below zero.
	keeps := func(t *testing.T, conn *sql.Conn) (n int) {
		t.Helper()
		if err := conn.QueryRowContext(t.Context(), "PRAGMA cache_size").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	connect := func(t *testing.T, db *sql.DB) *sql.Conn {
		t.Helper()
		conn, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return conn
	}
	plain, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	asked := connect(t, plain)
	defer asked.Close()
	own := keeps(t, asked)
	if own == few {
		t.Fatalf("SQLite keeps %d by itself, so this tests nothing", own)
	}

	asItIs := func(path string) string { return path }
	for _, tc := range []struct {
		name, file string
		made, open func(string) (*Store, error)
		path       func(string) string
		want       int
	}{
		{"an organization's that is there", "data.db", OpenWork, OpenWorkThere, asItIs, few},
		{"GRD-R5 one whose name looks like an address with options", "what?_pragma=cache_size(7)", OpenWork, OpenWorkThere, asItIs, few},
		{"GRD-R5 one by an address with an option", "data.db", OpenWork, OpenWorkThere,
			func(path string) string { return sqlfile.Address(path, "_pragma=max_page_count(7777)") }, few},
		{"an organization's as it is made", "data.db", OpenWork, OpenWork, asItIs, own},
		{"an install's", "data.db", New, New, asItIs, own},
		{"an install's that is there", "data.db", New, Open, asItIs, own},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), tc.file)
			s, err := tc.made(path)
			if err == nil {
				err = s.Close()
			}
			if err == nil {
				s, err = tc.open(tc.path(path))
			}
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			s.DB().SetMaxIdleConns(0) // so whoever comes after these have gone gets a new one
			var atOnce []*sql.Conn
			for range 4 { // each stays open, so the next is another
				atOnce = append(atOnce, connect(t, s.DB()))
			}
			for n, conn := range atOnce {
				if got := keeps(t, conn); got != tc.want {
					t.Errorf("E12 connection %d of %d at once has a cache_size of %d, want %d", n+1, len(atOnce), got, tc.want)
				}
			}
			for _, conn := range atOnce {
				if err := conn.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if n := s.DB().Stats().OpenConnections; n != 0 {
				t.Fatalf("%d connections are still open, so none is opened later", n)
			}
			later := connect(t, s.DB())
			defer later.Close()
			if got := keeps(t, later); got != tc.want {
				t.Errorf("E12 a connection that is opened later has a cache_size of %d, want %d", got, tc.want)
			}
			if tc.path(path) == path {
				return
			}
			var pages int
			if err := later.QueryRowContext(t.Context(), "PRAGMA max_page_count").Scan(&pages); err != nil || pages != 7777 {
				t.Errorf("GRD-R5 the option of the address did nothing: %d, %v", pages, err)
			}
		})
	}
}
