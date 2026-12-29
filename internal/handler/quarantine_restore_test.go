package handler

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Giving a held submission back, and the notifications it was held without.

// Restoring is the feature's reason to exist: the submission returns to its
// form unread, and the notification withheld while it sat in quarantine is
// finally sent.
func TestQuarantineRestoreSendsWithheldNotification(t *testing.T) {
	t.Parallel()
	s, m, r := setupQuarantine(t)
	seedHeld(t, s, "h1", 6, []store.SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 6}})

	w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/h1/restore", "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", w.Code)
	}

	subs, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("ListSubmissions: %v", err)
	}
	if len(subs) != 1 || subs[0].ID != "h1" {
		t.Fatalf("restored submission is not in the inbox: %v", subs)
	}
	if subs[0].Read {
		t.Error("a restored submission must be unread — nobody has seen it")
	}

	if !m.Wait(support.Hangs) {
		t.Fatal("the notification withheld during quarantine was never sent")
	}

	// The breakdown survives: it is the evidence of a false positive.
	signals, err := s.SubmissionSignals("h1")
	if err != nil {
		t.Fatalf("SubmissionSignals: %v", err)
	}
	if len(signals) != 1 {
		t.Errorf("signals discarded on restore: got %d, want 1", len(signals))
	}
}

// A restore must make good on BOTH withheld notifications. The hold path
// withholds the email and the webhook; sending only the email leaves a restored
// lead sitting in the inbox and never reaching the CRM, with nothing anywhere
// to indicate the webhook was skipped.
func TestQuarantineRestoreAlsoFiresTheWebhook(t *testing.T) {
	t.Parallel()
	s, m, wh, r := setupQuarantineWithWebhook(t)

	// The seeded form needs a webhook configured for one to be owed.
	f, err := s.GetForm("f1")
	if err != nil {
		t.Fatalf("GetForm: %v", err)
	}
	f.WebhookURL = "https://hooks.example.com/abc"
	f.WebhookFormat = "generic"
	if err := updateForm(s, f); err != nil {
		t.Fatalf("updateForm: %v", err)
	}
	seedHeld(t, s, "h1", 6, nil)

	if w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/h1/restore", ""); w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", w.Code)
	}
	if !m.Wait(support.Hangs) {
		t.Error("the withheld email was not sent")
	}
	if !wh.wait(support.Hangs) {
		t.Fatal("the withheld webhook was not sent")
	}

	// Asserting only that a webhook fired would pass if the wrong form's hook
	// fired, or if the payload carried the wrong submission.
	call, ok := wh.lastCall()
	if !ok {
		t.Fatal("no webhook call recorded")
	}
	if call.Form.ID != "f1" {
		t.Errorf("webhook form = %q, want f1", call.Form.ID)
	}
	if call.Sub.ID != "h1" {
		t.Errorf("webhook submission = %q, want the restored h1", call.Sub.ID)
	}
	if call.Sub.IsHeld {
		t.Error("webhook carried a submission still marked held")
	}
}

// A restore owes both deliveries the hold withheld. It used to owe them
// sequentially: the notifier's error returned out of the goroutine before the
// webhook block, so a dead SMTP server silently cost the operator the CRM
// delivery too — while the flash still read "Restored to Contact as unread."
//
// submit.go, the path this was modelled on, attempts both independently. The two
// copies had drifted, and the existing webhook test could not see it because
// mockMailer's sends always succeeded.
func TestQuarantineRestoreFiresTheWebhookEvenWhenEmailFails(t *testing.T) {
	t.Parallel()
	s, r, wh := setupQuarantineWithFailingMailer(t)

	f, err := s.GetForm("f1")
	if err != nil {
		t.Fatalf("GetForm: %v", err)
	}
	f.WebhookURL = "https://hooks.example.com/abc"
	f.WebhookFormat = "generic"
	if err := updateForm(s, f); err != nil {
		t.Fatalf("updateForm: %v", err)
	}
	seedHeld(t, s, "h1", 6, nil)

	if w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/h1/restore", ""); w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", w.Code)
	}
	if !wh.wait(support.Hangs) {
		t.Fatal("email failed and the webhook was never attempted")
	}

	// The email genuinely did not go, so notified must stay 0 — the flag records
	// delivery, and a restore that could not notify has not notified.
	sub, err := s.GetSubmission("h1")
	if err != nil {
		t.Fatalf("GetSubmission: %v", err)
	}
	if sub.Notified {
		t.Error("notified = true after the notification failed")
	}
	if sub.IsHeld {
		t.Error("the submission is still held; the restore itself must succeed")
	}
}

