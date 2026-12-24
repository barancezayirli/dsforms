// Package safe runs a function without letting a panic escape it.
//
// A panic in a goroutine is not recoverable from anywhere else: recover() only
// catches panics raised in its own goroutine, so an unguarded background worker
// takes the whole process down. Under a container restart policy that reads as a
// crash loop rather than as one failed unit of work, which is the wrong trade
// for a form endpoint — one malformed row should cost one iteration, not the
// HTTP server.
//
// It has no dependencies, so anything from main down can use it.
package safe

import (
	"fmt"
	"log"
	"runtime/debug"
)

// Do calls fn, recovering and logging any panic. context names the caller so a
// log line identifies which worker failed.
//
// With hidden it logs of a panic its type alone: its words can be what somebody typed.
//
// Use it two ways, both correct:
//
//	go safe.Do("submit: notify", func() { ... })   // one-shot, per goroutine
//	for range ticker.C {                           // per iteration, so the
//		safe.Do("session cleanup", func() { ... }) // loop survives one bad tick
//	}
func Do(context string, fn func(), hidden ...bool) {
	report(context, fn, func(format string, args ...any) {
		args[1] = words(args[1], len(hidden) > 0 && hidden[0]) // what was recovered, of report's line
		log.Printf(format, args...)
	})
}

// Error calls fn and gives its error, or a panic of it as a *Panic. It logs nothing:
// whoever asks says it, with what it was doing.
func Error(fn func() error) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = &Panic{rec, debug.Stack()}
		}
	}()
	return fn()
}

// Panic is a panic as an error: what was said of it, and where it was.
type Panic struct {
	Value any
	Stack []byte
}

func (p *Panic) Error() string { return fmt.Sprintf("panic: %v", p.Value) }

// Words is what a log says was said: with hidden only its type, where the words can be
// what somebody typed.
func (p *Panic) Words(hidden bool) string { return words(p.Value, hidden) }

func words(value any, hidden bool) string {
	if hidden {
		return fmt.Sprintf("%T", value)
	}
	return fmt.Sprint(value)
}

// report is Do with the logger passed in. Keeping the seam a parameter rather
// than a package-level variable means tests capture output without mutating
// shared state, so they can still run in parallel.
//
// The stack is logged with the value: a bare panic message rarely says enough to
// find the cause, and this is the only record that the work was attempted.
func report(context string, fn func(), logf func(string, ...any)) {
	defer func() {
		if rec := recover(); rec != nil {
			logf("panic in %s: %v\n%s", context, rec, debug.Stack())
		}
	}()
	fn()
}
