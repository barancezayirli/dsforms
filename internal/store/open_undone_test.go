package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// moments is a driver that calls out as one connection opens: before the file is
// opened, when it is and nothing has been read, and when all is done.
type moments struct {
	driver.Driver
	t    *testing.T
	path string
	at   [3]func()
}

func (m *moments) Open(address string) (driver.Conn, error) {
	at := m.at
	m.at = [3]func(){}
	if at[0] != nil {
		at[0]()
	}
	between := make(chan struct{})
	close(between)
	if at[1] != nil { // a lock on the file holds the connection there
		file, err := os.Stat(m.path)
		if err != nil {
			m.t.Fatal(err)
		}
		before := handles(m.t, file)
		between = make(chan struct{})
		go func() {
			defer close(between)
			for deadline := time.Now().Add(20 * time.Second); handles(m.t, file) == before; time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					m.t.Error("the file was not opened in 20 seconds")
					break
				}
			}
			at[1]()
		}()
	}
	conn, err := m.Driver.Open(address)
	<-between
	if at[2] != nil {
		at[2]()
	}
	return conn, err
}

// SQLite opens a file, and then its log by name. A restore that comes and is undone in
// between has the old file back at its name when all is done, so a look at the name
// does not see it. The connection then has the file that is gone, or one file with the
// log of the other. A visitor whose message goes there is told that it arrived.
//
// It is not parallel: it stands in for the driver.
func TestAConnectionOpenedWhileARestoreComesAndGoes(t *testing.T) { // T14-M4
	for _, tt := range []struct {
		what         string
		comes, isOff int // which of the moments
	}{
		{"it has the restored file and its log", 0, 2},
		{"it has the restored file and the log from before", 0, 1},
		{"it has the file from before and the restored one's log", 1, 2},
	} {
		for who, server := range map[string]bool{"the server": true, "a command": false} {
			t.Run(tt.what+", "+who, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "own.db")
				upload := path + ".upload"
				dataFile(t, path, "before")
				dataFile(t, upload, "restored")
				s, err := Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				s.DB().SetMaxIdleConns(0) // the write opens a connection, which then stays
				s.DB().SetMaxIdleConns(2)

				ok := func(errs ...error) {
					if err := errors.Join(errs...); err != nil {
						t.Error(err)
					}
				}
				hold := func(path, how, first string) (letGo func()) {
					db, err := sql.Open("sqlite", path+how)
					if err != nil {
						t.Fatal(err)
					}
					conn, err := db.Conn(context.Background())
					if err != nil {
						t.Fatal(err)
					}
					if _, err := conn.ExecContext(context.Background(), first); err != nil {
						t.Fatal(err)
					}
					return func() { conn.Close(); db.Close() }
				}
				const alone, write = "?_pragma=locking_mode(EXCLUSIVE)", "UPDATE forms SET name = name"
				unlock := func() {}
				if tt.comes == 1 {
					unlock = hold(path, alone, write)
				}
				how, first := "", "BEGIN IMMEDIATE" // a restore keeps the turn on the upload
				if tt.isOff == 1 {
					how, first = alone, write
				}
				over := hold(upload, how, first)

				move := func(from, to string) {
					for _, part := range []string{"-wal", "-shm", ""} {
						if err := os.Rename(from+part, to+part); err != nil && !(part != "" && errors.Is(err, fs.ErrNotExist)) {
							t.Error(err)
						}
					}
				}
				comes := func() {
					if server { // it lets go of the data first
						ok(s.pool.Close())
					}
					move(path, path+".rollback")
					move(upload, path)
					unlock()
				}
				isOff := func() {
					for _, part := range []string{"-wal", "", "-shm"} {
						if err := os.Remove(path + part); err != nil && !errors.Is(err, fs.ErrNotExist) {
							t.Error(err)
						}
					}
					move(path+".rollback", path)
					over()
				}
				real := registered
				defer func() { registered = real }()
				m := &moments{Driver: real, t: t, path: path}
				m.at[tt.comes], m.at[tt.isOff] = comes, isOff
				db := s.DB()
				registered = m
				_, told := db.Exec("INSERT INTO forms (id, name) VALUES ('late', 'late')")
				registered = real
				if t.Failed() {
					return
				}

				want := []string{"before", "since"}
				if told == nil {
					want = []string{"before", "late", "since"}
				}
				now, err := Open(path)
				if err == nil {
					err = errors.Join(now.CreateForm(Form{ID: "since", Name: "since"}), s.Close(), now.Close())
				}
				if err != nil {
					t.Fatalf("T14-M4 after a restore that was undone the data can't be served: %v", err)
				}
				now, err = Open(path)
				if err != nil {
					t.Fatalf("T14-M4 after a restore that was undone the data can't be opened: %v", err)
				}
				defer now.Close()
				var whole string
				if err := now.DB().QueryRow("PRAGMA integrity_check").Scan(&whole); err != nil || whole != "ok" {
					t.Errorf("T14-M4 the data is not whole: %q, %v", whole, err)
				}
				if got := formsIn(t, now); !slices.Equal(got, want) {
					t.Errorf("T14-M4 a write was told %v, and the data holds %q, want %q", told, got, want)
				}
			})
		}
	}
}
