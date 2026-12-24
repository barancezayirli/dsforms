package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/go-chi/chi/v5"
)

// What is done with held messages. Every action says what it did and leads back
// to the page of the list it was taken from.

// backToList leads to the page of the list an action was taken from. A row
// named to take the focus is opened too.
func (h *QuarantineHandler) backToList(w http.ResponseWriter, r *http.Request, named string) {
	at := placeOf(r, named)
	at.Focus = r.FormValue("focus")
	http.Redirect(w, r, quarantinePath(h.Root)+at.Query("page"), http.StatusSeeOther)
}

// backToMessage leads to the page with the message still open.
func (h *QuarantineHandler) backToMessage(w http.ResponseWriter, r *http.Request, id string) {
	http.Redirect(w, r, openHeld(h.Root, id, placeOf(r, fromPage)), http.StatusSeeOther)
}

// outcome is what became of a message that was to be given back.
type outcome int

const (
	releasable outcome = iota
	releasedBefore
	releaseGone
	releaseFailed
	releaseWithoutForm
)

// heldWith reads one held message and the form it goes back into, before anything is
// changed: restoring and then finding the form unreadable left the row out of the queue,
// its notification unsent, and a notice reading "Restored to  as unread."
func (h *QuarantineHandler) heldWith(id string, forms map[string]store.Form) outcome {
	failed := func(result outcome, logLine string) outcome {
		log.Printf("quarantine: restore %s: %s", id, logLine)
		return result
	}
	sub, err := h.Store.GetHeldSubmission(id)
	switch {
	// A row that is no longer held is the ordinary result of a double-click or a
	// resubmitted POST, not a failure — the first request restored it. A row that is
	// gone was deleted or swept, and never reached the inbox.
	case errors.Is(err, store.ErrSubmissionGone):
		return failed(releaseGone, "gone")
	case errors.Is(err, store.ErrNotFound):
		return failed(releasedBefore, "already restored")
	case err != nil:
		return failed(releaseFailed, err.Error())
	}
	if _, read := forms[sub.FormID]; !read {
		form, err := h.Store.GetForm(sub.FormID)
		if err != nil {
			return failed(releaseWithoutForm, fmt.Sprintf("get form %s: %v", sub.FormID, err))
		}
		forms[sub.FormID] = form
	}
	return releasable
}

// errUnreadPlan is why nothing is given back where what is allowed can't be read: it
// stays held, and nothing is let in past a limit.
var errUnreadPlan = errors.New("what the plan allows can't be read")

// planUnread is what a person is told then.
const planUnread = "What your plan allows could not be read, so nothing was moved. Try again."

// release gives back these held messages in one write, the oldest first, as far as the
// month has room, and returns what was withheld while they sat in the queue; the caller
// has it sent.
func (h *QuarantineHandler) release(ids []string, forms map[string]store.Form) (out store.Released, send []outbound, err error) {
	if len(ids) == 0 {
		return out, nil, nil
	}
	allowed := h.Limits.Allowance()
	if allowed.Unread() {
		return out, nil, errUnreadPlan
	}
	if out, err = h.Store.ReleaseHeld(ids, allowed); err != nil {
		log.Printf("quarantine: restore: %v", err)
		return out, nil, err
	}
	h.Limits.Counted()
	for _, sub := range out.In {
		form, ok := forms[sub.FormID]
		if !ok || sub.Notified || !delivers(h.Notifier, h.Webhook, form) {
			continue
		}
		// The same pair the hold withheld, from the same function as on the submit
		// path. notified records delivery, not intent, so it is set only when the
		// email actually went; nothing currently re-drives a notified = 0 row, so a
		// failed send is not retried.
		send = append(send, deliveries(h.Work, "quarantine: restore", h.Notifier, h.Webhook, form, sub, func() {
			if err := h.Store.MarkNotified(sub.ID); err != nil {
				log.Printf("quarantine: mark notified %s: %v", sub.ID, err)
			}
		})...)
	}
	return out, send, nil
}

// sendLater sends what was given back: the emails one after another, and beside
// them the webhooks, so that neither waits for the other. Nobody waits for them.
func sendLater(work *underway.Work, sends []outbound) {
	byKind := map[string][]func(){}
	for _, out := range sends {
		byKind[out.kind] = append(byKind[out.kind], out.send)
	}
	for kind, inTurn := range byKind {
		work.InTurn(kind, inTurn...)
	}
}

