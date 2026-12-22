// Package ownprocess runs a test as a process of its own, for tests.
//
// What a test changes for a whole process, such as how large a file may grow, is
// changed there alone. And it doesn't wait for the tests beside it: all that SQLite
// does in one process takes its memory through one lock, so a dozen restores at once
// each take as long as all of them.
package ownprocess

import (
	"bytes"
	"flag"
	"fmt"
	"log"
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
	// What go test -cover counts there counts here too.
	args = append(args, "-test.gocoverdir="+flag.Lookup("test.gocoverdir").Value.String())
	again := exec.Command(os.Args[0], args...)
	// The race detector would keep it for a second as it ends.
	again.Env = append(os.Environ(), alone+"="+t.Name(), "GORACE=atexit_sleep_ms=0 "+os.Getenv("GORACE"))
	said, err := again.CombinedOutput()
	if err != nil || !strings.Contains(string(said), "--- PASS: "+t.Name()+" (") {
		t.Errorf("in a process of its own: %v\n%s", err, said)
	}
	return false
}

// Logged is what the program's log says while do runs. The log is the whole
// process's: a test that asks for it is not run beside others.
func Logged(do func()) string {
	var said bytes.Buffer
	before := log.Writer()
	defer log.SetOutput(before)
	log.SetOutput(&said)
	do()
	log.SetOutput(before) // or it may still be written to
	return said.String()
}
