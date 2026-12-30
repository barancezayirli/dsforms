package usage

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestAStopLetsWhatWaitsGoOutWhileOpenPanelAnswers: a restart right after a step loses it not.
func TestAStopLetsWhatWaitsGoOutWhileOpenPanelAnswers(t *testing.T) { // LCH-R6, E16
	c := newCounts(t)
	open := make(chan struct{})
	c.panel.Answers(func(w http.ResponseWriter, _ *http.Request) { // the first one waits, and is then taken
		<-open
		fmt.Fprintf(w, `{"deviceId":%q,"sessionId":""}`, numbered(0))
	})
	for n := range 3 {
		c.Step(FirstForm, numbered(n), "")
	}
	support.Comes(t, "the first of them", func() (any, bool) { n := len(c.came()); return n, n > 0 })
	c.work.Stop()
	c.panel.Answers(nil)
	close(open)
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := c.work.Wait(ctx); len(left) > 0 {
		t.Fatalf("E16 the stop still waits for %v", left)
	}
	if n := len(c.came()); n != 3 {
		t.Errorf("E16 of 3 events that waited as the program ended, %d were sent", n)
	}
}

// TestTheLogNamesNoAddressOfOpenPanel: its settings are not to be read there.
func TestTheLogNamesNoAddressOfOpenPanel(t *testing.T) { // LCH-R6, E16
	said := ownprocess.LogOf(t)
	for _, address := range []string{"http://127.0.0.1:1", "http://zz-panel.invalid", newCounts(t).panel.URL + "0"} {
		work := new(underway.Work)
		New(Options{Address: address, ID: usagetest.ID, Secret: usagetest.Secret, Work: work, Now: time.Now}).Step(SignedUp, aNumber, "")
		ctx, done := context.WithTimeout(context.Background(), support.Hangs)
		defer done()
		if left := work.Wait(ctx); len(left) > 0 {
			t.Fatalf("E16 still waits for %v", left)
		}
	}
	if n := strings.Count(said.String(), "an event was not counted"); n != 3 {
		t.Errorf("E16 the log says %d times that an event was not counted, want 3", n)
	}
	for _, word := range []string{"127.0.0.1", "zz-panel", "/api/track"} {
		if strings.Contains(said.String(), word) {
			t.Errorf("E16 the log names %q:\n%s", word, said.String())
		}
	}
}