// If the form cannot be read, the restore must not happen at all — the previous
// order restored the row, skipped the notification, and flashed a success
// message with an empty form name.
func TestQuarantineRestoreAbortsWhenTheFormIsUnreadable(t *testing.T) {
	t.Parallel()
	s, m, _, r := setupQuarantineWithWebhook(t)
	seedHeld(t, s, "h1", 6, nil)

	// Delete the form out from under the held row. Foreign keys cascade, so
	// reach past the store to leave an orphan — the state a concurrent delete
	// would produce.
	if _, err := s.DB().Exec("PRAGMA foreign_keys=OFF"); err != nil {
		t.Fatalf("pragma: %v", err)
	}
	if _, err := s.DB().Exec("DELETE FROM forms WHERE id = 'f1'"); err != nil {
		t.Fatalf("orphan the submission: %v", err)
	}

	w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/h1/restore", "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", w.Code)
	}

	// The submission must still be held: a restore that could not notify is a
	// restore that should not have happened.
	held, err := s.HeldSubmissions(access.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions: %v", err)
	}
	if len(held) != 1 {
		t.Errorf("submission left quarantine despite the form being unreadable: %v", held)
	}
	if m.Wait(200 * time.Millisecond) {
		t.Error("a notification was sent for a restore that did not complete")
	}
}

// Restoring twice must not send the withheld notification twice — a double
// click or a resubmitted POST is the ordinary way this happens.
func TestQuarantineRestoreIsIdempotent(t *testing.T) {
	t.Parallel()
	s, m, _, r := setupQuarantineWithWebhook(t)
	seedHeld(t, s, "h1", 6, nil)

	if w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/h1/restore", ""); w.Code != http.StatusSeeOther {
		t.Fatalf("first restore: status = %d", w.Code)
	}
	if !m.Wait(support.Hangs) {
		t.Fatal("first restore sent no notification")
	}
	w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/h1/restore", "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("second restore: status = %d", w.Code)
	}

	// No Wait here. Waiting on a timeout to prove an *absence* is a sleep in
	// disguise: it passes for the wrong reason under load, and it cannot fail
	// fast. The second restore returns before it can spawn a goroutine, so the
	// count is settled by the time the response is written.
	if n := m.callCount(); n != 1 {
		t.Errorf("notifications sent = %d, want exactly 1", n)
	}

	// The message the operator sees has to be true. Reporting failure for a
	// submission that *is* restored sends them back to the queue to look for
	// something now sitting in the inbox — the original scar, one layer up.
	typ, msg := flashFrom(t, w)
	if typ == "error" {
		t.Errorf("second restore flashed an error (%q); the submission was already restored", msg)
	}
	if !strings.Contains(strings.ToLower(msg), "already restored") {
		t.Errorf("flash = %q, want it to say the submission was already restored", msg)
	}
}

// TestQuarantineRestoreDistinguishesGoneFromAlreadyRestored is the regression
// test for a fix that manufactured the opposite lie.
//
// Round 2 fixed a false negative — "could not be restored" for a submission that
// *was* restored — by treating store.ErrNotFound as "already restored". But
// GetHeldSubmission returns ErrNoRows for two different facts: the row exists and
// is no longer held, and there is no such row at all. Collapsing both into a
// success flash means an operator clicking Restore on a row the 30-day retention
// sweep deleted is told it is in their inbox. It is not, and never will be.
//
// The asymmetry is the lesson: fixing one direction of an error message without
// asking what the opposite case now reports just moves the untruth.
func TestQuarantineRestoreDistinguishesGoneFromAlreadyRestored(t *testing.T) {
	t.Parallel()

	t.Run("already restored says so", func(t *testing.T) {
		t.Parallel()
		s, _, r := setupQuarantine(t)
		seedHeld(t, s, "h1", 6, nil)
		doAdminRequest(t, s, r, "POST", "/admin/quarantine/h1/restore", "")

		w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/h1/restore", "")
		typ, msg := flashFrom(t, w)
		if typ == "error" {
			t.Errorf("flashed an error (%q) for a submission that was restored", msg)
		}
		if !strings.Contains(strings.ToLower(msg), "already restored") {
			t.Errorf("flash = %q, want it to say already restored", msg)
		}
	})

	t.Run("a purged submission is not reported as delivered", func(t *testing.T) {
		t.Parallel()
		s, _, r := setupQuarantine(t)
		seedHeld(t, s, "gone", 6, nil)
		if _, err := s.ClearHeld(store.HeldFilter{Forms: access.AllForms()}, 1); err != nil {
			t.Fatalf("ClearHeld: %v", err)
		}

		w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/gone/restore", "")
		typ, msg := flashFrom(t, w)
		if typ == "success" {
			t.Errorf("flashed success (%q) for a submission that no longer exists — "+
				"the operator will look for it in an inbox it will never reach", msg)
		}
		if strings.Contains(strings.ToLower(msg), "already restored") {
			t.Errorf("flash = %q, want it to say the submission is gone, not restored", msg)
		}
	})

	t.Run("an id that never existed is not reported as delivered", func(t *testing.T) {
		t.Parallel()
		s, _, r := setupQuarantine(t)
		w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/never-existed/restore", "")
		typ, msg := flashFrom(t, w)
		if typ == "success" {
			t.Errorf("flashed success (%q) for an id that never existed", msg)
		}
	})
}

// updateForm saves what a test says of a form, section by section, as its pages do.
func updateForm(s *store.Store, f store.Form) error {
	return errors.Join(s.SaveBasics(f.ID, f.Name, f.EmailTo), s.SaveStrictness(f.ID, f.SpamThreshold),
		s.SaveAfterSubmit(f.ID, f.Redirect, f.WebhookURL, f.WebhookFormat))
}