// Restore gives one held message back.
func (h *QuarantineHandler) Restore(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	forms := map[string]store.Form{}
	result := h.heldWith(id, forms)
	var out store.Released
	var send []outbound
	var err error
	if result == releasable {
		out, send, err = h.release([]string{id}, forms)
		// Nothing was held by then: another request restored or deleted it between
		// the read and the write. Which of the two, it says when asked again.
		if err == nil && len(out.In)+out.Waiting == 0 {
			if result = h.heldWith(id, forms); result == releasable {
				result = releaseFailed
			}
		}
	}
	switch {
	case result == releasedBefore:
		h.tell(w, "success", "Already restored — it is in the inbox.")
	case result == releaseGone && h.Hosted:
		// Deleted, or waiting: nothing is told of which.
		h.tell(w, "error", noneHeld(1))
	case result == releaseGone:
		h.tell(w, "error", "That submission no longer exists — it was deleted or aged out of quarantine.")
	case result == releaseWithoutForm:
		// Names the actual cause. A generic message here would point the
		// operator at the submission, which is fine, rather than at the form,
		// which is not.
		h.tell(w, "error", "That submission could not be restored — its form could not be read.")
		h.backToMessage(w, r, id)
		return
	case result == releaseFailed, err != nil && !errors.Is(err, errUnreadPlan):
		h.tell(w, "error", "That submission could not be restored.")
		h.backToMessage(w, r, id)
		return
	case err != nil:
		h.tell(w, "error", planUnread)
		h.backToMessage(w, r, id)
		return
	case out.Waiting > 0:
		h.tellWaiting(w, out, 0, 0)
	default:
		msg := "Restored to " + forms[out.In[0].FormID].Name + " as unread."
		if len(send) > 0 {
			msg += " The notification is on its way."
			sendLater(h.Work, send)
		}
		h.tell(w, "success", msg)
	}
	h.backToList(w, r, fromPage)
}

// Picked gives back or deletes the messages whose boxes are ticked.
func (h *QuarantineHandler) Picked(w http.ResponseWriter, r *http.Request) {
	do := r.PostFormValue("do")
	ids := r.PostForm["ids"]
	// The route asks for marking; which button was pressed says whether this deletes.
	if do == "delete" && !h.Can(r, roles.Delete) {
		h.turnAway(w, r, roles.Delete)
		return
	}
	switch {
	case len(ids) == 0:
		h.tell(w, "error", nothingTicked)
	case do == "delete":
		h.remove(w, ids)
	case do == "restore":
		h.restoreAll(w, ids)
	}
	h.backToList(w, r, "page")
}

// restoreAll gives back each of these and says how many did what.
func (h *QuarantineHandler) restoreAll(w http.ResponseWriter, ids []string) {
	forms := map[string]store.Form{}
	var ready []string
	var failed int
	for _, id := range ids {
		switch h.heldWith(id, forms) {
		case releasable:
			ready = append(ready, id)
		case releaseFailed, releaseWithoutForm:
			failed++
		case releasedBefore, releaseGone:
		}
	}
	out, sends, err := h.release(ready, forms)
	switch {
	case errors.Is(err, errUnreadPlan):
		h.tell(w, "error", planUnread)
		return
	case err != nil:
		failed += len(ready)
	}
	sendLater(h.Work, sends)

	var said []string
	done := len(out.In)
	if done == 1 {
		said = append(said, "1 submission is back in its form, unread.")
		if len(sends) > 0 {
			said = append(said, "Its notification is on its way.")
		}
	} else if done > 1 {
		said = append(said, plural(done, "submission")+" are back in their forms, unread.")
		if len(sends) > 0 {
			said = append(said, "Notifications that were held back are on their way.")
		}
	}
	if out.Waiting > 0 {
		h.tellWaiting(w, out, len(sends), failed)
		return
	}
	kind := "success"
	if failed > 0 {
		kind = "error"
		said = append(said, plural(failed, "submission")+" could not be restored.")
	}
	if len(said) == 0 {
		kind, said = "error", []string{noneHeld(len(ids))}
	}
	h.tell(w, kind, strings.Join(said, " "))
}

// tellWaiting leaves what became of a "Not spam" that found no room for all, for the list:
// its numbers, of which the page makes the box (releasedBox).
func (h *QuarantineHandler) tellWaiting(w http.ResponseWriter, out store.Released, sends, failed int) {
	h.tell(w, waitingNotice, fmt.Sprintf("%d %d %d %d %d", len(out.In), out.Waiting, sends, failed, out.Until.Unix()))
}

