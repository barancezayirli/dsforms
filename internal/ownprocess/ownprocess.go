// Package ownprocess runs a test as a process of its own, for tests.
//
// What a test changes for a whole process, such as how large a file may grow, is
// changed there alone. And it doesn't wait for the tests beside it: all that SQLite
// does in one process takes its memory through one lock, so a dozen restores at once
// each take as long as all of them.
//
// Whatever a test starts that could go on by itself ends with the tests (with_us.go).
//
// The log is one for a whole process too: what it says is read here (log.go).
package ownprocess

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// alone names the test that a process was started for.
const alone = "FORMWARD_TEST_ALONE"

// T is a *testing.T.
type T interface {
	testing.TB
	Deadline() (time.Time, bool)
}

// Is runs the test that calls it again, in a process of its own, and is true in that
// one. Where it is false the test has been run, has failed if it failed there, and
// returns. A subtest is run alone, without those beside it, so it calls this itself.
func Is(t T) bool {
	t.Helper()
	if os.Getenv(alone) == t.Name() {
		return true
	}
	args := []string{"-test.v", "-test.run", "^" + strings.ReplaceAll(regexp.QuoteMeta(t.Name()), "/", "$/^") + "$"}
	if until, ok := t.Deadline(); ok { // it ends before we are ended, and says where it was
		args = append(args, fmt.Sprint("-test.timeout=", max(time.Until(until)*9/10, time.Second)))
	}
	var said []byte
	var err error
	// What go test -cover counts there counts here too.
	counted := Counted(flag.Lookup("test.gocoverdir").Value.String(), func(own string) {
		again := exec.Command(os.Args[0], append(args, "-test.gocoverdir="+own)...)
		// The race detector would keep it for a second as it ends.
		again.Env = append(os.Environ(), alone+"="+t.Name(), "GORACE=atexit_sleep_ms=0 "+os.Getenv("GORACE"))
		var out bytes.Buffer
		again.Stdout, again.Stderr = &out, &out
		var over func()
		if over, err = Start(again); err == nil {
			err = again.Wait()
			over()
		}
		said = out.Bytes()
	})
	if err = errors.Join(err, counted); err != nil || !strings.Contains(string(said), "--- PASS: "+t.Name()+" (") {
		t.Errorf("in a process of its own: %v\n%s", err, said)
	}
	return false
}
