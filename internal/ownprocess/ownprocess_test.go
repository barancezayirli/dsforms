package ownprocess

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ran is the file in which each process writes what it ran.
const ran = "OWNPROCESS_TEST_RAN"

// TestEachIsRunOnceInAProcessOfItsOwn, whatever is in its name, and without those whose
// names begin or end alike.
func TestEachIsRunOnceInAProcessOfItsOwn(t *testing.T) { // T15-AC2
	file := os.Getenv(ran)
	if file == "" {
		file = filepath.Join(t.TempDir(), "ran")
		t.Setenv(ran, file)
	}
	names := []string{"a file", "into a file", "a file that shrinks", "a (b) [c] a+ $x", "one/two"}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			if !Is(t) {
				return
			}
			f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if _, err := fmt.Fprintf(f, "%d %s\n", os.Getpid(), name); err != nil {
				t.Fatal(err)
			}
		})
	}
	if os.Getenv(alone) != "" {
		return
	}
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	processes := map[string]bool{strconv.Itoa(os.Getpid()): true}
	for line := range strings.Lines(string(content)) {
		process, name, _ := strings.Cut(strings.TrimSpace(line), " ")
		if processes[process] {
			t.Errorf("%q ran in a process that is not its own", name)
		}
		processes[process] = true
		got = append(got, name)
	}
	if !slices.Equal(got, names) {
		t.Errorf("these ran: %q, want %q", got, names)
	}
}

// noted is a test that only notes that it failed.
type noted struct {
	*testing.T
	name, said string
}

func (n *noted) Name() string                 { return n.name }
func (n *noted) Errorf(form string, a ...any) { n.said += fmt.Sprintf(form, a...) }

// TestEnds ends in the way that ends says, in the process that the next test starts.
func TestEnds(t *testing.T) {
	switch os.Getenv(alone) {
	case "TestEnds/failed":
		t.Run("failed", func(t *testing.T) { t.Fatal("the reason") })
	case "TestEnds/skipped":
		t.Run("skipped", func(t *testing.T) { t.Skip("the reason") })
	case "TestEnds/stopped":
		t.Run("stopped", func(*testing.T) { fmt.Println("the reason"); os.Exit(3) })
	case "TestEnds/passed":
		t.Run("passed", func(*testing.T) {})
	}
}

// TestWhatDoesNotPassThereFailsHere: a test that was never run is the one that would
// go unseen.
func TestWhatDoesNotPassThereFailsHere(t *testing.T) { // T15-AC2
	t.Parallel()
	for name, says := range map[string]string{
		"failed": "the reason", "stopped": "the reason", "skipped": "the reason", "not there": "<nil>", "passed": "",
	} {
		n := &noted{T: t, name: "TestEnds/" + name}
		if Is(n) {
			t.Errorf("%s: this is taken for a process of its own", name)
		}
		if (n.said == "") != (says == "") || !strings.Contains(n.said, says) {
			t.Errorf("%s: it says %q, want %q in it", name, n.said, says)
		}
	}
}

// It is given back whatever happens, and has what was said meanwhile and no more.
func TestTheLogIsReadAndGivenBack(t *testing.T) { // T15-AC2
	var outside bytes.Buffer
	before := log.Writer()
	defer log.SetOutput(before)
	log.SetOutput(&outside)
	said := Logged(func() { log.Print("zz-inside") })
	log.Print("zz-after")
	func() {
		defer func() { _ = recover() }()
		Logged(func() { panic("zz-broken") })
	}()
	log.Print("zz-last")
	if !strings.Contains(said, "zz-inside") || strings.Contains(said, "zz-after") {
		t.Errorf("T15-AC2 it read %q, want zz-inside alone", said)
	}
	if got := outside.String(); strings.Contains(got, "zz-inside") || !strings.Contains(got, "zz-after") || !strings.Contains(got, "zz-last") {
		t.Errorf("T15-AC2 the log itself has %q, want what was said before and after", got)
	}
}

// The log is read while the program still writes to it, and given back when the
// test ends.
func TestTheLogIsReadUntilTheTestEnds(t *testing.T) { // T15-AC2
	outside := LogOf(t)
	var inside *Said
	t.Run("a test that reads it", func(t *testing.T) {
		inside = LogOf(t)
		log.Print("zz-first")
		inside.Reset()
		done := make(chan struct{})
		go func() { defer close(done); log.Print("zz-inside") }()
		_ = inside.String()
		<-done
	})
	log.Print("zz-after")
	if got := inside.String(); !strings.Contains(got, "zz-inside") || strings.Contains(got, "zz-first") || strings.Contains(got, "zz-after") {
		t.Errorf("T15-AC2 it read %q, want zz-inside alone", got)
	}
	if got := outside.String(); !strings.Contains(got, "zz-after") || strings.Contains(got, "zz-inside") {
		t.Errorf("T15-AC2 the log itself has %q, want what was said after the test alone", got)
	}
}

// TestANumberIsLookedForOutsideTheIDs: an id has any four digits in it now and then, and a line
// that says the number itself is found all the same.
func TestANumberIsLookedForOutsideTheIDs(t *testing.T) { // PAY-R15, PAY-R16
	t.Parallel()
	const uuid = "1af14242-7e0e-433d-93e0-12380341138f"
	hex := strings.Repeat("a91d42425a0341f7", 4)
	for _, tc := range []struct {
		text, word string
		want       bool
	}{
		{"organization " + uuid + ": not sent", "4242", false},
		{"organization " + uuid + ": not sent", "0341", false},
		{"/o/" + uuid + "/admin", "4242", false},
		{"the key " + hex, "4242", false},
		{"the key fwd_" + hex, "0341", false},
		{"/leave/Ab-9x4242_QmZr0341kTwe", "4242", false},
		{"the key KRSXG5CTMVRXEZLU4242NBXXAY", "4242", false},
		{"person " + uuid + ", person " + uuid, "4242", false},

		{"organization " + uuid + ": the card 4242", "4242", true},
		{"organization " + uuid + ": 0341 no", "0341", true},
		{uuid + "4242", "4242", true},
		{"last4=4242", "4242", true},
		{"visa-4242", "4242", true},
		{"visa_4242_declined", "4242", true},
		{"visa_4242_was_declined", "4242", true}, // as long as a key
		{"the card 4242424242424242", "4242", true},
		{"the cards " + strings.Repeat("4242424242424242", 2), "4242", true},
		{"the invoice in_00000000004242", "4242", true},
		{"Visa_4242_Was_Declined", "4242", true}, // the same, with capitals
		{"Visa-Was-Declined-4242", "4242", true},
		{"the key " + hex + "4242", "4242", true},
		{"the key 4242" + strings.ReplaceAll(hex, "4242", "aaaa"), "4242", true},
		{"cards_" + strings.Repeat("4242424242424242", 2), "4242", true},
		{"cus_NffrFeUfNV2Hib-4242", "4242", true},
		{`{"last4":"4242","id":"` + uuid + `"}`, "4242", true},
		{"{Kind:card Brand:Visa Last4:4242}", "4242", true},

		{"organization " + uuid, uuid, true},
		{"organization " + uuid, "1af14242", true},
		{"the key " + hex, hex, true},
		{"the customer cus_00000000000024", "cus_00000000000024", true},
		{"nothing", "4242", false},
	} {
		if got := Says(tc.text, tc.word); got != tc.want {
			t.Errorf("that %q says %q is %t, want %t", tc.text, tc.word, got, tc.want)
		}
	}
}
