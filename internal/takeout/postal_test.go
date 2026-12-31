package takeout_test

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// TestTheFileHasThePostalAddress: the organization typed it, so it takes it along (T72 of phase 6). Where none was, the
// file says nothing of one.
func TestTheFileHasThePostalAddress(t *testing.T) { // PAY-R20, LCH-R17
	t.Parallel()
	o := newOffice(t)
	o.someOfAll()
	if about := o.takes().all["about.txt"]; about == "" || strings.Contains(about, "Postal") {
		t.Errorf("LCH-R17 without an address about.txt says %q", about)
	}
	kept := "1 Sample Street\n00000 Exampletown"
	_, err := o.own.BroadcastToWaitlist(store.Broadcast{ID: "zz-with", WaitlistID: "w1", Subject: "News", Body: "Soon.", Postal: &kept}, nil)
	o.must(err)
	about := strings.ReplaceAll(o.takes().all["about.txt"], "\r\n", "\n")
	if want := "\nPostal address in emails to your waitlists:\n" + kept + "\n"; strings.Count(about, want) != 1 {
		t.Errorf("PAY-R20 about.txt has not once %q: %q", want, about)
	}
	// The rest is as without one.
	o.takes().says("PAY-R20", "Organization: Acme", "Waiting messages: 0", "Passwords, access tokens and connected apps are not in this file.")
}
