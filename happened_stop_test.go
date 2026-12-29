package main

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// The program is stopped, or killed, right after somebody pressed "Try again" (T35 of phase 4;
// after-a-submit.md AC13, design E5). What it had to do then is noted, so the next start does it.

// pressedLast is the program with a form whose messages go to a webhook. The message "pressed" had
// failed there, and somebody signed in has just pressed its button.
type pressedLast struct {
	*program
	*others
	site string
	took func() []string // which messages the webhook took, as it answered them
	open *gate           // before it opens nothing is answered
}

// pressesTryAgain starts a program in which so many other messages wait for the same webhook.
func pressesTryAgain(t *testing.T, waiting int) *pressedLast {
	t.Helper()
	p := &pressedLast{program: installed(t, late), others: newOthers(t), open: newGate(t)}
	open := p.open
	var took []string
	p.answers("/hook", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		open.wait()
		p.mu.Lock()
		defer p.mu.Unlock()
		if r.Context().Err() == nil {
			took = append(took, string(body))
		}
	})
	p.took = func() []string {
		p.mu.Lock()
		defer p.mu.Unlock()
		return append([]string{}, took...)
	}
	s, err := store.Open(p.data(newData))
	if err != nil {
		t.Fatal(err)
	}
	aForm(t, s, "f1", "Quote request")
	if _, err := s.AddStep(store.Step{FormID: "f1", Kind: store.StepWebhook, On: true, Target: p.URL + "/hook"}); err != nil {
		t.Fatal(err)
	}
	accepted(t, s, "f1", "pressed", time.Hour, map[string]string{"message": "zz-pressed"})
	if _, err := s.DB().Exec("UPDATE runs SET state = 'failed', why = 'tries', tries = 5, said = 'It was not taken', ended_at = '2026-12-21 04:20:00'"); err != nil {
		t.Fatal(err)
	}
	for n := range waiting {
		accepted(t, s, "f1", fmt.Sprint("other-", n), 2*time.Hour, map[string]string{"message": "another"})
	}
	run := value(t, s.DB(), "SELECT id FROM runs WHERE submission_id = 'pressed'")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	p.site = p.start(t)
	if waiting > 0 { // as many as go to one webhook at a time (internal/steps)
		p.asked(t, open, 8, "webhook")
	}
	owner := signIn(t, p.site, "ada", passphrase)
	resp, err := owner.client.PostForm(againAt(p.site, "f1", "pressed", run), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther && resp.StatusCode != http.StatusFound {
		t.Fatalf("E5 \"Try again\" is answered %s", resp.Status)
	}
	return p
}

// isMadeOnce starts the program again, with a webhook that takes everything now.
func (p *pressedLast) isMadeOnce(t *testing.T) {
	t.Helper()
	p.open.letGo()
	before := len(p.ofThePressed())
	site := p.start(t)
	db := openRead(t, p.data(newData))
	p.until(t, "the step that was pressed to have been tried", func() (bool, string) {
		is := value(t, db, "SELECT trim(state || ' ' || why) FROM runs WHERE submission_id = 'pressed'")
		return is != "waits", is
	})
	is := value(t, db, "SELECT trim(state || ' ' || why) FROM runs WHERE submission_id = 'pressed'")
	db.Close() // whoever has it open keeps the log beside it
	if got := p.ofThePressed(); is != "done" || len(got) != before+1 {
		t.Errorf("E5 after the next start the step is %q and the webhook took %d more, want done, and that one try", is, len(got)-before)
	}
	p.stops(t, site, syscall.SIGTERM)
	p.ends(t)
}

// ofThePressed is what the webhook took of the message whose button was pressed.
func (p *pressedLast) ofThePressed() (out []string) {
	for _, one := range p.took() {
		if strings.Contains(one, "zz-pressed") {
			out = append(out, one)
		}
	}
	return out
}

func TestAStopRightAfterTryAgainLosesNoTry(t *testing.T) { // ACT-AC13, E5
	t.Parallel()
	p := pressesTryAgain(t, 0)
	p.asked(t, p.open, 1, "webhook")
	p.stops(t, p.site, syscall.SIGTERM)
	p.ends(t)
	if is := p.rows(t, "SELECT state FROM runs WHERE submission_id = 'pressed'"); len(is) != 1 || is[0] != "waits" {
		t.Errorf("E5 after the stop the step that was pressed is %q, want that it waits", is)
	}
	p.isMadeOnce(t)
}

// TestAProgramThatIsKilledRightAfterTryAgainMakesThatTry. It is killed before the try is begun:
// the webhook has as many others as it is sent at once.
func TestAProgramThatIsKilledRightAfterTryAgainMakesThatTry(t *testing.T) { // ACT-AC13, E5
	t.Parallel()
	p := pressesTryAgain(t, 20)
	if err := p.signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ended(longest); err != nil {
		t.Fatal(err)
	}
	if is := p.rows(t, "SELECT state || ' ' || claimed_until FROM runs WHERE submission_id = 'pressed'"); len(is) != 1 || strings.TrimSpace(is[0]) != "waits" {
		t.Fatalf("E5 the program was killed when the step that was pressed was %q, want that it waits and nobody is at it", is)
	}
	p.isMadeOnce(t)
}
