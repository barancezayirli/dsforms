package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// What is done with held messages. Every action says what it did and leads back
// to the page of the list it was taken from.

// place is the page of the list and its rows that an action's form or address
// names, the page under the name given.
func place(r *http.Request, name string) (page, size int) {
	page, _ = strconv.Atoi(r.FormValue(name))
	size, _ = strconv.Atoi(r.FormValue("size"))
	return page, size
}

// backToList leads to the page of the list an action was taken from, with the
// focus on the row that was named to take it.
func backToList(w http.ResponseWriter, r *http.Request) {
	page, size := place(r, "page")
	q := url.Values{}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	if size = NormalisePageSize(size); size != PageSizes[0] {
		q.Set("size", strconv.Itoa(size))
	}
	if focus := r.FormValue("focus"); focus != "" {
		q.Set("focus", focus)
	}
	to := quarantinePath
	if len(q) > 0 {
		to += "?" + q.Encode()
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// backToMessage leads to the page with the message still open.
func backToMessage(w http.ResponseWriter, r *http.Request, id string) {
	page, size := place(r, fromPage)
	http.Redirect(w, r, openHeld(id, page, size), http.StatusSeeOther)
}

// outcome is what became of a message that was to be given back.
type outcome int

const (
	released outcome = iota
	releasedBefore
	releaseGone
	releaseFailed
	releaseWithoutForm
)

// release puts a held submission back into its form as unread and sends what
// was withheld while it sat in the queue. sends says whether anything is sent.
func (h *QuarantineHandler) release(id string) (result outcome, form store.Form, sends bool) {
	failed := func(result outcome, logLine string) (outcome, store.Form, bool) {
		log.Printf("quarantine: restore %s: %s", id, logLine)
		return result, store.Form{}, false
	}
	// A row that is no longer held is the ordinary result of a double-click or a
	// resubmitted POST, not a failure — the first request restored it. A row
	// that is gone was deleted or swept, and never reached the inbox.
	missed := func(err error) (outcome, store.Form, bool) {
		switch {
		case errors.Is(err, store.ErrSubmissionGone):
			return failed(releaseGone, "gone")
		case errors.Is(err, store.ErrNotFound):
			return failed(releasedBefore, "already restored")
		}
		return failed(releaseFailed, err.Error())
	}

	// The held submission is read first so the form can be resolved *before*
	// anything is mutated. Restoring and then discovering the form is
	// unreadable left the row out of the queue, its notification unsent, and
	// the operator looking at a green flash reading "Restored to  as unread."
	sub, err := h.Store.GetHeldSubmission(id)
	if err != nil {
		return missed(err)
	}
	form, err = h.Store.GetForm(sub.FormID)
	if err != nil {
		return failed(releaseWithoutForm, fmt.Sprintf("get form %s: %v", sub.FormID, err))
	}
	// Same races, one step later: another request restored or deleted it
	// between the read above and this UPDATE.
	sub, err = h.Store.RestoreSubmission(id)
	if err != nil {
		return missed(err)
	}

	if sub.Notified || !delivers(h.Notifier, h.Webhook, form) {
		return released, form, false
	}
	// Async and panic-guarded, matching the submit path — and sending the same
	// pair the hold withheld. deliver attempts them independently, shared with
	// the submit path so the two cannot drift again. notified records delivery,
	// not intent, so it is set only when the email actually went; nothing
	// currently re-drives a notified = 0 row, so a failed send is not retried.
	go safe.Do("quarantine: restore", func() {
		if deliver("quarantine: restore", h.Notifier, h.Webhook, form, sub) {
			if err := h.Store.MarkNotified(sub.ID); err != nil {
				log.Printf("quarantine: mark notified %s: %v", sub.ID, err)
			}
		}
	})
	return released, form, true
}

// Restore gives one held message back.
func (h *QuarantineHandler) Restore(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	result, form, sends := h.release(id)
	kind, msg := "error", ""
	switch result {
	case released:
		kind, msg = "success", "Restored to "+form.Name+" as unread."
		if sends {
			msg += " The notification is on its way."
		}
	case releasedBefore:
		kind, msg = "success", "Already restored — it is in the inbox."
	case releaseGone:
		msg = "That submission no longer exists — it was deleted or aged out of quarantine."
	case releaseWithoutForm:
		// Names the actual cause. A generic message here would point the
		// operator at the submission, which is fine, rather than at the form,
		// which is not.
		msg = "That submission could not be restored — its form could not be read."
	case releaseFailed:
		msg = "That submission could not be restored."
	}
	flash.Set(w, h.SecretKey, kind, msg)
	if result == releaseFailed || result == releaseWithoutForm {
		backToMessage(w, r, id)
		return
	}
	backToList(w, r)
}

// Picked gives back or deletes the messages whose boxes are ticked.
func (h *QuarantineHandler) Picked(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ids := r.PostForm["ids"]
	switch r.PostFormValue("do") {
	case "delete":
		h.remove(w, ids)
	case "restore":
		h.restoreAll(w, ids)
	}
	backToList(w, r)
}

// restoreAll gives back each of these and says how many went.
func (h *QuarantineHandler) restoreAll(w http.ResponseWriter, ids []string) {
	var done, failed int
	sends := false
	for _, id := range ids {
		switch result, _, sent := h.release(id); result {
		case released:
			done++
			sends = sends || sent
		case releaseFailed, releaseWithoutForm:
			failed++
		case releasedBefore, releaseGone:
		}
	}

	var said []string
	if done == 1 {
		said = append(said, "1 submission is back in its form, unread.")
		if sends {
			said = append(said, "Its notification is on its way.")
		}
	} else if done > 1 {
		said = append(said, plural(done, "submission")+" are back in their forms, unread.")
		if sends {
			said = append(said, "Notifications that were held back are on their way.")
		}
	}
	kind := "success"
	if failed > 0 {
		kind = "error"
		said = append(said, plural(failed, "submission")+" could not be restored.")
	}
	if len(said) == 0 && len(ids) > 0 {
		kind, said = "error", []string{noneHeld(len(ids))}
	}
	if len(said) > 0 {
		flash.Set(w, h.SecretKey, kind, strings.Join(said, " "))
	}
}

// noneHeld says that none of the messages asked about is held any more.
func noneHeld(asked int) string {
	if asked == 1 {
		return "That submission is no longer held."
	}
	return "Those submissions are no longer held."
}

// Delete permanently removes held submissions.
func (h *QuarantineHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ids := r.PostForm["ids"]
	// A message that could not be deleted stays open.
	if !h.remove(w, ids) && len(ids) == 1 {
		backToMessage(w, r, ids[0])
		return
	}
	backToList(w, r)
}

// remove deletes these and says what went. It returns false when it failed.
func (h *QuarantineHandler) remove(w http.ResponseWriter, ids []string) bool {
	if len(ids) == 0 {
		return true
	}
	// Report what went, not what was asked for. A stale page can carry ids the
	// retention sweep already purged or another admin already deleted; those
	// match nothing, and counting the request instead of the result overstates
	// it — the same defect Empty was rewritten to fix.
	n, err := h.Store.DeleteHeld(ids, store.AllForms())
	switch {
	case err != nil && n > 0:
		// A partial delete is not a failure to report as "nothing happened":
		// those rows are permanently gone, and an operator who re-selects and
		// retries would otherwise reconcile against a count that never happened.
		log.Printf("quarantine: delete: %v", err)
		flash.Set(w, h.SecretKey, "error",
			plural(n, "submission")+" deleted before the delete failed; the rest are still held.")
	case err != nil:
		log.Printf("quarantine: delete: %v", err)
		flash.Set(w, h.SecretKey, "error", "Those submissions could not be deleted.")
	case n == 0:
		flash.Set(w, h.SecretKey, "error", noneHeld(len(ids)))
	default:
		flash.Set(w, h.SecretKey, "success", plural(n, "submission")+" deleted.")
	}
	return err == nil
}

// Empty deletes the entire queue.
//
// One set-based statement rather than a fetch-then-delete-by-id: enumerating ids
// capped the button at SQLite's 32766-parameter limit and silently truncated at
// whatever page size was fetched, so on a queue large enough to need emptying it
// either failed outright or reported a count it had not actually deleted.
func (h *QuarantineHandler) Empty(w http.ResponseWriter, r *http.Request) {
	n, err := h.Store.DeleteAllHeld()
	if err != nil {
		log.Printf("quarantine: empty: %v", err)
		flash.Set(w, h.SecretKey, "error", "The quarantine could not be emptied.")
	} else {
		flash.Set(w, h.SecretKey, "success", plural(n, "submission")+" deleted.")
	}
	http.Redirect(w, r, "/admin/quarantine", http.StatusSeeOther)
}

// Report records a false positive for weight tuning.
//
// There is nowhere to send it — Formward is self-hosted and talks to nobody — so
// this logs a labelled sample locally. The design handoff asked for "at minimum,
// log it; do not silently discard", and an operator who reports one deserves to
// find it in their own logs.
func (h *QuarantineHandler) Report(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	sub, err := h.Store.GetHeldSubmission(id)
	if err != nil {
		// Both reasons a held row can be missing are a 404 here: there is
		// nothing to report on either way. Restore has to tell them apart
		// because its two messages differ; this one does not.
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrSubmissionGone) {
			h.NotFound(w, r)
			return
		}
		h.broke(w, fmt.Errorf("quarantine: report %s: %w", id, err))
		return
	}
	signals, err := h.Store.SubmissionSignals(id)
	if err != nil {
		log.Printf("quarantine: report %s: signals: %v", id, err)
	}

	rules := make([]string, 0, len(signals))
	for _, sig := range signals {
		rules = append(rules, string(sig.Check))
	}
	// Field values are deliberately not logged, here as everywhere else: the
	// rules and the score are what a weight-tuning exercise needs, and the
	// submission itself stays in the database where it already is.
	log.Printf("screen: FALSE POSITIVE reported for submission %s (form %s) — score %d, threshold %d, rules [%s]",
		sub.ID, sub.FormID, sub.SpamScore, sub.HeldThreshold, strings.Join(rules, " "))

	flash.Set(w, h.SecretKey, "success",
		"Logged as a false positive. Restore it too if you have not already.")
	backToMessage(w, r, sub.ID)
}

// plural renders "1 submission" / "3 submissions".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return itoa(n) + " " + word + "s"
}
