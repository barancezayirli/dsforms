package main

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// An email to a waitlist and a restore of a backup that was made while it went out: with
// the worker and the page, by the Backups page. The states in the file are in
// internal/backup.

const maybeSentBefore = "Restored from a backup, so it may have been sent already."

// TestNobodyGetsAWaitlistEmailOnceMoreAfterARestore: the email goes to four people, and
// the backup is made while the mail server has the third. The restore comes when all is
// done, while the server has the last one, or when its answer could not be written
// down, whatever that answer is. Nobody gets one more, the page names whoever may have none,
// and the next email goes to all.
func TestNobodyGetsAWaitlistEmailOnceMoreAfterARestore(t *testing.T) { // GRD-AC14, F7, fix-end R1
	t.Parallel()
	const first, last = "p2@example.com", "p1@example.com" // of the two that aren't sent in the backup
	all := []string{last, first, "p3@example.com", "p4@example.com"}
	const ended, atServer, unwritten = "after that round", "while the server has the last", "before the last answer is written"
	for _, tt := range []struct{ when, says string }{
		{ended, ""}, {ended, "550 no such mailbox"},
		{atServer, ""}, {atServer, "451 try again later"}, {atServer, "550 no such mailbox"}, {atServer, "end"},
		{unwritten, ""}, {unwritten, "451 try again later"}, {unwritten, "550 no such mailbox"}, {unwritten, "end"},
	} {
		t.Run(fmt.Sprintf("restored %s, which says %q", tt.when, tt.says), func(t *testing.T) {
			t.Parallel()
			came, says := make(chan string), make(chan string)
			var mu sync.Mutex
			had := map[string]int{}
			var over bool // the first round, in which the test says each answer
			box := postbox.Open(t, &postbox.Box{Answer: func(m postbox.Mail) string {
				mu.Lock()
				had[m.To[0]]++
				asks := !over
				mu.Unlock()
				if !asks {
					return ""
				}
				came <- m.To[0]
				return <-says
			}})
			m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "hello@boxworks.example", BaseURL: site}
			worker := &broadcaster.Worker{Mailer: m, BatchSize: 10, MaxAttempts: 3}
			r, s := routerWith(t, serverDeps{mailer: m, sendMailer: m, worker: worker})
			worker.Store = s
			aWaitlist(t, s, "w1", "Launch", len(all))
			v := admin(t, r)
			sent := must(t, sendsLetter(t, v, v.get(writeTo), theLetter()), 302)

			var content []byte
			ends := func(when string) {
				t.Helper()
				if must(t, admin(t, r).restore(content), 302).to != "/admin/login" {
					t.Fatalf("F6 the backup is not restored %s", when)
				}
				page := must(t, admin(t, r).get(sent.to), 200)
				if got := readSent(t, page); got["waiting"] != "0" || strings.Contains(page.words, "It goes on") {
					t.Errorf("F7 after the restore the page says %v, want that nobody waits and it has ended: %q", got, mainOf(page).words)
				}
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				inARow(t, 1, worker.RunOnce)
			}()
			late := time.After(support.Hangs)
			for going := true; going; {
				select {
				case who := <-came:
					answer := ""
					switch who {
					case first:
						content = backupOf(t, s)
					case last:
						answer = tt.says
						if tt.when == unwritten {
							if _, err := s.DB().Exec(nothingIsWritten); err != nil {
								t.Fatal(err)
							}
						}
						if tt.when == atServer {
							ends(tt.when)
						}
					}
					says <- answer
				case <-done:
					going = false
				case <-late:
					t.Fatalf("F7 after %v the round has not ended", support.Hangs)
				}
			}
			mu.Lock()
			over = true
			mu.Unlock()
			if tt.when != atServer {
				ends(tt.when)
			}

			inARow(t, 4, worker.RunOnce)
			inARow(t, 4, (&broadcaster.Worker{Store: s, Mailer: m, BatchSize: 10, MaxAttempts: 3}).RunOnce) // after a new start
			times := func(when string, want int) {
				t.Helper()
				mu.Lock()
				defer mu.Unlock()
				for _, who := range all {
					if had[who] != want {
						t.Errorf("F7 %s the server had %d emails to %s, want %d", when, had[who], who, want)
					}
				}
			}
			times("after the restore", 1)

			v = admin(t, r)
			page := must(t, v.get(sent.to), 200)
			got, whys := readSent(t, page), whysOf(page)
			if got["waiting"] != "0" || got["failed"] != fmt.Sprint(len(whys)) || got["sent"] != fmt.Sprint(len(all)-len(whys)) {
				t.Errorf("F7 the page says %v, and names %q", got, whys)
			}
			if whys[first] != maybeSentBefore && whys[first] != mayHaveArrived {
				t.Errorf("F7 %s was with the mail server in the backup, and the page says %q", first, whys[first])
			}
			for _, who := range all[2:] {
				if why, named := whys[who]; named {
					t.Errorf("F7 %s had it before the backup was made, and the page says %q", who, why)
				}
			}
			why, named := whys[last]
			if tt.when == ended {
				if why != maybeSentBefore {
					t.Errorf("F7 %s waited in the backup, and the page says %q, want %q", last, why, maybeSentBefore)
				}
				// One was tried once, as the backup has it, and the other never.
				if said := inTries.FindString(page.words); said != "" || !strings.Contains(page.words, seeWhy) {
					t.Errorf("GRD-AC27 the page says that they were given up %q, which is not true of both", said)
				}
			} else if !named && tt.says != "" {
				t.Errorf("F7 the server did not take the email to %s, and the page does not name them", last)
			}

			must(t, sendsLetter(t, v, v.get(writeTo), theLetter()), 302)
			inARow(t, 2, worker.RunOnce)
			times("after the next email", 2)
		})
	}
}
