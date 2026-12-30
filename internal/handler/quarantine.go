package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/sender"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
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
	AddressRules(forms []string) (map[string]fields.Rules, error)
	AddFilterRule(kind, ruleType, value, note string) (screen.Rule, error)
	ClearShownHeld(m store.HeldMark) (deleted, left int, err error)
	DeleteFilterRule(id string) (bool, error)
	DeleteHeld(ids []string, forms access.FormScope) (int, error)
	GetHeldSubmission(id string) (store.Submission, error)
	GoesIn(id string, a store.Allowance) (bool, error)
	HeldSince(days int, forms access.FormScope) (held, total int, err error)
	HeldSubmissions(forms access.FormScope, limit, offset int) ([]store.Submission, error)
	HeldLinksAtWork(now time.Time) (bool, error)
	LinksAtWork(ids []string, now time.Time) (map[string]bool, error)
	ListFilterRules() ([]screen.Rule, error)
	ListForms(forms access.FormScope) ([]store.FormSummary, error)
	NewestHeld() (store.HeldMark, error)
	runs.Data
	ReleaseHeld(ids []string, a store.Allowance) (store.Released, error)
	SubmissionSignals(submissionID string) ([]store.SpamSignal, error)
	Tally(month string) (store.Tally, error)
}

// QuarantineHandler serves the spam review queue and the filter rules screen.
//
// The queue exists because the pre-quarantine scorer used to drop a matching submission
// with no record kept, which made a false positive unrecoverable. Every action
// here is about making that recoverable: see why it was held, put it back, or
// confirm it was right.
type QuarantineHandler struct {
	Base
	Store  QuarantineStore
	Limits Limits
	// Consents is AdminHandler.Consents, for what is said of the emails that giving back
	// sends. nil on an install.
	Consents Consents

	// Notifier and Webhook send what was withheld while a submission sat in
	// quarantine. The hold path withholds *both*, so restoring must make good on
	// both — sending only the email leaves a restored lead in the inbox and
	// never in the CRM, with nothing anywhere to say so.
	Notifier Notifier
	Webhook  WebhookSender
	Work     *underway.Work // counts what goes out
	// Runner is SubmitHandler.Runner.
	Runner *runs.Runner
	own    runners

	// RetentionDays is how long an install keeps held submissions, for the UI copy. It
	// is derived from quarantineRetention in main.go, so the two cannot drift. Where a
	// plan says how long, Limits.HeldDays does.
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
	Accepts  fields.Rules // the form's, for whose address the message has
	From     string
	Age      string

	// Sends says that giving it back sends the notification that was held.
	Sends bool

	// SignalsFailed distinguishes "this submission has no recorded signals"
	// from "the breakdown could not be read", which look identical otherwise.
	SignalsFailed bool
}

// Writer is who wrote the message.
func (r heldRow) Writer() sender.Writer { return r.Accepts.Writer(r.Data) }

// FromWhole is the sender's name for the panel of the one that is open.
func (r heldRow) FromWhole() string {
	if r.Hidden {
		return hiddenSender
	}
	return r.Writer().Name()
}

// hiddenSender stands where a sender who can't be read would.
const hiddenSender = "Hidden sender"

// Written is what the person sent, for the part that also shows an accepted
// message.
func (r heldRow) Written() writtenFields {
	fields, message := sender.Split(r.Data)
	return writtenFields{Fields: fields, Message: message, Hidden: hiddenBlocks(r.Data)}
}

// writtenFields are the values the part "message-fields" takes.
type writtenFields struct {
	Fields  []sender.Field
	Message string
	Hidden  []HiddenBlock
}

// Sender is the address a rule about this sender is made from, or "" when the
// screener takes none for the sender.
func (r heldRow) Sender() string {
	address, _ := screen.SenderAddressAt(r.Data, r.Writer().At)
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
		out = append(out, screen.RuleLabel(sig.Check))
	}
	return out
}

