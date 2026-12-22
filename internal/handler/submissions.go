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

// formDetailData holds the data passed to form_detail.html.
type formDetailData struct {
	PageData
	Form          store.Form
	Submissions   []store.Submission
	TotalCount    int
	UnreadCount   int
	UnreadUnknown bool
	HeldCount     int
	HeldUnknown   bool
	Pager         Pagination
}

// submissionDetailData holds the data passed to submission_detail.html.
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
}

const pageSize = 20

// FormDetail renders the paginated submissions table for a form.
func (h *AdminHandler) FormDetail(w http.ResponseWriter, r *http.Request) {
	formID := chi.URLParam(r, "id")
	form, err := h.Store.GetForm(formID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "form not found", http.StatusNotFound)
			return
		}
		log.Printf("admin: get form %s: %v", formID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	total, err := h.Store.CountSubmissions(formID)
	if err != nil {
		log.Printf("admin: count submissions for %s: %v", formID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	pager := PaginationFrom(r, total)

	subs, err := h.Store.ListSubmissionsPaged(formID, pager.PageSize, pager.Offset())
	if err != nil {
		log.Printf("admin: list submissions for %s: %v", formID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// "inbox zero" is a positive assertion, so a swallowed error here is worse
	// than the bare 0 it renders: it tells the operator there is nothing waiting.
	// Same treatment as the Held stat below.
	unread, unreadErr := h.Store.UnreadCount(formID)
	if unreadErr != nil {
		log.Printf("admin: unread count for %s: %v", formID, unreadErr)
	}
	// The Held stat is the only per-form sign that this form's submissions are
	// being quarantined, so a swallowed error here tells an operator debugging
	// "why did my client's enquiry never arrive" that nothing is held — which
	// may be false. HeldUnknown makes the template render "—" instead of "0".
	held, heldErr := h.Store.HeldCountForForm(formID)
	if heldErr != nil {
		log.Printf("admin: held count for %s: %v", formID, heldErr)
	}

	data := formDetailData{
		PageData:      h.Shell(w, r, form.Name, "forms"),
		Form:          form,
		Submissions:   subs,
		TotalCount:    total,
		UnreadCount:   unread,
		UnreadUnknown: unreadErr != nil,
		HeldCount:     held,
		HeldUnknown:   heldErr != nil,
		Pager:         pager,
	}
	data.Degraded = data.Degraded || unreadErr != nil || heldErr != nil
	h.Render(w, "form_detail.html", data)
}

// SubmissionDetail renders a single submission detail page and auto-marks it read.
func (h *AdminHandler) SubmissionDetail(w http.ResponseWriter, r *http.Request) {
	formID := chi.URLParam(r, "formID")
	subID := chi.URLParam(r, "subID")

	form, err := h.Store.GetForm(formID)
	if err != nil {
		http.Error(w, "form not found", http.StatusNotFound)
		return
	}

	sub, err := h.Store.GetSubmission(subID)
	if err != nil {
		http.Error(w, "submission not found", http.StatusNotFound)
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
		PositionKnown: neighboursErr == nil && total > 0,
	}
	data.Degraded = data.Degraded || signalsErr != nil || neighboursErr != nil || markReadFailed

	// app.js asks for the same URL with X-Fragment when it opens the drawer over
	// the list. Without JS — or when the link is opened directly, or shared —
	// the identical content renders as a full page instead.
	if r.Header.Get("X-Fragment") != "" {
		tmpl := h.Templates["submission_detail.html"]
		if err := tmpl.ExecuteTemplate(w, "drawer", data); err != nil {
			log.Printf("submission drawer template error: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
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

// MarkRead handles POST to mark a single submission as read.
func (h *AdminHandler) MarkRead(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	sub, err := h.Store.GetSubmission(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "submission not found", http.StatusNotFound)
			return
		}
		log.Printf("mark read: get submission %s error: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	if err := h.Store.MarkRead(id); err != nil {
		log.Printf("mark read: %s error: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/forms/"+sub.FormID, http.StatusFound)
}

// MarkAllRead handles POST to mark all submissions for a form as read.
func (h *AdminHandler) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	if err := h.Store.MarkAllRead(id); err != nil {
		log.Printf("mark all read: form %s error: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/forms/"+id, http.StatusFound)
}

// DeleteSubmission handles POST to delete a single submission.
func (h *AdminHandler) DeleteSubmission(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	sub, err := h.Store.GetSubmission(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "submission not found", http.StatusNotFound)
			return
		}
		log.Printf("delete submission: get %s error: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	if err := h.Store.DeleteSubmission(id); err != nil {
		log.Printf("delete submission: %s error: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/forms/"+sub.FormID, http.StatusFound)
}

// BulkDeleteSubmissions handles POST to delete multiple submissions for a
// form at once. Missing/empty "ids" deletes nothing.
func (h *AdminHandler) BulkDeleteSubmissions(w http.ResponseWriter, r *http.Request) {
	formID := chi.URLParam(r, "id")

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ids := r.PostForm["ids"]

	if err := h.Store.DeleteSubmissions(formID, ids); err != nil {
		log.Printf("bulk delete submissions: form %s error: %v", formID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/forms/"+formID, http.StatusFound)
}

// ExportCSV handles GET to export submissions as CSV.
func (h *AdminHandler) ExportCSV(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	f, err := h.Store.GetForm(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "form not found", http.StatusNotFound)
			return
		}
		log.Printf("export csv: get form %s error: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	subs, err := h.Store.ListSubmissions(id)
	if err != nil {
		log.Printf("export csv: list submissions for %s error: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// Collect union of all data keys
	keySet := make(map[string]struct{})
	for _, s := range subs {
		for k := range s.Data {
			keySet[k] = struct{}{}
		}
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	filename := fmt.Sprintf("%s-submissions.csv", f.ID)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))

	header := append([]string{"id", "submitted_at", "ip", "read"}, keys...)
	rows := make([][]string, 0, len(subs))
	for _, s := range subs {
		readVal := "false"
		if s.Read {
			readVal = "true"
		}
		row := []string{s.ID, s.CreatedAt.Format("2006-01-02T15:04:05Z"), s.IP, readVal}
		for _, k := range keys {
			row = append(row, csvSafe(s.Data[k]))
		}
		rows = append(rows, row)
	}

	if err := writeCSV(w, header, rows); err != nil {
		// Nothing can be done for this response — a 200 and part of the body have
		// already gone out. Logged with the form and the counts so a short file
		// is diagnosable instead of a mystery. It used to be neither.
		log.Printf("export csv: form %s download is truncated: %v", id, err)
	}
}
