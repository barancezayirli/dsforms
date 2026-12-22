package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// The quarantine's page. What is done there is in quarantine_actions.go, and the
// filter rules are in quarantine_rules.go.

// QuarantineStore is what the quarantine screen needs from storage.
//
// It is the only surface that can both read held submissions and *edit* the
// rules that hold them, because reviewing what was caught and adjusting what
// catches it are one operator concern, even though they render as two screens.
// SubmitStore reads the rules and bumps a hit counter, but cannot add or delete
// one.
type QuarantineStore interface {
	AddFilterRule(kind, ruleType, value, note string) (screen.Rule, error)
	DeleteAllHeld() (int, error)
	DeleteFilterRule(id string) (bool, error)
	DeleteHeld(ids []string, forms store.FormScope) (int, error)
	GetForm(id string) (store.Form, error)
	GetHeldSubmission(id string) (store.Submission, error)
	HeldCount() (int, error)
	HeldSince(days int, forms store.FormScope) (held, total int, err error)
	HeldSubmissions(forms store.FormScope, limit, offset int) ([]store.Submission, error)
	ListFilterRules() ([]screen.Rule, error)
	ListForms(forms store.FormScope) ([]store.FormSummary, error)
	MarkNotified(id string) error
	RestoreSubmission(id string) (store.Submission, error)
	SubmissionSignals(submissionID string) ([]store.SpamSignal, error)
}

// QuarantineHandler serves the spam review queue and the filter rules screen.
//
// The queue exists because the pre-quarantine scorer used to drop a matching submission
// with no record kept, which made a false positive unrecoverable. Every action
// here is about making that recoverable: see why it was held, put it back, or
// confirm it was right.
type QuarantineHandler struct {
	Base
	Store QuarantineStore

	// Notifier and Webhook send what was withheld while a submission sat in
	// quarantine. The hold path withholds *both*, so restoring must make good on
	// both — sending only the email leaves a restored lead in the inbox and
	// never in the CRM, with nothing anywhere to say so.
	Notifier Notifier
	Webhook  WebhookSender

	// RetentionDays is how long held submissions are kept, for the UI copy. It
	// is derived from quarantineRetention in main.go, so the two cannot drift.
	RetentionDays int

	// DefaultThreshold is the instance-wide threshold, shown as the meter's
	// reference point when a held row predates per-submission recording.
	DefaultThreshold int
}

// heldRow is one row of the queue, with the breakdown already resolved.
type heldRow struct {
	store.Submission
	FormName string
	Signals  []store.SpamSignal
	From     string
	Age      string

	// SignalsFailed distinguishes "this submission has no recorded signals"
	// from "the breakdown could not be read", which look identical otherwise.
	SignalsFailed bool
}

// FromWhole is the sender's name for the panel of the one that is open.
func (r heldRow) FromWhole() string { return senderName(r.Data) }

// Written is what the person sent, for the part that also shows an accepted
// message.
func (r heldRow) Written() writtenFields {
	fields, message := splitSubmissionFields(r.Data)
	return writtenFields{Fields: fields, Message: message, Hidden: hiddenBlocks(r.Data)}
}

// writtenFields are the values the part "message-fields" takes.
type writtenFields struct {
	Fields  []Field
	Message string
	Hidden  []HiddenBlock
}

// Sender is the address a rule about this sender is made from, or "" when the
// screener takes none for the sender.
func (r heldRow) Sender() string {
	address, _ := screen.SenderAddress(r.Data)
	return address
}

// Rules returns the rule names that fired, for the Signals column.
func (h heldRow) Rules() []string {
	seen := map[screen.Check]bool{}
	var out []string
	for _, sig := range h.Signals {
		if seen[sig.Check] {
			continue
		}
		seen[sig.Check] = true
		out = append(out, RuleLabel(sig.Check))
	}
	return out
}

