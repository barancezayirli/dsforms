package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"

	"github.com/barancezayirli/formward/internal/redact"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// One message: beside its list, and on a page of its own.

// Field is one key/value pair in the reader's field grid.
type Field struct {
	Key   string
	Value string
}

// HiddenBlock is one region of a submission that MCP clients are not shown,
// with the original lines quoted in full.
//
// The admin is the audience the redaction is not protecting: an operator
// deciding whether this was an attack, a test, or a false positive needs the
// characters, not a summary of them. So the reader marks what was withheld and
// then prints it.
type HiddenBlock struct {
	Field   string
	InName  bool
	Line    int
	Through int
	Reason  string
	Matched string
	Lines   []string
}

// Quoted is the lines of a block as they were sent.
func (b HiddenBlock) Quoted() string { return strings.Join(b.Lines, "\n") }

// hiddenBlocks reports what the MCP path would remove from these fields.
//
// It calls the same function the MCP path calls rather than reading a stored
// flag. Nothing is written when a submission arrives, so there is no column to
// migrate, no backfill for the submissions already in the database, and — the
// reason that matters — no way for the mark to drift from what clients are
// actually served, because it is the same code answering both questions.
func hiddenBlocks(data map[string]string) []HiddenBlock {
	_, hits := redact.Fields(data)
	if len(hits) == 0 {
		return nil
	}
	out := make([]HiddenBlock, 0, len(hits))
	for _, h := range hits {
		block := HiddenBlock{
			Field: h.Field, InName: h.InName, Line: h.Line, Through: h.Through,
			Reason: h.Reason.Describe(), Matched: h.Matched,
		}

		// A hit about a field *name* names a field that was dropped rather than
		// cleaned, so there is no value to quote; the operator sees the name
		// itself in the field grid above. Read from the flag, not from an empty
		// Field — a form can legitimately post an empty key.
		if !h.InName {
			lines := strings.Split(data[h.Field], "\n")
			from, to := h.Line-1, h.Through
			if from < 0 || to > len(lines) || from >= to {
				// A report that does not line up with the value it came from is
				// a bug in redact, not something to render around. Skipped
				// rather than clamped: a quietly wrong quotation is worse than
				// none.
				continue
			}
			block.Lines = lines[from:to]
		}
		out = append(out, block)
	}
	return out
}

// submissionDetailData holds the data passed to submission_detail.html.
type submissionDetailData struct {
	PageData
	Form       store.Form
	Submission store.Submission

	// Fields are the submission's data keys in sorted order, excluding the
	// message body. Sorted because Go randomises map iteration and the old
	// template ranged over the map directly — so the reader reshuffled its own
	// field order on every refresh.
	Fields  []Field
	Message string

	Signals []store.SpamSignal

	// Hidden is what an MCP client would not have been shown. Empty for almost
	// every submission, and the template renders nothing at all when it is.
	Hidden []HiddenBlock

	NewerID  string
	OlderID  string
	Position int
	Total    int
	// SignalsFailed distinguishes "nothing was recorded" from "the breakdown
	// could not be read"; PositionKnown suppresses the "N of M" counter rather
	// than rendering "0 of 0" from a query that failed.
	SignalsFailed bool
	PositionKnown bool
	// Fragment is the side panel; without it the same is a page of its own.
	Fragment bool
	// Place keeps the page of the list in the addresses that lead back to it and
	// that delete, and LinkPlace in those of the next message.
	Place     string
	LinkPlace string
}

// readSubmission reads one message, and answers when there is none.
func (h *AdminHandler) readSubmission(w http.ResponseWriter, r *http.Request, id string) (store.Submission, bool) {
	sub, err := h.Store.GetSubmission(id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
		return store.Submission{}, false
	case err != nil:
		h.broke(w, fmt.Errorf("get submission %s: %w", id, err))
		return store.Submission{}, false
	}
	return sub, true
}

