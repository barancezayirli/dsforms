package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
)

// "formward tell <file>" (T65 of phase 6): a text of whoever runs the service to the owners of all organizations, or of
// those on one plan, as for a limit that goes down. The command notes it, and the service that runs sends it. That each has
// it once is in internal/hosted/terms_told_test.go. The driver is in hosted_test.go.

const tellUsage = "Usage: formward tell <file> [plan=<plan>]"

// aText is a file with a text, beside the folder of the service.
func aText(t *testing.T, holds string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "text.txt")
	if err := os.WriteFile(name, []byte(holds), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

// twoPlans is a service with one organization on each of two plans, and one more person who owns nothing.
func twoPlans(t *testing.T) *hosted {
	t.Helper()
	h := newHosted(t)
	works(t, smallPlan...)
	works(t, bigPlan...)
	h.organization("Boxworks", "ada@x.example")
	other := h.organization("Greenfield", "omar@x.example")
	h.must(h.PutOnPlan(other, "big"))
	_, err := h.CreateAccount("eve@x.example", passphrase, "2027-01")
	h.must(err)
	return h
}

func TestATextIsToldByCommand(t *testing.T) { // LCH-R3
	h := twoPlans(t)
	file := aText(t, "Fewer forms from May 1\n\nFrom May 1 the plan has fewer forms.\n\nYou can leave before.\n")
	for _, one := range []struct {
		args []string
		says string
	}{
		{[]string{"tell", file, "plan=small"}, "1 person"},
		{[]string{"tell", file, "plan=small"}, "already"},
		{[]string{"tell", aText(t, "\ufeffFor all\r\n\r\nWords.\r\n")}, "2 people"},
	} {
		out := works(t, one.args...)
		if !strings.Contains(out, one.says) || strings.Count(out, "\n") != 1 || strings.Contains(out, "@") {
			t.Errorf("LCH-R3 %q says %q, want one line with %q and nobody's address", one.args[1:], out, one.says)
		}
	}
	// It is the same text to the service that runs, with the first line as its subject.
	for _, one := range []service.Telling{
		{Subject: "Fewer forms from May 1", Text: "From May 1 the plan has fewer forms.\n\nYou can leave before.", Plan: "small"},
		{Subject: "For all", Text: "Words."},
	} {
		if _, already, err := h.Tell(one); err != nil || !already {
			t.Errorf("LCH-R3 the command noted something else than %+v: %v, %v", one, already, err)
		}
	}
}

// TestTheCommandSaysHowManyCouldNotBeTold: the same text again, once the service gave up an address of the two.
func TestTheCommandSaysHowManyCouldNotBeTold(t *testing.T) { // LCH-R5, LCH-R3
	h := twoPlans(t)
	file := aText(t, "Fewer forms from May 1\n\nFrom May 1 the plan has fewer forms.\n")
	works(t, "tell", file)
	const unreached = "1 could not be told"
	if out := works(t, "tell", file); strings.Contains(out, "could not be told") {
		t.Errorf("LCH-R5 before anything was sent it says %q", out)
	}
	due, err := h.AnnouncementsDue(0, service.Announcement{})
	h.must(err)
	if len(due) != 2 {
		t.Fatalf("%d are to be told, want 2", len(due))
	}
	h.must(h.AnnouncementSent(due[0]))
	for n := range sender.SendTries {
		givenUp, err := h.AnnouncementFailed(due[1])
		h.must(err)
		if last := n == sender.SendTries-1; (givenUp > 0) != last {
			t.Fatalf("after try %d it is given up: %d", n+1, givenUp)
		}
	}
	if out := works(t, "tell", file); !strings.Contains(out, unreached) || !strings.Contains(out, "already") || strings.Contains(out, "@") {
		t.Errorf("LCH-R5 it says %q, want %q and nobody's address", out, unreached)
	}
}

// TestACommandToTellThatCannotWork notes nothing, and says what is wrong.
func TestACommandToTellThatCannotWork(t *testing.T) { // LCH-R3
	h := twoPlans(t)
	const good = "A subject\n\nSome words.\n"
	file := aText(t, good)
	before := h.notedToTell()
	for what, one := range map[string]struct {
		args []string
		says string
	}{
		"no file":                 {[]string{"tell"}, tellUsage},
		"too much":                {[]string{"tell", file, "plan=small", "plan=big"}, tellUsage},
		"a plan without its name": {[]string{"tell", file, "small"}, tellUsage},
		"an empty plan":           {[]string{"tell", file, "plan="}, tellUsage},
		"a plan that isn't there": {[]string{"tell", file, "plan=smal"}, `"smal"`},
		"a file that isn't there": {[]string{"tell", file + "x"}, "text.txtx"},
		"a folder":                {[]string{"tell", filepath.Dir(file)}, "Error"},
		"an empty file":           {[]string{"tell", aText(t, "")}, "subject"},
		"blanks alone":            {[]string{"tell", aText(t, " \n\n \t\n")}, "subject"},
		"no words":                {[]string{"tell", aText(t, "A subject\n\n \n")}, "text"},
		"no empty line":           {[]string{"tell", aText(t, "A subject\nand at once the words.\n")}, "empty line"},
		"what is no text":         {[]string{"tell", aText(t, "A subject\n\n\xff\xfe\x00\n")}, "text"},
	} {
		out, errOut, code := run(one.args...)
		if code != 1 || out != "" || !strings.Contains(errOut, one.says) || strings.Contains(errOut, "SQLITE") || strings.Contains(errOut, "sql:") {
			t.Errorf("LCH-R3 with %s it ended with %d, %q, %q; want 1 and %q", what, code, out, errOut, one.says)
		}
	}
	if after := h.notedToTell(); after != before {
		t.Errorf("LCH-R3 something is noted all the same: %d rows more", after-before)
	}
}

// notedToTell is how many rows the main database has in all.
func (h *hosted) notedToTell() (rows int) {
	h.t.Helper()
	all, err := h.DB().Query("SELECT name FROM sqlite_master WHERE type = 'table'")
	h.must(err)
	var names []string
	for all.Next() {
		var name string
		h.must(all.Scan(&name))
		names = append(names, name)
	}
	h.must(all.Err())
	for _, name := range names {
		var n int
		h.must(h.DB().QueryRow(`SELECT count(*) FROM "` + name + `"`).Scan(&n))
		rows += n
	}
	return rows
}

// TestTheHelpNamesTheCommandToTell on the hosted service, and an install has neither the word nor the command.
func TestTheHelpNamesTheCommandToTell(t *testing.T) { // LCH-R3, ORG-AC29
	in := newInstall(t)
	t.Setenv("HOSTED_DIR", "")
	before := dirstate.Of(t, filepath.Dir(in.path))
	if _, errOut, code := run("tell", aText(t, "A subject\n\nWords.\n")); code != 1 || errOut != "Formward: unknown command \"tell\"\n"+help {
		t.Errorf("ORG-AC29 an install is told %d, %q", code, errOut)
	}
	if after := dirstate.Of(t, filepath.Dir(in.path)); after != before {
		t.Errorf("ORG-AC29 the folder of an install changed.\nbefore:\n%s\nafter:\n%s", before, after)
	}
	newHosted(t)
	if _, errOut, _ := run("tel"); !strings.Contains(errOut, "  formward tell <file>          email a text to the owners\n") {
		t.Errorf("LCH-R3 the help has no line for it:\n%s", errOut)
	}
}