type quarantineData struct {
	PageData
	Rows     []heldRow
	Selected *heldRow
	// Gone is set when the address names a message that is no longer held.
	Gone bool

	// Meter geometry for the selected row.
	MeterPercent int
	MeterMax     int
	Threshold    int

	HeldTotal         int
	AwaitingCount     int
	HeldRecent        int
	TrafficRecent     int
	HeldRecentUnknown bool
	// Oldest is how long the oldest held message of all has waited, or "".
	Oldest        string
	RetentionDays int
	Pager         Pagination

	// Next is the row that takes the focus when the open message leaves the
	// list: the one after it, or before it when it is the last. Focus is the row
	// that the address says to focus.
	Next  string
	Focus string
	// Back leads from the open message to its row.
	Back string

	// Fragment is set when the response is the panel alone rather than the whole
	// page, so the panel knows to carry the degraded notice the shell would
	// otherwise provide.
	Fragment bool
}

// Recent is what stands as the number of messages held in 30 days, and Share
// what stands under it.
func (d quarantineData) Recent() string { return numberOr(d.HeldRecent, d.HeldRecentUnknown) }

// Share is the part of the traffic that was held.
func (d quarantineData) Share() string {
	if d.HeldRecentUnknown {
		return "count unavailable"
	}
	return strconv.Itoa(Percent(d.HeldRecent, d.TrafficRecent)) + "% of traffic"
}

// EmptyQuestion is what is asked before the whole quarantine is deleted.
func (d quarantineData) EmptyQuestion() string {
	if d.HeldTotal == 1 {
		return "Delete 1 held submission? This cannot be undone."
	}
	return "Delete all " + strconv.Itoa(d.HeldTotal) + " held submissions? This cannot be undone."
}

// Open is the address of a held message, opened from the page of the list shown.
func (d quarantineData) Open(id string) string {
	return openHeld(id, d.Pager.Page, d.Pager.PageSize) + "#held-panel"
}

// ListPlace is what the address of a delete says of the page of the list, and of
// the row that takes the focus afterwards.
func (d quarantineData) ListPlace() string {
	place := listPlace("page", d.Pager.Page, d.Pager.PageSize)
	if d.Next == "" {
		return place
	}
	sep := "?"
	if place != "" {
		sep = "&"
	}
	return place + sep + "focus=" + url.QueryEscape(d.Next)
}

// PagesURL is the address of a page of the list, up to the page's number.
func (d quarantineData) PagesURL() string { return pagesURL(quarantinePath, d.Pager.PageSize) }

const quarantinePath = "/admin/quarantine"

// openHeld is the address of the page with a held message open.
func openHeld(id string, page, size int) string {
	return quarantinePath + "?sel=" + url.QueryEscape(id) + strings.Replace(listPlace(fromPage, page, size), "?", "&", 1)
}

