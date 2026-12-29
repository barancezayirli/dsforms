package mail_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/postbox"
)

// The two lines in the head of an email by which a mail program shows a button of its own to leave a
// list (RFC 8058, sections 3.1 and 8; what the large providers ask for is in
// planning/research/phase-4-unsubscribe.md).

const leaves = "https://forms.example.com/w/w1/leave/k3yOfHannah-_0123456789"

// toLeave is an email to a waitlist with this name and this address to leave by, as it arrived.
func toLeave(t *testing.T, waitlist, leave string) postbox.Email {
	t.Helper()
	m, box := mailer(t)
	subject, l := letter.ForWaitlist(waitlist, "News of "+waitlist, "We open.", letter.Person{Name: "Hannah", Position: 3})
	l.Leave = leave
	if err := m.SendLetter("hannah@example.com", subject, l); err != nil {
		t.Fatal(err)
	}
	return box.Only(t)
}

// headOf are the lines of the head that begin with a name, with their folds.
func headOf(e postbox.Email, name string) (all []string) {
	head, _, _ := strings.Cut(e.Raw, "\r\n\r\n")
	for _, line := range strings.Split(strings.NewReplacer("\r\n ", " ", "\r\n\t", " ").Replace(head), "\r\n") {
		if is, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(is, name) {
			all = append(all, strings.TrimSpace(value))
		}
	}
	return all
}

func TestAMailProgramGetsAButtonToLeave(t *testing.T) { // ACT-R20, RFC 8058 §3.1
	t.Parallel()
	e := toLeave(t, "Workshop places", leaves)
	for name, want := range map[string]string{"List-Unsubscribe": "<" + leaves + ">", "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"} {
		if got := headOf(e, name); !slices.Equal(got, []string{want}) {
			t.Errorf("ACT-R20 the head has %s %q, want %q once", name, got, want)
		}
	}
	e.Says(t, "Leave the list")

	// Whatever the list is called, the head has the same lines and the same address.
	for _, br := range postbox.Breaks {
		for _, more := range []string{"List-Unsubscribe: <https://evil.example>", "List-Unsubscribe-Post: x", "Bcc: eve@evil.example"} {
			typed := toLeave(t, "Launch"+br+more, leaves)
			postbox.SameHeaders(t, typed, e)
			postbox.Unbroken(t, "the subject", typed.Subject)
			if got := headOf(typed, "List-Unsubscribe"); !slices.Equal(got, []string{"<" + leaves + ">"}) {
				t.Errorf("ACT-R20 a list with %q in its name leads to %q", br+more, got)
			}
		}
	}
}

// TestWithoutHttpsThereIsNoButton: the address would not be used, so the link in the foot is all.
func TestWithoutHttpsThereIsNoButton(t *testing.T) { // ACT-R20, E56, RFC 8058 §3.1
	t.Parallel()
	const plain = "http://localhost:8080/w/w1/leave/k3yOfHannah"
	e := toLeave(t, "Workshop places", plain)
	for _, name := range []string{"List-Unsubscribe", "List-Unsubscribe-Post"} {
		if got := headOf(e, name); got != nil {
			t.Errorf("ACT-R20 on http the head has %s %q, want none", name, got)
		}
	}
	e.Says(t, "Leave the list")
	if got := e.Page.Links(); !slices.Equal(got, []string{plain}) || !strings.Contains(e.Text, plain) {
		t.Errorf("ACT-R20 on http the foot leads to %q", got)
	}
}

// TestAnAddressToLeaveByAddsNoLine: one that is not whole is not sent as one that is.
func TestAnAddressToLeaveByAddsNoLine(t *testing.T) { // ACT-R20
	t.Parallel()
	want := toLeave(t, "Launch", leaves)
	for _, odd := range []string{leaves + "\r\nBcc: eve@evil.example", leaves + "\nBcc: eve@evil.example", leaves + ">, <mailto:eve@evil.example"} {
		m, box := mailer(t)
		_, l := letter.ForWaitlist("Launch", "News", "We open.", letter.Person{})
		l.Leave = odd
		if err := m.SendLetter("hannah@example.com", "News", l); err != nil {
			continue // it was refused, which is as good
		}
		e := box.Only(t)
		if len(headOf(e, "Bcc")) > 0 || strings.Contains(strings.Join(headOf(e, "List-Unsubscribe"), " "), "mailto:") {
			t.Errorf("ACT-R20 with the address %q the head is\n%.900s", odd, e.Raw)
		}
		if len(headOf(e, "List-Unsubscribe")) > 0 {
			postbox.SameHeaders(t, e, want)
		}
	}
}

// TestNoOtherEmailHasAWayToLeave: an email about a message is no list.
func TestNoOtherEmailHasAWayToLeave(t *testing.T) { // ACT-R20
	t.Parallel()
	eachKind(t, func(t *testing.T, kind string) {
		e := send(t, kind, nil, "me@example.com", "Contact")
		for name := range e.Header {
			if strings.HasPrefix(name, "List-") {
				t.Errorf("ACT-R20 it has the head %s", name)
			}
		}
		e.NeverSays(t, "Leave the list")
	})
}
