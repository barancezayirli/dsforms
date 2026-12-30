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
	for _, want := range []string{"Postal address", "1 Sample Street", "00000 Exampletown"} {
		if !strings.Contains(about, want) {
			t.Errorf("PAY-R20 about.txt has no %q: %q", want, about)
		}
	}
}
