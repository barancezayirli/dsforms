package cli

import (
	"bytes"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A halted program keeps its locks, and SQLite takes some for a few microseconds in which nobody
// else can begin to read: it counts on the other to go on. Whoever comes to a database that was
// halted there asks for ten seconds, and is told "locking protocol". Of a program that goes on
// this is nothing, so no test may be about it.

// Where SQLite locks: https://www.sqlite.org/walformat.html, 2.3 for the -shm, and "os.h" of its
// source for the database.
const (
	writeLock   = 120
	recoverLock = 122 // after it come the five marks of those who read
	markLocks   = 123
	shmUse      = 128
	pendingLock = 0x40000000
	sharedLocks = pendingLock + 2
	sharedCount = 510
)

// lockable is a file whose locks are asked for. It stays open until the test ends: closing any of
// a file takes the locks of this whole program away from it.
type lockable struct {
	fd       int
	dev, ino uint64
}

// opened is the file that is at path now, or nil.
func (p *process) opened(path string) *lockable {
	p.t.Helper()
	var is syscall.Stat_t
	err := syscall.Stat(path, &is)
	if err == nil {
		for _, one := range p.asked[path] {
			if one.dev == uint64(is.Dev) && one.ino == is.Ino {
				return one
			}
		}
		var fd int
		if fd, err = syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC, 0); err == nil {
			p.t.Cleanup(func() { _ = syscall.Close(fd) })
			if err = syscall.Fstat(fd, &is); err == nil {
				one := &lockable{fd, uint64(is.Dev), is.Ino}
				if p.asked == nil {
					p.asked = map[string][]*lockable{}
				}
				p.asked[path] = append(p.asked[path], one)
				return one
			}
		}
	}
	if !errors.Is(err, fs.ErrNotExist) {
		p.t.Fatalf("the locks of %s: %v", path, err)
	}
	return nil
}

// alone is whether another program has a part of a file for itself.
func (p *process) alone(f *lockable, start, length int64) bool {
	p.t.Helper()
	lock := syscall.Flock_t{Type: syscall.F_RDLCK, Start: start, Len: length}
	if err := syscall.FcntlFlock(uintptr(f.fd), syscall.F_GETLK, &lock); err != nil {
		p.t.Fatal(err)
	}
	return lock.Type != syscall.F_UNLCK
}

// blocks is whether nobody could begin to read this database now.
func (p *process) blocks(path string) bool {
	p.t.Helper()
	if db := p.opened(path); db == nil {
		return false
	} else if p.alone(db, pendingLock, 1) || p.alone(db, sharedLocks, sharedCount) {
		return true
	}
	shm := p.opened(path + "-shm")
	if shm == nil {
		return false
	}
	if p.alone(shm, recoverLock, shmUse-recoverLock+1) {
		return true
	}
	if !p.alone(shm, writeLock, 1) {
		return false
	}
	// Whoever writes hinders nobody who reads, but for the moment in which the two copies of the
	// head differ, or before there is one.
	head := make([]byte, 96)
	n, err := syscall.Pread(shm.fd, head, 0)
	if err != nil {
		p.t.Fatal(err)
	}
	return n < len(head) || head[12] == 0 || !bytes.Equal(head[:48], head[48:])
}

// midway is whether the command was halted where nobody could begin to read one of these. What is
// called while it is halted returns then, and is called again a little later.
func (p *process) midway(paths ...string) bool {
	p.t.Helper()
	for _, path := range paths {
		if p.blocks(path) {
			p.again = true
			return true
		}
	}
	return false
}

// databasesIn is every database in the folder of the service, and in these.
func (p *process) databasesIn(folders []string) (all []string) {
	p.t.Helper()
	for _, folder := range append([]string{os.Getenv("HOSTED_DIR")}, folders...) {
		if folder == "" {
			continue
		}
		if err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err == nil && d.Type().IsRegular() && strings.HasSuffix(path, ".db") {
				all = append(all, path)
			}
			return err
		}); err != nil {
			p.t.Fatal(err)
		}
	}
	return all
}