// releasedBox is the box of what tellWaiting left, and whether all that it says could be read.
func (h *QuarantineHandler) releasedBox(r *http.Request, told string) (box map[string]any, whole bool) {
	var released Released
	var sends, failed int
	var until int64
	if _, err := fmt.Sscan(told, &released.In, &released.Waiting, &sends, &failed, &until); err != nil {
		log.Printf("quarantine: released: %v", err)
		return nil, false
	}
	released.Until = time.Unix(until, 0).UTC()
	whole = true
	if !isNil(h.Plan) {
		room, err := h.Plan.Room(plan.Messages)
		if whole = !logged("quarantine: released: the plan", err); whole {
			released.Of, released.Known = room.Of, true
		}
	}
	a, err := h.asking(r)
	whole = !logged("quarantine: released: whom to ask", err) && whole
	box = a.Released(released)
	// What else happened is told in the same box, after what it says.
	said := ""
	switch {
	case sends > 0 && released.In == 1:
		said = "Its notification is on its way."
	case sends > 0:
		said = "Notifications that were held back are on their way."
	}
	if failed > 0 {
		box["Kind"] = "error"
		said = strings.TrimSpace(said + " " + plural(failed, "submission") + " could not be restored.")
	}
	if said != "" {
		text, _ := box["Text"].(string)
		if words, ok := box["Words"].([]Piece); ok { // the sentence that asks comes last
			box["Words"] = append(words, Piece{Text: " " + said})
		} else {
			box["Text"] = text + " " + said
		}
	}
	return box, whole
}

// keptTo is the day, in UTC, until which something that waits is kept.
func keptTo(until time.Time) string { return until.UTC().Format("January 2") }

// noneHeld says that none of the messages asked about is held any more.
func noneHeld(asked int) string {
	if asked == 1 {
		return "That submission is no longer held."
	}
	return "Those submissions are no longer held."
}

// Delete permanently removes held submissions.
func (h *QuarantineHandler) Delete(w http.ResponseWriter, r *http.Request) {
	r.PostFormValue("ids") // reads the form, when nothing before this has
	ids := r.PostForm["ids"]
	// A message that could not be deleted stays open.
	if !h.remove(w, ids) && len(ids) == 1 {
		h.backToMessage(w, r, ids[0])
		return
	}
	h.backToList(w, r, "page")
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
	n, err := h.Store.DeleteHeld(ids, access.AllForms())
	switch {
	case err != nil && n > 0:
		// A partial delete is not a failure to report as "nothing happened":
		// those rows are permanently gone, and an operator who re-selects and
		// retries would otherwise reconcile against a count that never happened.
		log.Printf("quarantine: delete: %v", err)
		h.tell(w, "error",
			plural(n, "submission")+" deleted before the delete failed; the rest are still held.")
	case err != nil:
		log.Printf("quarantine: delete: %v", err)
		h.tell(w, "error", "Those submissions could not be deleted.")
	case n == 0:
		h.tell(w, "error", noneHeld(len(ids)))
	default:
		h.tell(w, "success", plural(n, "submission")+" deleted.")
	}
	return err == nil
}

// Empty deletes what was held when the page was drawn, which its form says: the
// number shown and the newest one. What came since stays.
//
// One set-based statement rather than a fetch-then-delete-by-id: enumerating ids
// capped the button at SQLite's 32766-parameter limit and silently truncated at
// whatever page size was fetched.
func (h *QuarantineHandler) Empty(w http.ResponseWriter, r *http.Request) {
	shown, err := strconv.Atoi(r.PostFormValue("shown"))
	mark := store.HeldMark{Since: r.PostFormValue("newest_since"), ID: r.PostFormValue("newest_id"), Count: shown}
	if err != nil || shown < 0 || mark.Since == "" || mark.ID == "" {
		log.Printf("quarantine: empty: the form does not say what was shown")
		badForm(w, h.Templates, http.StatusBadRequest, h.AssetVer, h.Root)
		return
	}
	n, left, err := h.Store.ClearShownHeld(mark)
	var more *store.CountMismatchError
	switch {
	case errors.As(err, &more):
		h.tell(w, "error", plural(left, "submission")+
			" are held now, more than the page showed, so nothing was deleted.")
	case err != nil:
		log.Printf("quarantine: empty: %v", err)
		h.tell(w, "error", "The quarantine could not be emptied.")
	default:
		said := plural(n, "submission") + " deleted."
		switch {
		case left == 1:
			said += " 1 that arrived meanwhile is still held."
		case left > 1:
			said += " " + sender.Count(left) + " that arrived meanwhile are still held."
		}
		h.tell(w, "success", said)
	}
	http.Redirect(w, r, quarantinePath(h.Root), http.StatusSeeOther)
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

	h.tell(w, "success",
		"Logged as a false positive. Restore it too if you have not already.")
	h.backToMessage(w, r, sub.ID)
}

// plural renders "1 submission" / "3 submissions".
func plural(n int, word string) string { return counted(n, word, word+"s") }

// counted is plural for a word whose many is another word.
func counted(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return sender.Count(n) + " " + many
}
