package backup_test

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// A copy that fails leaves nothing in its folder, neither a part of it nor what SQLite keeps beside
// it: every message is in one, and on a full disk it takes what is left (ORG-AC31).

// toCopy is a database in use, and how it is copied.
type toCopy struct {
	db     *sql.DB
	copies func(db *sql.DB, to string, on ...backup.Disk) error
	table  string // what fills it
	// moments is how many there are at which a file can be too large: taking out who is signed in
	// needs none that is larger than the copy was before.
	moments int
	// coarse is by how much more room there is each time until it could be enough, and fine from there on.
	coarse, fine uint64
}

// holds is what tells one content of it from another.
func (c toCopy) holds(t *testing.T, db *sql.DB) (content string) {
	t.Helper()
	if err := db.QueryRow("SELECT count(*) || ' rows, ' || (SELECT count(*) FROM sqlite_master) || ' in the schema, ' || " +
		"coalesce(sum(length(CAST(id AS TEXT))), 0) || ' bytes of ids' FROM " + c.table).Scan(&content); err != nil {
		t.Fatal(err)
	}
	return content
}

// largeWork is the path of the database of an organization with many messages.
func largeWork(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mine.db")
	s := workAt(t, path, "f1")
	if _, err := s.DB().Exec("WITH RECURSIVE one(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM one WHERE n < 300) " +
		"INSERT INTO submissions (id, form_id, data, ip, created_at) SELECT printf('m-%05d', n), 'f1', json_object('message', hex(randomblob(500))), '', '2026-12-01 00:00:00' FROM one"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// inUse opens it as the service does, with few pages in memory: SQLite writes to a copy long before
// all of it is read.
func inUse(t *testing.T, path string) *sql.DB {
	t.Helper()
	s, err := store.OpenWorkThere(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s.DB()
}

// mainInUse is the main database of a service, where many are signed in: that is taken out of a copy.
func mainInUse(t *testing.T) *sql.DB {
	t.Helper()
	m, err := service.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	ada, err := m.CreateAccount("ada@people.example", "a long passphrase", "2027-01")
	if err != nil {
		t.Fatal(err)
	}
	for range 400 {
		if _, err := m.CreateSession(ada, 1<<40); err != nil {
			t.Fatal(err)
		}
	}
	return m.DB()
}

// standsIn is the name of everything in a folder.
func standsIn(t *testing.T, folder string) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range entries {
		names = append(names, one.Name())
	}
	return names
}

// TestACopyOnAFullDiskLeavesNothing, whenever the disk is full: page by page while the content is written, of the
// main database every four pages, and in small steps from there on until it is enough, as what lets somebody in is
// taken out. What is copied stays as it is.
func TestACopyOnAFullDiskLeavesNothing(t *testing.T) { // T32, ORG-AC31
	t.Parallel()
	const page = 4096
	for name, makes := range map[string]func(t *testing.T) toCopy{
		"of an organization": func(t *testing.T) toCopy {
			return toCopy{inUse(t, largeWork(t)), backup.CopyTo, "submissions", 2, page, page / 16}
		},
		"of it, as the service's": func(t *testing.T) toCopy {
			return toCopy{inUse(t, largeWork(t)), backup.CopyServiceTo, "submissions", 2, page, page / 16}
		},
		// Each takes far longer here.
		"of the main database": func(t *testing.T) toCopy {
			return toCopy{mainInUse(t), backup.CopyServiceTo, "users", 1, 4 * page, page}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) { // the limit is one for a whole process
				return
			}
			c := makes(t)
			was := c.holds(t, c.db)
			first := filepath.Join(t.TempDir(), "first.db")
			if err := c.copies(c.db, first); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(first)
			if err != nil {
				t.Fatal(err)
			}
			whole := uint64(info.Size()) // more is needed on the way, and never less

			folder := t.TempDir()
			to := filepath.Join(folder, "copy.db")
			moments, left := map[string]int{}, map[string][]string{}
			size := uint64(0)
			for ; ; size += c.coarse {
				if size >= whole {
					size -= c.coarse - c.fine
				}
				back := ownprocess.FilesUpTo(t, size)
				err := c.copies(c.db, to)
				back()
				if err == nil {
					break
				}
				if size > 4*whole {
					t.Fatalf("with room for %d bytes in each file, and %d in the copy, it is still %v", size, whole, err)
				}
				moment := "as the content is written"
				if strings.Contains(err.Error(), "stripping credentials") {
					moment = "as it is stripped"
				}
				moments[moment]++
				for _, one := range standsIn(t, folder) {
					left[moment] = append(left[moment], fmt.Sprintf("%s at %d", one, size))
					if err := os.Remove(filepath.Join(folder, one)); err != nil {
						t.Fatal(err)
					}
				}
				if is := c.holds(t, c.db); is != was {
					t.Fatalf("a copy that failed with room for %d bytes changed what is copied: %s, want %s", size, is, was)
				}
			}
			for moment, names := range left {
				t.Errorf("ORG-AC31 on a disk that is full %s it leaves %d files in %d failures, the first and the last: %s, %s",
					moment, len(names), moments[moment], names[0], names[len(names)-1])
			}
			if len(moments) != c.moments || size <= whole-c.coarse {
				t.Errorf("it failed %v, and there was enough with %d of %d bytes; want %d moments, or this tests less than it says", moments, size, whole, c.moments)
			}
			if is := standsIn(t, folder); !slices.Equal(is, []string{"copy.db"}) {
				t.Errorf("ORG-AC31 with enough room there is %q, want the copy alone", is)
			}
			made, err := sql.Open("sqlite", to)
			if err != nil {
				t.Fatal(err)
			}
			defer made.Close()
			if is := c.holds(t, made); is != was {
				t.Errorf("ORG-AC31 the copy holds %s, want %s", is, was)
			}
			var sound string
			if err := c.db.QueryRow("PRAGMA integrity_check").Scan(&sound); err != nil || sound != "ok" {
				t.Errorf("ORG-AC31 what was copied is %q, %v", sound, err)
			}
		})
	}
}

