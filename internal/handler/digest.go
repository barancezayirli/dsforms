package handler

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// DigestMailer sends the daily quarantine digest. It is the SendLetter half of
// mail.Mailer, kept narrow so main.go can wire a nil and get no digest rather
// than a crash.
type DigestMailer interface {
	SendLetter(to, subject string, l letter.Letter) error
}

// DigestStore is what the quarantine digest needs from storage.
//
// Read-only. The digest reports what is held; MarkNotified and the restore path
// belong to the operator acting on the screen, not to the mail that tells them
// to look.
type DigestStore interface {
	HeldCount() (int, error)
	HeldSubmissions(forms store.FormScope, limit, offset int) ([]store.Submission, error)
	SubmissionSignals(submissionID string) ([]store.SpamSignal, error)
	GetForm(id string) (store.Form, error)
}

// Digest emails an operator once a day about what quarantine is holding.
//
// One message per day, never one per held submission: a spam run produces
// hundreds of holds, and a notification per hold would be indistinguishable
// from the spam it is reporting. The digest is off unless a recipient is
// configured.
type Digest struct {
	Store     DigestStore
	Mailer    DigestMailer
	To        string
	BaseURL   string
	Retention int
}

// Run sends one digest if there is anything to report.
//
// Returns whether a message was sent, so the caller and the tests can tell
// "nothing held" from "failed to send" — a silent no-op would look identical to
// a broken mailer.
func (d *Digest) Run() (bool, error) {
	if d.Mailer == nil || d.To == "" {
		return false, nil
	}

	held, err := d.Store.HeldSubmissions(store.AllForms(), 50, 0)
	if err != nil {
		return false, fmt.Errorf("digest: list held: %w", err)
	}
	if len(held) == 0 {
		// Nothing to say. An empty daily email trains people to ignore it.
		return false, nil
	}

	total, err := d.Store.HeldCount()
	if err != nil {
		return false, fmt.Errorf("digest: count held: %w", err)
	}

	subject := fmt.Sprintf("Formward: %s held for review", plural(total, "submission"))
	if err := d.Mailer.SendLetter(d.To, subject, d.letter(held, total)); err != nil {
		return false, fmt.Errorf("digest: send: %w", err)
	}
	return true, nil
}

// letter is the daily list: who wrote each of the newest held messages, through
// which form, why it is held and its score. Never the text of a message: this
// email leaves the server, and forwarding spam by mail is how a quarantine
// digest becomes a delivery mechanism.
func (d *Digest) letter(held []store.Submission, total int) letter.Letter {
	waiting := " are waiting"
	if total == 1 {
		waiting = " is waiting"
	}
	l := letter.Letter{
		Brand:  "Formward",
		Mark:   true,
		Title:  plural(total, "message") + waiting,
		Intro:  "Look for a real one before they are deleted. Each waits " + plural(d.Retention, "day") + ".",
		Button: &letter.Link{Text: "Open quarantine", URL: strings.TrimRight(d.BaseURL, "/") + "/admin/quarantine"},
		Foot:   "You get this once a day, only when something was held.",
	}
	if total > len(held) {
		l.After = fmt.Sprintf("And %d more", total-len(held))
	}
	forms := map[string]string{}
	for _, sub := range held {
		form, known := forms[sub.FormID]
		if !known {
			f, err := d.Store.GetForm(sub.FormID)
			if err != nil {
				log.Printf("digest: form %s: %v", sub.FormID, err)
				// An opaque id beats a blank, as on the quarantine page.
				f.Name = sub.FormID
			}
			form, forms[sub.FormID] = f.Name, f.Name
		}
		signals, err := d.Store.SubmissionSignals(sub.ID)
		reasons := strings.Join(heldRow{Signals: signals}.Rules(), ", ")
		if err != nil {
			log.Printf("digest: signals for %s: %v", sub.ID, err)
			reasons = "reason unavailable"
		}
		note := form
		if reasons != "" {
			note += ": " + reasons
		}
		// Who wrote is asked without the text, so that it never names them.
		fields, _ := sender.Split(sub.Data)
		others := make(map[string]string, len(fields))
		for _, f := range fields {
			others[f.Key] = f.Value
		}
		l.Items = append(l.Items, letter.Item{
			Title: sender.Label(others),
			Note:  note,
			Value: fmt.Sprintf("score %d", sub.SpamScore),
		})
	}
	return l
}

// Start runs the digest once a day until the process exits.
func (d *Digest) Start(interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		for range ticker.C {
			// Per tick: a malformed submission should cost one digest, not the
			// process. Run reads every held row, so it is the loop here most
			// exposed to bad data.
			safe.Do("quarantine digest", func() {
				sent, err := d.Run()
				if err != nil {
					log.Printf("quarantine digest: %v", err)
					return
				}
				if sent {
					log.Printf("quarantine digest sent to %s", d.To)
				}
			})
		}
	}()
}
