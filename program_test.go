package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/stripepay"
)

// programSet makes this test binary the program. It holds the variables of package main
// that a test wants otherwise: "stopWithin=1m postWithin=2s", how many databases may be open
// and how long a visitor waits for a place, and how slow its disk is. programCounts is the folder for what go test -cover counts.
const (
	programSet    = "FORMWARD_TEST_PROGRAM"
	programCounts = "FORMWARD_TEST_PROGRAM_COUNTS"
)

// ofTheseTests puts at path what starts this test binary as the program b. It is a
// script that becomes it, since a program gets no settings but those its test names.
func (b *build) ofTheseTests(t *testing.T, path string) {
	t.Helper()
	itself, err := filepath.Abs(os.Args[0])
	counts := flag.Lookup("test.gocoverdir").Value.String()
	if b.unraced || b.clocked || b.callsHere {
		itself, counts = path+".test", ""
		var out []byte
		args := []string{"test", "-c", "-o", itself}
		if b.clocked {
			args = append(args, "-vet=off", "-overlay", clockedFiles(t)) // vet reads no overlay
		}
		if b.callsHere {
			args = append(args, "-vet=off", "-overlay", openToThisComputer(t))
		}
		if out, err = exec.Command("go", append(args, ".")...).CombinedOutput(); err != nil {
			err = fmt.Errorf("%w\n%s", err, out)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	var set []string
	for name, value := range b.set {
		set = append(set, name+"="+value)
	}
	quoted := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	script := strings.Join([]string{"#!/bin/sh",
		"export " + programSet + "=" + quoted(strings.Join(set, " ")),
		"export " + programCounts + "=" + quoted(counts),
		"export GORACE=atexit_sleep_ms=0",                                           // or the race detector keeps it for a second as it ends
		`[ -n "$HOSTED_DIR" ] || export DB_PATH="${DB_PATH:-data/` + newData + `}"`, // the service has none
		"exec " + quoted(itself) + ` "$@"`, ""}, "\n")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// beTheProgram is main, with these variables set. Where main ends the process itself,
// nothing is counted.
func beTheProgram(m *testing.M, set string) {
	may := map[string]*string{"stopWithin": &stopWithin, "headersWithin": &headersWithin, "idleWithin": &idleWithin,
		"postWithin": &postWithin, "pieceWithin": &pieceWithin, "recordWithin": &recordWithin}
	numbers := map[string]*int{"open": &orgs.Usual.Open, "most": &orgs.Usual.Most}
	for _, one := range strings.Fields(set) {
		name, value, _ := strings.Cut(one, "=")
		switch {
		case may[name] != nil:
			*may[name] = value
		case numbers[name] != nil:
			n, err := strconv.Atoi(value)
			if err != nil {
				panic(err)
			}
			*numbers[name] = n
		case name == "placeWithin":
			orgs.Usual.Wait = howLong(value)
		case name == "stripeAt": // the Stripe of a test, in the place of the real one
			askStripe = func(key, secret string) (*stripepay.Client, error) {
				return stripepay.New(stripepay.Options{Key: key, Secret: secret, URL: value})
			}
		case name == "usageDataAt": // the hosted service of a test, in the place of the real one
			usageDataTo = value
		case name == "slowToClose": // the disk, and no variable of the program
			dbfail.SlowToClose(howLong(value))
		default:
			panic("no variable of the program: " + name)
		}
	}
	main()
	if dir := os.Getenv(programCounts); dir != "" {
		if err := ownprocess.Counted(dir, func(own string) {
			// Run with no test, the package testing writes the counts of this process there.
			os.Args = []string{os.Args[0], "-test.run=^$", "-test.gocoverdir=" + own}
			m.Run()
		}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
