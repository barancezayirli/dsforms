// Package time is no package of the program: support/build.ts puts this file beside those of Go's own package time, for the
// program that the browser tests start, and has time.Now add ahead() to the seconds. So all of that program has one clock,
// which a test sets while it runs (support/clock.ts), and nothing of the program knows of it. What was measured with a
// monotonic clock, such as how long something took, is as it was.
package time

import (
	"sync/atomic"
	"syscall"
	"unsafe"
)

// secondsAhead is what the test has written: how many seconds the clock is ahead of the real one.
var secondsAhead = func() *int64 {
	at, given := syscall.Getenv("E2E_CLOCK")
	if !given {
		return new(int64)
	}
	file, err := syscall.Open(at, syscall.O_RDONLY, 0)
	if err != nil {
		panic("the clock of the tests: " + err.Error())
	}
	shared, err := syscall.Mmap(file, 0, 8, syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		panic("the clock of the tests: " + err.Error())
	}
	return (*int64)(unsafe.Pointer(&shared[0]))
}()

func ahead() int64 {
	if secondsAhead == nil { // another package asks before this one has begun
		return 0
	}
	return atomic.LoadInt64(secondsAhead)
}