// SubmissionDetail renders a single submission detail page and auto-marks it read.
func (h *AdminHandler) SubmissionDetail(w http.ResponseWriter, r *http.Request) {
	formID := chi.URLParam(r, "formID")
	subID := chi.URLParam(r, "subID")

	form, ok := h.readForm(w, r, formID)
	if !ok {
		return
	}
	sub, ok := h.readSubmission(w, r, subID)
	if !ok {
		return
	}
	// Under another form's address it is not there, and stays unread.
	if sub.FormID != formID {
		h.NotFound(w, r)
		return
	}

	// A held submission belongs to the quarantine screen, which shows the score
	// breakdown and the restore/confirm controls this page has none of. The
	// guard comes before the auto-mark below: without it, opening a guessable
	// held id here would silently mark it read from a screen that cannot act on
	// it. Sending the operator to the right screen beats a 404.
	if sub.IsHeld {
		http.Redirect(w, r, "/admin/quarantine?sel="+subID, http.StatusSeeOther)
		return
	}

	// Auto-mark read. The in-memory flag follows the write, not the intent: it
	// used to be set unconditionally, so a failed MarkRead rendered the
	// submission as read while the database still said unread — the sidebar
	// badge kept counting it and the inbox row kept its unread styling, and the
	// reader disagreed with both.
	markReadFailed := false
	if !sub.Read {
		if err := h.Store.MarkRead(subID); err != nil {
			log.Printf("submission detail: mark read %s error: %v", subID, err)
			markReadFailed = true
		} else {
			sub.Read = true
		}
	}

	fields, message := splitSubmissionFields(sub.Data)

	// A restored submission keeps its spam score, so an unreadable breakdown
	// renders "score 11" with nothing beside it — the inverse of the bug the
	// full-column read was written to fix.
	signals, signalsErr := h.Store.SubmissionSignals(subID)
	if signalsErr != nil {
		log.Printf("submission detail: signals for %s: %v", subID, signalsErr)
	}
	// A failed Neighbours renders the drawer counter as "0 of 0" — a hard
	// numeric claim manufactured from a query that did not run.
	newer, older, position, total, neighboursErr := h.Store.Neighbours(formID, subID)
	if neighboursErr != nil {
		log.Printf("submission detail: neighbours for %s: %v", subID, neighboursErr)
	}

	data := submissionDetailData{
		PageData:   h.Shell(w, r, form.Name, "forms"),
		Form:       form,
		Submission: sub,
		Fields:     fields,
		Message:    message,
		Hidden:     hiddenBlocks(sub.Data),
		Signals:    signals,
		NewerID:    newer,
		OlderID:    older,
		Position:   position,
		Total:      total,

		// Distinguishes "no signals recorded" from "the breakdown could not be
		// read", which look identical otherwise — the same distinction heldRow
		// makes on the quarantine screen.
		SignalsFailed: signalsErr != nil,
		// No position for a message that was deleted while it was read.
		PositionKnown: neighboursErr == nil && position > 0,
		Fragment:      r.Header.Get("X-Fragment") != "",
	}
	page, size := placeOf(r, fromPage)
	data.Place, data.LinkPlace = listPlace("page", page, size), listPlace(fromPage, page, size)
	data.Degraded = data.Degraded || signalsErr != nil || neighboursErr != nil || markReadFailed

	// app.js asks for the same URL with X-Fragment when it opens the drawer over
	// the list. Without JS — or when the link is opened directly, or shared —
	// the identical content renders as a full page instead.
	if data.Fragment {
		h.send(w, "submission_detail.html", "drawer", http.StatusOK, data)
		return
	}
	h.Render(w, "submission_detail.html", data)
}

// messageKeys are the field names rendered as the message body rather than as a
// row in the field grid.
var messageKeys = map[string]bool{"message": true, "body": true, "content": true}

// splitSubmissionFields separates the message body from the rest of a
// submission's fields and returns those fields in a stable order.
func splitSubmissionFields(data map[string]string) ([]Field, string) {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var (
		fields  []Field
		message string
	)
	for _, k := range keys {
		if messageKeys[strings.ToLower(k)] && message == "" {
			message = data[k]
			continue
		}
		fields = append(fields, Field{Key: k, Value: data[k]})
	}
	return fields, message
}
