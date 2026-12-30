package service_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// The one check of a reason that owners are told, for the command and for the owner's agent (LCH-R11). Both are held to
// its words in internal/cli/suspended_test.go and hosted_owner_deeds_test.go in the root.

var reasonsThatCanNotBeTold = map[string]error{
	"": service.ErrNoReason, " \t\r\n ": service.ErrNoReason, "\u200b\u2060\ufeff": service.ErrNoReason, "\u202e": service.ErrNoReason,
	"Read https://evil.example/a first.": service.ErrReasonLink, "Read HTTPS://EVIL.EXAMPLE first.": service.ErrReasonLink, "Read ftp://evil.example first.": service.ErrReasonLink,
	"Read www.evil.example first.": service.ErrReasonLink, "Read evil.example first.": service.ErrReasonLink, "Read evil.example/pay first.": service.ErrReasonLink,
	"Read evil.example": service.ErrReasonLink, "Write to a@evil.example.": service.ErrReasonLink, "Read evil\u3002example first.": service.ErrReasonLink,
	"It sent \u202espam": service.ErrReasonHidden, "It sent\x00 spam": service.ErrReasonHidden, "It sent sp\u200bam": service.ErrReasonHidden,
	strings.Repeat("It sent spam. ", 2000): service.ErrReasonLong, strings.Repeat("m", 501): service.ErrReasonLong,
}

func TestAReasonIsToldAsItIsOrRefused(t *testing.T) { // LCH-R11
	t.Parallel()
	for typed, want := range reasonsThatCanNotBeTold {
		if got, err := service.ReasonToTell(typed); got != "" || !errors.Is(err, want) {
			t.Errorf("LCH-R11 the reason %.60q is told as %.60q, %v; want %v", typed, got, err, want)
		} else if strings.Contains(err.Error(), "evil") {
			t.Errorf("LCH-R11 the refusal of %.60q repeats it: %v", typed, err)
		}
	}
	// A domain in pieces is one for whoever reads it, so either refusal is right.
	if got, err := service.ReasonToTell("Read evil\u200b.\u200bexample first."); got != "" || err == nil {
		t.Errorf("LCH-R11 a domain with hidden signs is told as %q", got)
	}
	for _, typed := range []string{"It sent spam.", " It sent spam, e.g. on the 1st.\n", "Dr. Smith complained.", "3.5 of 4 were spam...", "M\u00fcller & S\u00f6hne: 50% spam!", strings.Repeat("It sent spam to people. ", 16), strings.Repeat("\u00fc", 500)} {
		if got, err := service.ReasonToTell(typed); err != nil || got != strings.TrimSpace(typed) {
			t.Errorf("LCH-R11 the reason %q is told as %q, %v", typed, got, err)
		}
	}
}

// TestNobodySuspendsWithAReasonThatCanNotBeTold, whoever asks for it and whatever way they come: it is refused where the
// deed is done.
func TestNobodySuspendsWithAReasonThatCanNotBeTold(t *testing.T) { // LCH-R11, LCH-AC13
	t.Parallel()
	w := newWorld(t)
	id := w.organization("Boxworks", w.account("ada"))
	var lines []string
	for typed, want := range reasonsThatCanNotBeTold {
		if changed, err := w.Suspend(id, typed, service.By{}); changed || !errors.Is(err, want) {
			t.Errorf("LCH-R11 with the reason %.60q it is suspended: %v, %v; want %v", typed, changed, err, want)
		}
		lines = append(lines, "/: suspend "+id+", refused")
	}
	if got, err := w.Suspended(id); err != nil || !got.At.IsZero() {
		t.Errorf("LCH-R11 it stands as %+v, %v, want open", got, err)
	}
	w.logIs("E13", lines...)
}