// holdsLock, when it is set, makes this test binary take one of heldLocks of the database that it
// is told, and keep it until it finds the file letGo in the same folder.
const (
	holdsLock = "CLI_TEST_HOLDS_LOCK"
	holdsNow  = "zz-holds"
	letGo     = "zz-let-go"
)

var heldLocks = map[string]struct {
	in            string // what comes after the path of the database
	start, length int64
	half          bool // with only one copy of the head of the -shm written
	hinders       bool // whoever wants to read
}{
	"the marks of all who read":      {"-shm", markLocks, 5, false, true},
	"a head that is written by half": {"-shm", writeLock, 1, true, true},
	"the database for itself":        {"", pendingLock, 2 + sharedCount, false, true},
	"a write":                        {"-shm", writeLock, 1, false, false},
}

// holds is what the other program does.
func holds(lock, path string) error {
	one := heldLocks[lock]
	f, err := os.OpenFile(path+one.in, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.FcntlFlock(f.Fd(), syscall.F_SETLK, &syscall.Flock_t{Type: syscall.F_WRLCK, Start: one.start, Len: one.length}); err != nil {
		return err
	}
	head := make([]byte, 48)
	if one.half {
		if _, err := f.ReadAt(head, 0); err != nil {
			return err
		}
		if _, err := f.WriteAt([]byte("zz"), 8); err != nil { // the count of its changes
			return err
		}
	}
	folder := filepath.Dir(path)
	if err := os.WriteFile(filepath.Join(folder, holdsNow), nil, 0o600); err != nil {
		return err
	}
	if err := support.Until("it may let go", func() (bool, string, error) {
		_, err := os.Stat(filepath.Join(folder, letGo))
		return err == nil, "", nil
	}); err != nil {
		return err
	}
	if one.half {
		if _, err := f.WriteAt(head, 0); err != nil {
			return err
		}
	}
	if err := f.Close(); err != nil { // and with it the lock goes
		return err
	}
	time.Sleep(support.Hangs) // until it is killed
	return nil
}

// TestAProgramIsNotHaltedWhereNobodyCanRead: the test that has it halted finds databases that can
// be read, and one that is halted at a write that hinders nobody stays there. SQLite says whether
// they can.
func TestAProgramIsNotHaltedWhereNobodyCanRead(t *testing.T) { // ORG-AC31
	for lock, is := range heldLocks {
		t.Run(lock, func(t *testing.T) {
			s := newStory(t)
			path := s.file(s.box)
			if is.in != "" { // the service has it open, or there is no -shm
				defer s.opens(s.box).Close()
				s.says(path, "SELECT count(*) FROM forms")
			}
			folder := filepath.Dir(path)
			has := func(name string) bool {
				_, err := os.Stat(filepath.Join(folder, name))
				return err == nil
			}
			t.Setenv(holdsLock, lock)
			p := begins(t, path)
			looks, hindered := 0, false
			p.halts([]string{folder}, func() bool {
				if !has(holdsNow) {
					return true
				}
				if looks++; looks == 1 {
					hindered = p.blocks(path)
					s.must(os.WriteFile(filepath.Join(folder, letGo), nil, 0o600))
				}
				return false
			})
			if _, errOut, code := p.said(); p.ended {
				t.Fatalf("the other program ended with %d and %q", code, errOut)
			}
			if hindered != is.hinders || (looks > 1) != is.hinders {
				t.Errorf("ORG-AC31 halted with %s it is said to hinder who reads: %v, want %v; it was looked at %d times", lock, hindered, is.hinders, looks)
			}
			db, err := sql.Open("sqlite", "file:"+path+"?mode=rw&_pragma=busy_timeout(0)")
			s.must(err)
			defer db.Close()
			var n int
			if err := db.QueryRow("SELECT count(*) FROM forms").Scan(&n); err != nil {
				t.Errorf("ORG-AC31 a program was left halted, and whoever reads is told: %v", err)
			}
		})
	}
}
