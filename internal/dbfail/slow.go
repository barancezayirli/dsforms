package dbfail

import (
	"syscall"
	"time"
	"unsafe"

	"modernc.org/libc"
	sqlite3 "modernc.org/sqlite/lib"
)

// SlowToClose is a disk on which closing a database takes this much longer, in the whole
// process and from then on: it is called before the first database is opened. The last
// connection to a file in WAL mode takes the whole file for itself before it writes the log
// into it, and does so else only when a file is first put into that mode. There it waits, with
// every file still open.
func SlowToClose(by time.Duration) {
	slowBy = by
	tls := libc.NewTLS()
	defer tls.Close()
	name, err := libc.CString("fcntl")
	if err != nil {
		panic(err)
	}
	defer libc.Xfree(tls, name)
	vfs := sqlite3.Xsqlite3_vfs_find(tls, 0)
	if vfs == 0 {
		panic("SQLite has no way to the disk")
	}
	set := (*at[sqlite3.Tsqlite3_vfs](vfs)).FxSetSystemCall
	if code := (*(*func(*libc.TLS, uintptr, uintptr, uintptr) int32)(unsafe.Pointer(&struct{ uintptr }{set})))(tls, vfs, name, pointerTo(lockSlowly)); code != sqlite3.SQLITE_OK {
		panic("SQLite does not let its locks be watched")
	}
}

// OneCache has all connections to a data file share what one of them has read, in the whole process and from then on: a
// new one doesn't read the whole schema again, which is most of what a small query on one takes. Where one waits for
// another in the cache it waits as long as that takes: nothing says that the database is busy, and no deadline ends it. So
// it is not for a test of either. It is for a program that opens its files itself, see NewFile, and the test has a process
// of its own (internal/ownprocess).
func OneCache() {
	tls := libc.NewTLS()
	defer tls.Close()
	if code := sqlite3.Xsqlite3_enable_shared_cache(tls, 1); code != sqlite3.SQLITE_OK {
		panic("SQLite does not let connections share a cache")
	}
}

var slowBy time.Duration

// The bytes of a data file that everybody who reads it shares (SQLite's file format, 3.0:
// "SHARED_FIRST" and "SHARED_SIZE" of os.h).
const sharedFirst, sharedSize = 0x40000000 + 2, 510

// lockSlowly is the system's fcntl, and waits where a database is being closed.
func lockSlowly(tls *libc.TLS, fd, command int32, args uintptr) int32 {
	done := libc.Xfcntl(tls, fd, command, args)
	if command == syscall.F_SETLK && done == 0 {
		// The arguments of a C function lie in a list, of which this is the first.
		lock := *at[syscall.Flock_t](*at[uintptr](args))
		if lock.Type == syscall.F_WRLCK && lock.Start == sharedFirst && lock.Len == sharedSize {
			time.Sleep(slowBy)
		}
	}
	return done
}

// at is what lies at an address outside of Go's own memory.
func at[T any](address uintptr) *T { return *(**T)(unsafe.Pointer(&address)) }

// pointerTo is a function as SQLite, which was C, keeps one.
func pointerTo(f func(*libc.TLS, int32, int32, uintptr) int32) uintptr {
	return *(*uintptr)(unsafe.Pointer(&f))
}