type quarantineData struct {
	PageData
	HiddenBox map[string]any // in place of the open message, where it can't be read
	Rows      []heldRow
	Selected  *heldRow
	// Gone is set when the address names a message that is no longer held.
	Gone bool
	// Returns says that "Not spam" puts the open message back in its form now.
	Returns bool

	// Meter geometry for the selected row, and the threshold it was judged by.
	// Threshold is the instance's.
	MeterPercent int
	MeterMax     int
	Applied      int
	Threshold    int

	// Chosen is set when the address names the open message: a phone then shows
	// it alone, in place of the list.
	Chosen bool
	// Newest is what the page was drawn from, for "Empty quarantine".
	Newest store.HeldMark

	HeldTotal int
	// Links is the listed messages whose link to a freebie still works, and HeldLinks whether a
	// held one has such a link.
	Links             map[string]bool
	HeldLinks         bool
	AwaitingCount     int
	HeldRecent        int
	TrafficRecent     int
	HeldRecentUnknown bool
	// Oldest is how long the oldest held message of all has waited, or "".
	Oldest        string
	RetentionDays int
	// RetentionUnknown is set when how long they are kept can't be read: no number
	// stands for it then.
	RetentionUnknown bool
	// RecentDays is over how many days HeldRecent was counted, or 0 when those can't be read.
	RecentDays int
	Pager      Pagination

	// Next is the row that takes the focus when the open message leaves the
	// list: the one after it, or before it when it is the last. Focus is the row
	// that the address says to focus and to open.
	Next  string
	Focus string
	// Back leads from the open message to the page of the list, at its row.
	Back string

	// Fragment is set when the response is the panel alone rather than the whole
	// page, so the panel knows to carry the degraded notice the shell would
	// otherwise provide.
	Fragment bool
}

// days is how long held messages are kept, in words, or "" when that can't be read.
func (d quarantineData) days() string {
	if d.RetentionUnknown {
		return ""
	}
	return Counted(d.RetentionDays, "day", "days")
}

// Subtitle stands under the heading.
func (d quarantineData) Subtitle() string {
	threshold := "threshold " + strconv.Itoa(d.Threshold)
	if days := d.days(); days != "" {
		return "Auto-deleted after " + days + " · " + threshold
	}
	return threshold
}

// Retention is the number of days a held message is kept, as it stands among the numbers.
func (d quarantineData) Retention() string {
	if d.RetentionUnknown {
		return dash
	}
	return strconv.Itoa(d.RetentionDays) + "d"
}

// RetentionLine stands under it.
func (d quarantineData) RetentionLine() string {
	if d.RetentionUnknown {
		return "could not be read"
	}
	return "then deleted automatically"
}

// ClearText is what is said where nothing is held.
func (d quarantineData) ClearText() string {
	text := "Nothing has crossed the threshold. Held submissions appear here with the score breakdown that put them there"
	if days := d.days(); days != "" {
		return text + ", and are deleted after " + days + "."
	}
	return text + "."
}

// GoneText is what is said of a message that the address names and that is not held. What
// became of it is not told on the hosted service, where it may be waiting.
func (d quarantineData) GoneText() string {
	if d.Hosted {
		return "This submission is no longer held."
	}
	return "This submission is no longer held. It was given back to its form, or deleted."
}

// RecentLabel heads the number of messages held lately.
func (d quarantineData) RecentLabel() string {
	if d.RecentDays == 0 {
		return "Held"
	}
	return "Held (" + strconv.Itoa(d.RecentDays) + "d)"
}

// Recent is what stands as the number of messages held lately, and Share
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
		return "Delete 1 held submission? This cannot be undone." + LinkStops(d.HeldLinks)
	}
	return "Delete all " + sender.Count(d.HeldTotal) + " held submissions? This cannot be undone." + LinkStops(d.HeldLinks)
}

// PanelName is what a screen reader calls the open message.
func (d quarantineData) PanelName() string {
	if d.Selected == nil {
		return "Held message"
	}
	return "Held message from " + d.Selected.FromWhole()
}

// Open is the address of a held message, opened from the page of the list shown.
func (d quarantineData) Open(id string) string {
	at := d.place()
	at.Chosen = id
	return quarantinePath(d.Root) + at.Query(fromPage) + "#held-panel"
}

// ListPlace is what the address of a delete says of the page of the list, and of
// the row that is opened afterwards.
func (d quarantineData) ListPlace() string {
	at := d.place()
	at.Focus = d.Next
	return at.Query("page")
}

func (d quarantineData) place() Place { return Place{Page: d.Pager.Page, Size: d.Pager.PageSize} }

// PagesURL is the address of a page of the list, up to the page's number.
func (d quarantineData) PagesURL() string {
	return pagesURL(quarantinePath(d.Root), "", d.Pager.PageSize)
}

// quarantinePath is the address of the quarantine of the organization at root.
func quarantinePath(root string) string { return root + "/admin/quarantine" }

// openHeld is the address of the page with a held message open.
func openHeld(root, id string, at Place) string {
	at.Chosen = id
	return quarantinePath(root) + at.Query(fromPage)
}

