package mail_test

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
)

// T10-N8: with a login set, a server is told nothing of an email before it took
// that login, and the reason says so in plain words. Without one, an email goes to
// any server.
func TestAnEmailWaitsForTheLogin(t *testing.T) {
	t.Parallel()
	const (
		none = "the mail server takes no login"
		no   = "the mail server refused the login"
		open = "the line to the mail server is not encrypted, so the login is not sent"
		away = "0.0.0.0" // not known as this computer, and reaches it
	)
	for name, tt := range map[string]struct {
		host       string // "" is the box's own
		user, pass string
		ehlo, auth string   // what the server answers, "" is yes
		reason     []string // what the error says, none when the email goes out
	}{
		"the login is taken": {user: login, pass: "secret"},

		"it only knows HELO":              {user: login, pass: "secret", ehlo: "502 not known", reason: []string{none}},
		"it only knows HELO, far away":    {host: away, user: login, pass: "secret", ehlo: "500 what?", reason: []string{none}},
		"it takes none":                   {user: login, pass: "secret", ehlo: "250 postbox", reason: []string{none}},
		"it takes none, but other things": {user: login, pass: "secret", ehlo: "250-postbox\r\n250 8BITMIME", reason: []string{none}},
		"the login is wrong":              {user: login, pass: "secret", auth: "535 wrong password", reason: []string{no, "535", "wrong password"}},
		"the login fails for now":         {user: login, pass: "secret", auth: "454 try later", reason: []string{no, "454", "try later"}},
		"it asks for something else":      {user: login, pass: "secret", auth: "334 ", reason: []string{"login"}},
		"an open line":                    {host: away, user: login, pass: "secret", reason: []string{open}},

		"no login set":                 {},
		"no login set, only HELO":      {ehlo: "502 not known"},
		"no login set, and none taken": {ehlo: "250 postbox"},
		"no login set, far away":       {host: away},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var steps []string
			box := postbox.Start(t, &postbox.Box{Step: func(step string) string {
				mu.Lock()
				defer mu.Unlock()
				steps = append(steps, step)
				return map[string]string{"EHLO": tt.ehlo, "AUTH": tt.auth}[step]
			}})
			host := tt.host
			if host == "" {
				host = box.Host
			}
			err := sending(t, &mail.Mailer{Host: host, Port: box.Port, User: tt.user, Pass: tt.pass, From: sender}, "Hello")
			mu.Lock()
			defer mu.Unlock()
			if asked, want := slices.Contains(steps, "AUTH"), tt.user != "" && (tt.reason == nil || tt.auth != ""); asked != want {
				t.Errorf("T10-N8 the talk went %q, want a login: %t", steps, want)
			}
			if tt.reason == nil {
				if err != nil || len(box.Got()) != 1 || (box.Got()[0].Login != "") != (tt.user != "") {
					t.Errorf("T10-N8 the send ended with %v and the emails %+v, want one", err, box.Got())
				}
				return
			}
			for _, told := range []string{"MAIL", "RCPT", "DATA", "TEXT"} {
				if slices.Contains(steps, told) {
					t.Errorf("T10-N8 the server was told %s without a login: %q", told, steps)
				}
			}
			if err == nil || len(box.Got()) != 0 {
				t.Fatalf("T10-N8 the send ended with %v and %d emails, want an error and none", err, len(box.Got()))
			}
			for _, says := range tt.reason {
				if !strings.Contains(err.Error(), says) {
					t.Errorf("T10-N8 the reason is %q, want %q in it", err, says)
				}
			}
		})
	}
}
