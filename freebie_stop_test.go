package main

import (
	"net/http"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// The program is stopped or killed between a message and the email of its freebie (T42 of phase 4;
// ACT-R1, ACT-R16, design E1, E5): the email is noted with the message, so a later start sends it.

const theGiftOfElif = "SELECT trim(state || ' ' || why) FROM runs WHERE kind = 'freebie' ORDER BY rowid LIMIT 1"

// givesBy is a program whose form f1 gives a file, and whose emails go to this server.
func givesBy(t *testing.T, box *postbox.Box, before func(s *store.Store)) *program {
	t.Helper()
	p := installed(t, late)
	p.last = mailingBy(box)
	s, err := store.Open(p.data(newData))
	if err != nil {
		t.Fatal(err)
	}
	aForm(t, s, "f1", "Quote request")
	givesFile(t, s, "f1", "list.pdf", priceList)
	if before != nil {
		before(s)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

// sendsIt starts the program and stops it once the email is dealt with.
func (p *program) sendsIt(t *testing.T) {
	t.Helper()
	site := p.start(t)
	db := openRead(t, p.data(newData))
	is := ""
	p.until(t, "the email of the freebie to be dealt with", func() (bool, string) {
		is = value(t, db, theGiftOfElif)
		return is != "waits", is
	})
	if is != "done" {
		t.Errorf("E5 after a start the email is %q, want done", is)
	}
	db.Close() // whoever has it open keeps the log beside it
	p.stops(t, site, syscall.SIGTERM)
	p.ends(t)
}

// TestAMessageThatWasStoredBeforeAKillGetsItsEmailAtTheNextStart, and none at the one after it.
func TestAMessageThatWasStoredBeforeAKillGetsItsEmailAtTheNextStart(t *testing.T) { // ACT-AC36, ACT-R16, E1, E5
	t.Parallel()
	box := postbox.Open(t)
	p := givesBy(t, box, func(s *store.Store) {
		// Two of one address, neither begun when the program was killed.
		accepted(t, s, "f1", "m1", time.Hour, map[string]string{"name": "Elif", "email": "elif@example.com"})
		accepted(t, s, "f1", "m2", time.Minute, map[string]string{"name": "Elif", "email": "Elif+2@example.com"})
	})
	p.sendsIt(t)
	gotBy(t, box, "ACT-R16 after the start,", "elif@example.com", 1)
	p.sendsIt(t)
	if n := len(box.Got()); n != 1 {
		t.Errorf("ACT-AC36 after two starts one address has %d emails, want one", n)
	}
}

// TestAnEmailThatWasCutOffIsSentAfterwards: the program ends while the mail server says nothing, before
// it has the email and once it has it.
func TestAnEmailThatWasCutOffIsSentAfterwards(t *testing.T) { // ACT-R16, E5
	t.Parallel()
	for name, tc := range map[string]struct {
		at  string // the step at which the mail server is silent
		how syscall.Signal
	}{
		"killed before the mail server's first word": {"", syscall.SIGKILL}, "killed when the mail server has it": {".", syscall.SIGKILL},
		"stopped before the mail server's first word": {"", syscall.SIGTERM},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var over, reached atomic.Bool
			says := func(step string) string {
				if over.Load() || step != tc.at {
					return ""
				}
				reached.Store(true)
				return "hold"
			}
			box := postbox.Start(t, &postbox.Box{Step: says, Answer: func(postbox.Mail) string { return says(".") }})
			p := givesBy(t, box, nil)
			at := p.start(t)
			resp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).PostForm(at+"/f/f1", typedBy("Elif", "elif@example.com"))
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusFound {
				t.Fatalf("the form answers %s", resp.Status)
			}
			p.until(t, "the mail server to be asked", func() (bool, string) { return reached.Load(), "it was not" })
			if tc.how == syscall.SIGKILL {
				if err := p.signal(tc.how); err != nil {
					t.Fatal(err)
				}
				if _, err := p.ended(longest); err != nil {
					t.Fatal(err)
				}
			} else {
				p.stops(t, at, tc.how)
				p.ends(t)
			}
			over.Store(true)
			if is := p.rows(t, theGiftOfElif); len(is) != 1 || is[0] != "waits" {
				t.Fatalf("E5 the email is %q after the program ended, want that it waits", is)
			}
			// What was cut off is taken up ten minutes later.
			p.sql(t, "UPDATE runs SET claimed_until = '', not_before = ''")
			p.sendsIt(t)
			p.sendsIt(t)
			gotBy(t, box, "E5 "+name+",", "elif@example.com", 1)
		})
	}
}