// Page renders the quarantine queue.
func (h *QuarantineHandler) Page(w http.ResponseWriter, r *http.Request) {
	fragment := piece(w, r)
	newest, err := h.Store.NewestHeld()
	if err != nil {
		h.Broke(w, fmt.Errorf("quarantine: newest: %w", err))
		return
	}
	total := newest.Count
	query := r.URL.Query()
	named := "page"
	if query.Get(fromPage) != "" {
		named = fromPage
	}
	at := placeOf(r, named)
	pager := NewPagination(at.Page, at.Size, total)

	held, err := h.Store.HeldSubmissions(access.AllForms(), pager.PageSize, pager.Offset())
	if err != nil {
		h.Broke(w, fmt.Errorf("quarantine: list: %w", err))
		return
	}

	names, namesFailed := h.formNames()
	reasons := h.reasonsOf(r, h.Store)
	signalsFailed := false
	forms := make([]string, len(held))
	for i, sub := range held {
		forms[i] = sub.FormID
	}
	rules, rulesErr := h.Store.AddressRules(forms)
	rows := make([]heldRow, 0, len(held))
	for _, sub := range held {
		row := h.row(reasons, sub, names, rules[sub.FormID])
		signalsFailed = signalsFailed || row.SignalsFailed
		rows = append(rows, row)
	}

	// The open message is the one the address names, whatever page it is on; after
	// an action, the row the address says to focus; and else the first of the page.
	wanted, focus := query.Get("sel"), query.Get("focus")
	at = Place{Page: pager.Page, Size: pager.PageSize}
	open := -1
	for i := range rows {
		if rows[i].ID == wanted || wanted == "" && rows[i].ID == focus {
			open = i
			break
		}
	}
	if open < 0 && wanted == "" && len(rows) > 0 {
		open = 0
	}
	var selected *heldRow
	var next string
	gone := false
	switch {
	case open >= 0:
		selected = &rows[open]
		switch {
		case open+1 < len(rows):
			next = rows[open+1].ID
		case open > 0:
			next = rows[open-1].ID
		case pager.Page > 1:
			// The only row of the last page: what comes before it is on the page before.
			before, err := h.Store.HeldSubmissions(access.AllForms(), 1, pager.Offset()-1)
			if err != nil {
				log.Printf("quarantine: the row before: %v", err)
			} else if len(before) > 0 {
				next = before[0].ID
			}
		}
	case wanted != "":
		sub, err := h.Store.GetHeldSubmission(wanted)
		switch {
		case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrSubmissionGone):
			gone = true
		case err != nil:
			h.Broke(w, fmt.Errorf("quarantine: get %s: %w", logline.ID(wanted), err))
			return
		default:
			of, err := h.Store.AddressRules([]string{sub.FormID})
			rulesErr = errors.Join(rulesErr, err)
			row := h.row(reasons, sub, names, of[sub.FormID])
			signalsFailed = signalsFailed || row.SignalsFailed
			selected = &row
		}
	}
	switch {
	case selected == nil:
		focus = ""
	case focus != "":
		focus = selected.ID
	}

	// The oldest of all, which is the last of the last page.
	var oldest string
	var oldestErr error
	if total > 0 {
		var last []store.Submission
		if last, oldestErr = h.Store.HeldSubmissions(access.AllForms(), 1, total-1); oldestErr != nil {
			log.Printf("quarantine: oldest: %v", oldestErr)
		} else if len(last) > 0 {
			oldest = Age(last[0].QuarantinedSince())
		}
	}

	retention, retentionKnown := h.Limits.HeldDays(h.RetentionDays)

	// An install's number is of 30 days. An organization's is of the days it keeps what is
	// held, and where those can't be read none is counted.
	recentDays := 30
	if h.Hosted {
		if recentDays = retention; !retentionKnown {
			recentDays = 0
		}
	}
	// On the screen dedicated to spam volume, a failed query rendering "0 held ·
	// 0% of traffic" reads as "the filter caught nothing".
	var heldRecent, trafficRecent int
	var sinceErr error
	if recentDays > 0 {
		if heldRecent, trafficRecent, sinceErr = h.Store.HeldSince(recentDays, access.AllForms()); sinceErr != nil {
			log.Printf("quarantine: held since: %v", sinceErr)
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
		HeldRecentUnknown: sinceErr != nil || recentDays == 0,
		RecentDays:        recentDays,
		Oldest:            oldest,
		RetentionDays:     retention,
		RetentionUnknown:  !retentionKnown,
		Threshold:         h.DefaultThreshold,
		Applied:           h.DefaultThreshold,
		Pager:             pager,
		Newest:            newest,
		Chosen:            wanted != "" && (selected != nil || gone) || focus != "",
		Next:              next,
		Focus:             focus,
		Back:              quarantinePath(h.Root) + at.Query("page") + "#held-list",
		Fragment:          fragment,
	}
	data.FocusElsewhere = focus != ""
	ids := make([]string, 0, len(rows)+1)
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	if selected != nil {
		ids = append(ids, selected.ID)
	}
	links, linksErr := h.Store.LinksAtWork(ids, h.Limits.Now())
	heldLinks, heldErr := false, error(nil)
	if total > 0 {
		heldLinks, heldErr = h.Store.HeldLinksAtWork(h.Limits.Now())
	}
	data.Links, data.HeldLinks = links, heldLinks
	data.Degraded = logged("quarantine: the fields of the forms", rulesErr) || data.Degraded
	data.Degraded = logged("quarantine: the links of the listed", linksErr) || data.Degraded
	data.Degraded = logged("quarantine: the links of the held", heldErr) || data.Degraded
	// The list has its notice over the panel that is read, which the focus may be on.
	if data.Released != nil {
		data.Released["Focus"] = !data.FocusElsewhere
	}
	// Per-row degradation is right for a single unreadable breakdown, but the
	// page still owes an aggregate signal — a queue where every Form column has
	// fallen back to a raw id is the "reads like a fresh install" shape.
	data.Degraded = data.Degraded || sinceErr != nil || oldestErr != nil || signalsFailed || namesFailed || !retentionKnown
	if selected != nil {
		data.Back = quarantinePath(h.Root) + at.Query("page") + "#held-" + selected.ID
		if selected.HeldThreshold != 0 {
			data.Applied = selected.HeldThreshold
		}
		if !selected.Notified || selected.ChatOwed {
			form, err := h.Store.GetForm(selected.FormID)
			if err != nil {
				log.Printf("quarantine: form of %s: %v", selected.ID, err)
				data.Degraded = true
			}
			email, chat := owes(h.Notifier, h.Webhook, form, selected.Submission)
			email = email && h.emailsPromised(owedEmail{form.EmailTo, selected.CreatedAt})
			selected.Sends = err == nil && (email || chat)
		}
		// The meter never reads as full at the threshold itself: a submission
		// that scraped in at exactly the threshold looks very different from
		// one that tripled it, and the operator is judging that difference.
		data.MeterMax = max(12, selected.SpamScore)
		data.MeterPercent = min(100, Percent(selected.SpamScore, data.MeterMax))
	}

	if selected != nil && selected.Hidden {
		box, whole := h.hiddenBox(r, selected.Submission)
		data.HiddenBox = box
		data.Degraded = data.Degraded || !whole
	}

	// The panel promises what "Not spam" does only while it is so.
	if selected != nil && !selected.Hidden {
		allowed := h.Limits.Allowance()
		returns, err := h.Store.GoesIn(selected.ID, allowed)
		if err != nil {
			log.Printf("quarantine: %v", err)
		}
		data.Degraded = data.Degraded || err != nil || allowed.Unread()
		data.Returns = returns
	}

	// app.js swaps just the panel when a row is clicked.
	if data.Fragment {
		h.send(w, "quarantine.html", "held-panel", http.StatusOK, data)
		return
	}
	h.Render(w, "quarantine.html", data)
}