// TestACopyThatIsNotMadeLeavesNothing, for a reason of its own: there is no room from the start, what
// is copied can't be read to its end, or the disk is full as who is signed in is taken out.
func TestACopyThatIsNotMadeLeavesNothing(t *testing.T) { // T32, ORG-AC31
	t.Parallel()
	none := backup.Disk{Free: func(string) (uint64, error) { return 0, nil }}
	damaged := func(t *testing.T) *sql.DB {
		path := largeWork(t)
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i := len(content) / 4096 * 3 / 4 * 4096; i < len(content); i++ { // the last quarter
			content[i] = 'z'
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		return inUse(t, path)
	}
	// Whoever is taken out has a number counted that has no next one, which SQLite says as it says
	// that a disk is full.
	fills := func(t *testing.T) *sql.DB {
		db := mainInUse(t)
		for _, one := range []string{
			"CREATE TABLE zz_full (id INTEGER PRIMARY KEY AUTOINCREMENT)", "INSERT INTO zz_full VALUES (9223372036854775807)",
			"CREATE TRIGGER zz_fills BEFORE DELETE ON sessions BEGIN INSERT INTO zz_full (id) VALUES (NULL); END",
		} {
			if _, err := db.Exec(one); err != nil {
				t.Fatal(err)
			}
		}
		return db
	}
	work := func(t *testing.T) *sql.DB { return inUse(t, largeWork(t)) }
	for name, tc := range map[string]struct {
		copies func(*sql.DB, string, ...backup.Disk) error
		of     func(t *testing.T) *sql.DB
		on     []backup.Disk
		says   string
	}{
		"of an organization, without room":       {backup.CopyTo, work, []backup.Disk{none}, "not enough room"},
		"of the service, without room":           {backup.CopyServiceTo, mainInUse, []backup.Disk{none}, "not enough room"},
		"of an organization that is damaged":     {backup.CopyTo, damaged, nil, "malformed"},
		"of a damaged one, as the service's":     {backup.CopyServiceTo, damaged, nil, "malformed"},
		"of the service, full as it is stripped": {backup.CopyServiceTo, fills, nil, "clearing sessions"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, folder := tc.of(t), t.TempDir()
			if err := tc.copies(db, filepath.Join(folder, "copy.db"), tc.on...); err == nil || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("it says %v, want an error with %q", err, tc.says)
			}
			if is := standsIn(t, folder); len(is) > 0 {
				t.Errorf("ORG-AC31 it leaves %q", is)
			}
		})
	}
}

// TestWantOfRoomIsSaidWhereWhatIsLeftStaysToo: the copy isn't begun for want of room, and what stands beside
// its name can't be taken away. Whoever asked reads how much is missing all the same.
func TestWantOfRoomIsSaidWhereWhatIsLeftStaysToo(t *testing.T) { // T32, ORG-AC31, N8
	t.Parallel()
	db := inUse(t, largeWork(t))
	for name, copies := range map[string]func(*sql.DB, string, ...backup.Disk) error{"of an organization": backup.CopyTo, "of the service": backup.CopyServiceTo} {
		to := filepath.Join(t.TempDir(), "copy.db")
		stays := filepath.Join(to+"-wal", "zz")
		if err := os.MkdirAll(stays, 0o700); err != nil {
			t.Fatal(err)
		}
		err := copies(db, to, backup.Disk{Free: func(string) (uint64, error) { return 0, nil }})
		if short, out := backup.OutOfRoom(err); !out || short <= 0 {
			t.Errorf("ORG-AC31 %s: it says %v, and that %d bytes are missing (%v); want how many there are", name, err, short, out)
		}
		if err == nil || !strings.Contains(err.Error(), to+"-wal") {
			t.Errorf("ORG-AC31 %s: it says %v, and not what is left there", name, err)
		}
	}
}

// TestACopyThatIsThereStays: a name that is taken is an error, and the copy that has it is not taken for
// what this one left.
func TestACopyThatIsThereStays(t *testing.T) { // T32, ORG-AC31
	t.Parallel()
	db := inUse(t, largeWork(t))
	for name, copies := range map[string]func(*sql.DB, string, ...backup.Disk) error{"of an organization": backup.CopyTo, "of the service": backup.CopyServiceTo} {
		to := filepath.Join(t.TempDir(), "copy.db")
		if err := copies(db, to); err != nil {
			t.Fatal(err)
		}
		was, err := os.ReadFile(to)
		if err != nil {
			t.Fatal(err)
		}
		if err := copies(db, to); err == nil {
			t.Errorf("ORG-AC31 %s: a copy is made over one that is there", name)
		}
		if is, err := os.ReadFile(to); err != nil || !bytes.Equal(is, was) {
			t.Errorf("ORG-AC31 %s: of %d bytes that were there %d are left, %v", name, len(was), len(is), err)
		}
	}
}
