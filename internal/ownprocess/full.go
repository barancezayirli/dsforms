package ownprocess

import (
	"sync"
	"syscall"
	"testing"
)

// FilesUpTo has the system let no file grow beyond so many bytes, as a full disk does. It holds for
// the whole process, the log of go test included, so it is for a test that Is alone. What it gives
// takes that back, and is called before the test says anything. The end of the test takes it back
// too, since what go test -cover counts is written after that.
func FilesUpTo(t testing.TB, bytes uint64) (back func()) {
	t.Helper()
	var was syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
		t.Fatal(err)
	}
	set := func(to syscall.Rlimit) {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &to); err != nil {
			t.Error(err)
		}
	}
	set(syscall.Rlimit{Cur: bytes, Max: was.Max})
	back = sync.OnceFunc(func() { set(was) })
	t.Cleanup(back)
	return back
}
