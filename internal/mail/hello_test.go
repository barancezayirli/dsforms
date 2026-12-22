package mail_test

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
)

// T10-N7: what a server says to the greeting decides about the login, as in Go's
// own smtp.SendMail, which 1.3.0 used.
func TestTheLoginIsForAServerThatAsksForOne(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		host   string // "" is the box's own
		ehlo   string // what it answers, "" is that it takes a login
		reason string // of the email that isn't sent, "" when it is
		login  bool
	}{
		"it takes one": {login: true},
		// The oldest greeting has no logins, and the email goes out without.
		"it only knows HELO":              {ehlo: "502 not known"},
		"it only knows HELO, not here":    {host: "0.0.0.0", ehlo: "500 what?"},
		"it takes none":                   {ehlo: "250 postbox", reason: "server doesn't support AUTH"},
		"it takes none, but other things": {ehlo: "250-postbox\r\n250 8BITMIME", reason: "server doesn't support AUTH"},
		// Another computer over an open line. The address is every one of this computer.
		"an open line": {host: "0.0.0.0", reason: "unencrypted connection"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var steps []string
			box := postbox.Start(t, &postbox.Box{Step: func(step string) string {
				mu.Lock()
				defer mu.Unlock()
				steps = append(steps, step)
				if step == "EHLO" {
					return tt.ehlo
				}
				return ""
			}})
			if tt.host != "" {
				box.Host = tt.host
			}
			err := ends(t, box, mail.Limits{}, "Hello")
			mu.Lock()
			defer mu.Unlock()
			if asked := slices.Contains(steps, "AUTH"); asked != tt.login {
				t.Errorf("T10-N7 the talk went %q, want a login: %t", steps, tt.login)
			}
			if tt.reason != "" {
				if err == nil || !strings.Contains(err.Error(), tt.reason) || len(box.Got()) != 0 {
					t.Errorf("T10-N7 the send ended with %v and %d emails, want %q", err, len(box.Got()), tt.reason)
				}
				return
			}
			if err != nil || len(box.Got()) != 1 || (box.Got()[0].Login != "") != tt.login {
				t.Errorf("T10-N7 the send ended with %v and the emails %+v, want one", err, box.Got())
			}
		})
	}
}