// Page renders the quarantine queue.
func (h *QuarantineHandler) Page(w http.ResponseWriter, r *http.Request) {
	total, err := h.Store.HeldCount()
	if err != nil {
		h.broke(w, fmt.Errorf("quarantine: count: %w", err))
		return
	}
	query := r.URL.Query()
	named := "page"
	if query.Get(fromPage) != "" {
		named = fromPage
	}
	page, size := placeOf(r, named)
	pager := NewPagination(page, size, total)

	held, err := h.Store.HeldSubmissions(store.AllForms(), pager.PageSize, pager.Offset())
	if err != nil {
		h.broke(w, fmt.Errorf("quarantine: list: %w", err))
		return
	}

	names, namesFailed := h.formNames()
	signalsFailed := false
	rows := make([]heldRow, 0, len(held))
	for _, sub := range held {
		row := h.row(sub, names)
		signalsFailed = signalsFailed || row.SignalsFailed
		rows = append(rows, row)
	}

	// The open message is the one the address names, whatever page it is on, and
	// the first of the page when it names none.
	var selected *heldRow
	var next string
	gone := false
	wanted := query.Get("sel")
	for i := range rows {
		if rows[i].ID != wanted && (wanted != "" || i > 0) {
			continue
		}
		selected = &rows[i]
		switch {
		case i+1 < len(rows):
			next = rows[i+1].ID
		case i > 0:
			next = rows[i-1].ID
		}
		break
	}
	inList := selected != nil
	if selected == nil && wanted != "" {
		sub, err := h.Store.GetHeldSubmission(wanted)
		switch {
		case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrSubmissionGone):
			gone = true
		case err != nil:
			h.broke(w, fmt.Errorf("quarantine: get %s: %w", wanted, err))
			return
		default:
			row := h.row(sub, names)
			signalsFailed = signalsFailed || row.SignalsFailed
			selected = &row
		}
	}

	// On the screen dedicated to spam volume, a failed query rendering "0 held ·
	// 0% of traffic" reads as "the filter caught nothing in 30 days".
	heldRecent, trafficRecent, sinceErr := h.Store.HeldSince(30, store.AllForms())
	if sinceErr != nil {
		log.Printf("quarantine: held since: %v", sinceErr)
	}
	// The oldest of all, which is the last of the last page.
	var oldest string
	var oldestErr error
	if total > 0 {
		var last []store.Submission
		if last, oldestErr = h.Store.HeldSubmissions(store.AllForms(), 1, total-1); oldestErr != nil {
			log.Printf("quarantine: oldest: %v", oldestErr)
		} else if len(last) > 0 {
			oldest = Age(last[0].QuarantinedSince())
		}
	}

	data := quarantineData{
		PageData:          h.Shell(w, r, "Quarantine", "quarantine"),
		Rows:              rows,
		Selected:          selected,
		Gone:              gone,
		HeldTotal:         total,
		AwaitingCount:     total,
		HeldRecent:        heldRecent,
		TrafficRecent:     trafficRecent,
		HeldRecentUnknown: sinceErr != nil,
		Oldest:            oldest,
		RetentionDays:     h.RetentionDays,
		Threshold:         h.DefaultThreshold,
		Pager:             pager,
		Next:              next,
		Focus:             query.Get("focus"),
		Back:              "#held-list",
		Fragment:          r.Header.Get("X-Fragment") != "",
	}
	// Per-row degradation is right for a single unreadable breakdown, but the
	// page still owes an aggregate signal — a queue where every Form column has
	// fallen back to a raw id is the "reads like a fresh install" shape.
	data.Degraded = data.Degraded || sinceErr != nil || oldestErr != nil || signalsFailed || namesFailed
	if selected != nil {
		// app.js puts the panel beside a list that has the row.
		if inList || data.Fragment {
			data.Back = "#held-" + selected.ID
		}
		if selected.HeldThreshold != 0 {
			data.Threshold = selected.HeldThreshold
		}
		// The meter never reads as full at the threshold itself: a submission
		// that scraped in at exactly the threshold looks very different from
		// one that tripled it, and the operator is judging that difference.
		data.MeterMax = max(12, selected.SpamScore)
		data.MeterPercent = min(100, Percent(selected.SpamScore, data.MeterMax))
	}

	// app.js swaps just the panel when a row is clicked.
	if data.Fragment {
		h.send(w, "quarantine.html", "held-panel", http.StatusOK, data)
		return
	}
	h.Render(w, "quarantine.html", data)
}

// row is a held message as the page shows it.
func (h *QuarantineHandler) row(sub store.Submission, names map[string]string) heldRow {
	signals, err := h.Store.SubmissionSignals(sub.ID)
	if err != nil {
		// Rendering a hold with no stated reason reads as "the filter is
		// arbitrary" — the exact impression this queue exists to prevent —
		// so an unreadable breakdown says so instead of showing nothing.
		log.Printf("quarantine: signals for %s: %v", sub.ID, err)
	}
	name := names[sub.FormID]
	if name == "" {
		// An opaque id beats a blank cell.
		name = sub.FormID
	}
	return heldRow{
		Submission: sub,
		FormName:   name,
		Signals:    signals,
		From:       senderLabel(sub.Data),
		// Time in quarantine, not time since it was submitted: this is read
		// against "Auto-deleted after N days", and it is the age the retention
		// sweep counts.
		Age:           Age(sub.QuarantinedSince()),
		SignalsFailed: err != nil,
	}
}

// formNames returns form ids to display names, and whether the lookup failed.
//
// The failure is reported rather than only logged because callers fall back to
// the raw form id: every row's Form column degrades at once, which is the
// "page reads like a fresh install" shape the Degraded banner exists for.
func (h *QuarantineHandler) formNames() (map[string]string, bool) {
	forms, err := h.Store.ListForms(store.AllForms())
	if err != nil {
		log.Printf("quarantine: list forms: %v", err)
		return nil, true
	}
	names := make(map[string]string, len(forms))
	for _, f := range forms {
		names[f.ID] = f.Name
	}
	return names, false
}