// hiddenBox is what is said in place of a held message that can't be read, and whether all
// of it could be read. How long it is kept is from its own last day, not by the plan of now.
func (h *QuarantineHandler) hiddenBox(r *http.Request, sub store.Submission) (box map[string]any, whole bool) {
	since := sub.QuarantinedSince()
	tally, err := h.Store.Tally(plan.Month(since))
	whole = !logged("quarantine: held of a month", err)
	days := 0 // not known, for one without a last day of its own
	if !sub.HeldUntil.IsZero() {
		days = int(sub.HeldUntil.Sub(since).Round(24*time.Hour) / (24 * time.Hour))
	}
	a, err := h.asking(r)
	whole = !logged("quarantine: whom to ask", err) && whole
	return a.Hidden(since, tally.Held, days), whole
}

// row is a held message with its reasons, as reasons reads them for whoever asks.
func (h *QuarantineHandler) row(reasons func(id string) ([]store.SpamSignal, error), sub store.Submission, names map[string]string, rules fields.Rules) heldRow {
	signals, err := reasons(sub.ID)
	if err != nil {
		// Rendering a hold with no stated reason reads as "the filter is
		// arbitrary" — the exact impression this queue exists to prevent —
		// so an unreadable breakdown says so instead of showing nothing.
		log.Printf("quarantine: signals for %s: %v", sub.ID, err)
	}
	from := rules.Writer(sub.Data).Label()
	if sub.Hidden {
		from = hiddenSender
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
		Accepts:    rules,
		From:       from,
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
	forms, err := h.Store.ListForms(access.AllForms())
	if err != nil {
		log.Printf("quarantine: list forms: %v", err)
		return nil, true
	}
	return store.FormNames(forms), false
}
