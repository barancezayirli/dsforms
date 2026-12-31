package cli

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// "formward org suspend" and "formward org open" (T62 of phase 6). What is expected comes from
// planning/specs/ready-to-launch.md (LCH-R11, LCH-R13), the design's E9, and the epic's T62: they do what whoever runs
// the service does otherwise, by the same functions, so the log has them too. The driver is in hosted_test.go.

// stands is whether an organization is suspended and why, and logged is the log, "suspend done".
func (h *hosted) stands(id string) string {
	h.t.Helper()
	is, err := h.Suspended(id)
	h.must(err)
	if is.At.IsZero() {
		return "open"
	}
	return "suspended: " + is.Why
}

func (h *hosted) logged() (all []string) {
	h.t.Helper()
	lines, err := h.ServiceLog()
	h.must(err)
	for _, l := range lines {
		all = append(all, strings.TrimSpace(fmt.Sprint(l.About, " ", l.Did, " ", l.End)))
		if l.By != (service.By{}) { // it is nobody of the service who types a command
			h.t.Errorf("LCH-R13 a command is said to be of %+v", l.By)
		}
	}
	return all
}

func TestAnOrganizationIsSuspendedAndOpenedByCommand(t *testing.T) { // LCH-R11, LCH-R13, design E9
	h := newHosted(t)
	works(t, smallPlan...)
	id, other := h.organization("Boxworks", "ada@x.example"), h.organization("Greenfield", "omar@x.example")
	step := func(wants, reason string, args ...string) {
		t.Helper()
		if out := works(t, args...); !strings.Contains(out, id) || strings.Count(out, "\n") != 1 || !strings.Contains(out, wants) {
			t.Errorf("LCH-R11 %q says %q, want one line that names it and says %q", args, out, wants)
		}
		if got := h.stands(id); got != reason {
			t.Errorf("LCH-R11 after %q the running service has it %s, want %s", args, got, reason)
		}
		if got := h.stands(other); got != "open" {
			t.Errorf("LCH-R11 after %q the other one is %s", args, got)
		}
	}
	step("suspended", "suspended: It sent spam.", "org", "suspend", id, "why=It sent spam.")
	if list := works(t, "org", "list"); !strings.Contains(strings.Join(row(t, list, id), " "), "suspended") || strings.Contains(strings.Join(row(t, list, other), " "), "suspended") {
		t.Errorf("LCH-R11 the list doesn't say which one is suspended:\n%s", list)
	}
	step("already", "suspended: It sent spam.", "org", "suspend", id, "why=Another reason.")
	step("open", "open", "org", "open", id)
	step("already", "open", "org", "open", id)
	want := []string{id + " suspend done", id + " suspend already so", id + " restore done", id + " restore already so"}
	if got := h.logged(); !slices.Equal(got, want) {
		t.Errorf("LCH-R13 the log has %q, want %q", got, want)
	}
}

// TestACommandToSuspendThatCannotWork changes nothing, and says what is wrong. What was meant for an organization that
// is not there has its line in the log, without what was typed.
func TestACommandToSuspendThatCannotWork(t *testing.T) { // LCH-R11, LCH-AC13, design E9
	h := newHosted(t)
	works(t, smallPlan...)
	id := h.organization("Boxworks", "ada@x.example")
	const suspending, opening = "Usage: formward org suspend <organization> why=<reason>", "Usage: formward org open <organization>"
	for args, says := range map[string]string{
		"org|suspend":                          suspending,
		"org|suspend|" + id:                    suspending,
		"org|suspend|" + id + "|why=":          "why",
		"org|suspend|" + id + "|why= \t":       "why",
		"org|suspend|" + id + "|It sent spam.": suspending,
		// The words are those that the owner's agent is told for the same reason: one check has them.
		"org|suspend|" + id + "|why=Read https://x.example/a first.":   service.ErrReasonLink.Error(),
		"org|suspend|" + id + "|why=Read www.x.example first.":         service.ErrReasonLink.Error(),
		"org|suspend|" + id + "|why=Write to a@x.example.":             service.ErrReasonLink.Error(),
		"org|suspend|" + id + "|why=It sent \u202espam":                service.ErrReasonHidden.Error(),
		"org|suspend|" + id + "|why=" + strings.Repeat("Spam. ", 5000): service.ErrReasonLong.Error(),
		"org|suspend|" + id + "|why=a|why=b":                           suspending,
		"org|suspend|" + id + "|why=a|" + id:                           suspending,
		"org|open":                                                     opening,
		"org|open|" + id + "|" + id:                                    opening,
		"org|suspend|ada@x.example|why=x":                              `no organization "ada@x.example"`,
		"org|open|Boxworks":                                            `no organization "Boxworks"`,
	} {
		out, errOut, code := run(strings.Split(args, "|")...)
		if code != 1 || out != "" || !strings.Contains(errOut, says) || strings.Contains(errOut, "SQLITE") || strings.Contains(errOut, "sql:") {
			t.Errorf("LCH-R11 %q ended with %d, %q and %q, want 1 and %q", args, code, out, errOut, says)
		}
		if got := h.stands(id); got != "open" {
			t.Fatalf("LCH-R11 after %q it is %s", args, got)
		}
	}
	missing := 0
	for _, line := range h.logged() {
		if strings.Contains(line, "@") || strings.Contains(line, "Boxworks") {
			t.Errorf("LCH-AC13 the log has what was typed: %q", line)
		}
		if strings.HasSuffix(line, " not there") {
			missing++
		}
	}
	if missing != 2 {
		t.Errorf("design E13 the log has %d lines of one that is not there, want 2: %q", missing, h.logged())
	}
}
