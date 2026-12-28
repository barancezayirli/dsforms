package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// formCard is one tile in the forms grid: the form itself, its counts, and the
// 30-day sparkline drawn on it.
type formCard struct {
	store.Form
	Total  figure
	Unread figure
	Held   figure
	Spark  Spark
	// Waiting is how many of the form's wait for room.
	Waiting int
}

// dashboardData holds the data passed to dashboard.html.
type dashboardData struct {
	PageData
	Cards       []formCard
	TotalForms  int
	TotalUnread figure
	TotalAll    figure
	Box         map[string]any // the plan has no room for another form
	Waits       map[string]any // what waits, of the whole organization
	Addresses   Addresses
}

// Line is what stands beside the title of the forms.
func (d dashboardData) Line() string {
	all := plural(int(d.TotalAll), "submission")
	if d.TotalAll == unknownFigure {
		all = dash + " submissions"
	}
	return plural(d.TotalForms, "form") + " · " + all
}

// UnreadLine is the end of that line, when something is unread or may be.
func (d dashboardData) UnreadLine() string {
	if d.TotalUnread == 0 {
		return ""
	}
	return d.TotalUnread.String() + " unread"
}

// option is one choice of a form's settings.
type option struct {
	Value, Label string
	Picked       bool
}

// formNewData holds the data passed to form_new.html.
type formNewData struct {
	PageData
	mistakes
	Form    store.Form
	Formats []option
	Box     map[string]any // the plan has no room for it
	MailBox map[string]any // the plan has no emails of messages
	// NoFields says that there is nothing to fill in.
	NoFields bool
}

// NameFocus says whether the focus starts on the name: on a new page, and when
// the name is the first mistake.
func (d formNewData) NameFocus() bool { return d.FirstOrNone("name") }

// aBrowserTakes is what a field of the type "email" lets through (the HTML standard, "valid
// email address"). With anything else in it a browser sends no form.
var aBrowserTakes = regexp.MustCompile("^[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$")

// addressType is the type of the field of the notify address: a text field for a stored value
// that is no address, or that a browser's own check stops, which would let nobody save the form.
func addressType(stored string, install bool) string {
	to := sender.TrimBlank(stored)
	if to == "" {
		return "email"
	}
	if _, err := sender.OneAddress(to, install); err != nil || !aBrowserTakes.MatchString(to) {
		return "text"
	}
	return "email"
}

// formEditData holds the data passed to form_edit.html.
type formEditData struct {
	PageData
	mistakes
	// Form is what the fields show.
	Form store.Form
	// Saved is the form as it is stored, when the fields show something else:
	// after a mistake, or a save that failed.
	Saved *store.Form
	// AddressType is that of the field of the notify address.
	AddressType string
	BaseURL     string
	Formats     []option
	Strictness  []option
	unsaved
	// Count is how many submissions the form has, held ones too, and Waiting how many
	// more wait for room in the plan.
	Count     figure
	Waiting   int
	Addresses Addresses
	// MailBox says that the plan has no emails of messages, nil where it has them.
	MailBox map[string]any
	// AsksYes says that the address gets none yet, nil where nothing is to be said.
	AsksYes map[string]any
}

// Kept is the form as stored. The heading, the address and the code to copy
// come from it, never from what was typed and not saved.
func (d formEditData) Kept() store.Form {
	if d.Saved != nil {
		return *d.Saved
	}
	return d.Form
}

// Address is the line that says where the form posts to.
func (d formEditData) Address() string { return "POST " + d.BaseURL + "/f/" + d.Kept().ID }

// CanTest says whether "Test webhook" is offered: it tries the saved address, so
// only while the page shows that one.
func (d formEditData) CanTest() bool { return d.Saved == nil && d.Form.WebhookURL != "" }

// DeleteTitle heads the question before the form is deleted.
func (d formEditData) DeleteTitle() string { return deleteTitle(d.Kept().Name, "form") }

// DeleteQuestion says what goes with the form.
func (d formEditData) DeleteQuestion() string {
	// An address that is not this form's goes on, for somebody else.
	last, stops := "The address stops working. This cannot be undone.", " and the address stops working. This cannot be undone."
	if !d.Addresses.Has(d.Kept().ID) {
		last, stops = "This cannot be undone.", " and this cannot be undone."
	}
	if d.Waiting > 0 && d.Count != unknownFigure {
		return d.goesWithWaiting() + ". " + last
	}
	return whatGoes(d.Count, last, "Its submissions go with it,"+stops,
		"Its 1 submission goes with it,"+stops, "Its %s submissions go with it,"+stops)
}

// goesWithWaiting names what is read and what waits, which both go with the form.
func (d formEditData) goesWithWaiting() string {
	waits := " that wait"
	if d.Waiting == 1 {
		waits = " that waits"
	}
	if d.Count == 0 {
		goes := " go with it"
		if d.Waiting == 1 {
			goes = " goes with it"
		}
		return "Its " + Counted(d.Waiting, "submission", "submissions") + waits + goes
	}
	return "Its " + Counted(int(d.Count), "submission", "submissions") + ", and " + sender.Count(d.Waiting) + waits + ", go with it"
}

// The question before something with a name is deleted, and what goes with it.

// whatGoes picks the sentence about what a delete takes with it, by how many
// there are: none, a number that is unknown, one, or many, where %s is the number.
func whatGoes(n figure, none, unknown, one, many string) string {
	switch n {
	case 0:
		return none
	case unknownFigure:
		return unknown
	case 1:
		return one
	}
	return strings.Replace(many, "%s", n.String(), 1)
}

// Dashboard renders the admin dashboard with form list and stats.
func (h *AdminHandler) Dashboard(w http.ResponseWriter, r *http.Request) {
	// The list counts nothing, so the forms can be shown when the counts can't.
	forms, err := h.Store.Forms(access.AllForms())
	if err != nil {
		h.Broke(w, fmt.Errorf("dashboard: %w", err))
		return
	}

	data := dashboardData{
		PageData:   h.Shell(w, r, "Forms", "forms"),
		TotalForms: len(forms),
		Addresses:  h.addresses(),
	}
	failed := func(what string, err error) bool {
		if err == nil {
			return false
		}
		log.Printf("dashboard: %s: %v", what, err)
		data.Degraded = true
		return true
	}

	total, err := h.Store.CountAllSubmissions(access.AllForms())
	data.TotalAll = figure(total)
	if failed("count submissions", err) {
		data.TotalAll = unknownFigure
	}

	// Counts and sparklines come from two grouped queries rather than a pair
	// per form: an instance with fifty forms would otherwise issue a hundred
	// queries to draw one page.
	stats, err := h.Store.PerFormStats(access.AllForms())
	statsRead := !failed("per-form stats", err)
	byForm := make(map[string]store.FormStats, len(stats))
	for _, st := range stats {
		byForm[st.FormID] = st
	}
	series, err := h.Store.SubmissionsPerFormPerDay(sparkDays)
	seriesRead := !failed("per-form series", err)

	for _, f := range forms {
		card := formCard{Form: h.shown(r, f), Total: unknownFigure, Unread: unknownFigure, Held: unknownFigure}
		if statsRead {
			st := byForm[f.ID]
			card.Total, card.Unread, card.Held = figure(st.Received), figure(st.Unread), figure(st.Held)
			data.TotalUnread += figure(st.Unread)
		}
		if seriesRead {
			card.Spark = Sparkline(series[f.ID], sparkWidth, formSparkHeight, 3)
		}
		data.Cards = append(data.Cards, card)
	}
	if !statsRead {
		data.TotalUnread = unknownFigure
	}
	data.Box, data.Degraded = h.noRoomForForm(r, data.Degraded)
	days, err := h.whatWaits(h.Store.Waiting, access.AllForms())
	failed("waiting", err)
	for i := range data.Cards {
		for _, day := range waitingFor(days, data.Cards[i].ID, "") {
			data.Cards[i].Waiting += day.Count
		}
	}
	waits, whole := h.waits(r, h.Store.Tally, days, nil)
	data.Waits, data.Degraded = waits, data.Degraded || !whole
	h.Render(w, "dashboard.html", data)
}

// NewFormPage renders the new form creation page.
func (h *AdminHandler) NewFormPage(w http.ResponseWriter, r *http.Request) {
	data := h.formNew(w, r, store.Form{}, nil)
	// Where no form fits there is nothing to fill in: the box stands alone.
	data.Box, data.Degraded = h.noRoomForForm(r, data.Degraded)
	data.NoFields = data.Box != nil
	h.Render(w, "form_new.html", data)
}

// noRoomForForm is the box that stands in place of the ways to a new form, or nil: where
// there is room, for whoever may make none, and where the plan can't be read, which makes the
// page degraded. Make asks again at the press.
func (h *AdminHandler) noRoomForForm(r *http.Request, degraded bool) (map[string]any, bool) {
	if !h.Can(r, roles.Forms) {
		return nil, degraded
	}
	box, err := h.noRoom(r, plan.Forms)
	return box, logged("forms: the plan", err) || degraded
}

// newForm renders the creation page with what was typed.
func (h *AdminHandler) newForm(w http.ResponseWriter, r *http.Request, f store.Form, wrong mistakes) {
	h.Render(w, "form_new.html", h.formNew(w, r, f, wrong))
}

func (h *AdminHandler) formNew(w http.ResponseWriter, r *http.Request, f store.Form, wrong mistakes) formNewData {
	data := formNewData{
		PageData: h.Shell(w, r, "New form", "forms"),
		Form:     f,
		Formats:  formats(f.WebhookFormat),
		mistakes: wrong,
	}
	box, degraded := h.noEmailOr(r, noNoticeEmails, noticesAdded)
	data.MailBox, data.Degraded = box, data.Degraded || degraded
	return data
}

// webhookFormats are the formats of a chat address, as the settings name them.
var webhookFormats = []option{
	{Value: "", Label: "None"},
	{Value: "generic", Label: "Generic JSON"},
	{Value: "slack", Label: "Slack"},
	{Value: "discord", Label: "Discord"},
}

func formats(picked string) []option {
	out := slices.Clone(webhookFormats)
	for i := range out {
		out[i].Picked = out[i].Value == picked
	}
	return out
}

// strictness are the choices of a form's spam threshold. A form with one of its
// own gets one choice more, so that saving keeps it.
func strictness(picked int) []option {
	levels := []struct {
		score int
		label string
	}{{0, "Instance default"}, {9, "Lenient · 9"}, {6, "Balanced · 6"}, {4, "Strict · 4"}}
	var out []option
	known := false
	for _, l := range levels {
		known = known || l.score == picked
		out = append(out, option{Value: itoa(l.score), Label: l.label, Picked: l.score == picked})
	}
	if !known {
		out = append(out, option{Value: itoa(picked), Label: "Custom · " + itoa(picked), Picked: true})
	}
	return out
}

// typedForm is the form as a person filled it in.
func typedForm(r *http.Request) store.Form {
	return store.Form{
		Name:          r.FormValue("name"),
		EmailTo:       r.FormValue("email_to"),
		Redirect:      r.FormValue("redirect"),
		WebhookURL:    r.FormValue("webhook_url"),
		WebhookFormat: r.FormValue("webhook_format"),
	}
}

// checkAddress gives a notify address as it is stored, and whether what was typed names none
// that an email can go to. old reads the stored one, and is nil for a new form: a value that
// comes back unchanged stays exactly as it is, whatever it is. A field cuts the blanks off.
func checkAddress(typed string, install bool, old func() (string, error)) (to string, wrong bool, err error) {
	var refused error
	if !sender.Blank(typed) {
		to, refused = sender.OneAddress(typed, install)
	}
	if refused == nil && to == typed {
		return to, false, nil
	}
	if old != nil {
		was, err := old()
		if err != nil {
			return typed, false, err
		}
		if sender.TrimBlank(was) == sender.TrimBlank(typed) {
			return was, false, nil
		}
	}
	if refused != nil {
		return typed, true, nil
	}
	return to, false, nil
}

// checkForm gives the form as it is stored, and everything that stops it from being saved.
// install and old are those of checkAddress, whose error leaves the address unjudged.
func checkForm(f store.Form, install bool, old func() (string, error)) (store.Form, mistakes, error) {
	var wrong mistakes
	if sender.Blank(f.Name) {
		wrong = append(wrong, mistake{"name", "Form name is required."})
	}
	to, none, err := checkAddress(f.EmailTo, install, old)
	f.EmailTo = to
	if none {
		// Several were typed where there is a list of them, or more than one "@".
		says := string(fields.NotEmail)
		if strings.Count(f.EmailTo, "@") > 1 || strings.ContainsAny(f.EmailTo, ",;") {
			says = "Type one email address."
		}
		wrong = append(wrong, mistake{"email_to", says})
	}
	// A stored redirect is also the allowlist for _redirect on this form, so a
	// typo here fails twice and silently: the redirect stops working, and every
	// _redirect that named that origin starts falling back with no visible
	// cause. Which origin the operator picks is their business; whether it can
	// be a destination at all is not.
	if !urlsafe.ConfiguredRedirect(f.Redirect) {
		wrong = append(wrong, mistake{"redirect", "Redirect must be a full http(s) URL or a path starting with /."})
	}
	if f.WebhookURL != "" && !urlsafe.HTTPScheme(f.WebhookURL) {
		wrong = append(wrong, mistake{"webhook_url", "Webhook URL must use http or https."})
	}
	switch {
	case f.WebhookURL == "":
		f.WebhookFormat = ""
	case f.WebhookFormat != "generic" && f.WebhookFormat != "slack" && f.WebhookFormat != "discord":
		f.WebhookFormat = "generic"
	}
	return f, wrong, err
}

// CreateForm handles POST to create a new form.
func (h *AdminHandler) CreateForm(w http.ResponseWriter, r *http.Request) {
	typed := typedForm(r)
	f, wrong, _ := checkForm(typed, !h.Hosted, nil) // nothing is read for a new one
	if len(wrong) > 0 {
		h.newForm(w, r, typed, wrong)
		return
	}
	f.ID = uuid.New().String()
	var full *plan.FullError
	switch err := h.Limits.Make(false, f.ID, func() error { return h.Store.CreateForm(f) }); {
	case errors.As(err, &full):
		// What was typed stays on the page.
		data := h.formNew(w, r, typed, nil)
		a, err := h.asking(r)
		data.Degraded = logged("create form: whom to ask", err) || data.Degraded
		data.Box = a.Reached(full.Room)
		h.Render(w, "form_new.html", data)
		return
	case err != nil:
		h.Broke(w, fmt.Errorf("create form: %w", err))
		return
	}
	h.tellSaved(w, r, "Form created.", f.EmailTo)
	http.Redirect(w, r, h.Root+"/admin/forms/"+f.ID+"/edit", http.StatusFound)
}

// EditFormPage renders the form edit page.
func (h *AdminHandler) EditFormPage(w http.ResponseWriter, r *http.Request) {
	if f, ok := h.readForm(w, r, chi.URLParam(r, "id")); ok {
		h.Render(w, "form_edit.html", h.settings(w, r, f, nil))
	}
}

// settings is what a form's settings show: typed in the fields, under the
// heading and beside the code of saved. A nil saved means they are the same.
func (h *AdminHandler) settings(w http.ResponseWriter, r *http.Request, typed store.Form, saved *store.Form) formEditData {
	data := formEditData{
		Form:       typed,
		Saved:      saved,
		BaseURL:    h.BaseURL,
		Formats:    formats(typed.WebhookFormat),
		Strictness: strictness(typed.SpamThreshold),
		Count:      unknownFigure,
	}
	if h.Hosted {
		// Nobody there can change it, so it is named by the number in force.
		data.Strictness[0].Label = "Default · " + itoa(screen.ClampThreshold(h.DefaultThreshold))
	}
	data.AddressType = addressType(data.Kept().EmailTo, !h.Hosted)
	title := data.Kept().Name
	if title == "" {
		title = "Form settings"
	}
	data.PageData = h.Shell(w, r, title, "forms")
	box, degraded := h.noEmailOr(r, noNoticeEmails, noticesAdded)
	data.MailBox, data.Degraded = box, data.Degraded || degraded
	if box == nil {
		data.AsksYes, degraded = h.yesBox(typed.ID, data.Kept().EmailTo)
		data.Degraded = data.Degraded || degraded
	}
	data.Addresses = h.addresses()
	stats, err := h.Store.PerFormStats(access.OnlyForms([]string{typed.ID}))
	switch {
	case err != nil:
		log.Printf("form settings: count %s: %v", typed.ID, err)
		data.Degraded = true
	case len(stats) == 1:
		data.Count = figure(stats[0].Received + stats[0].Held)
	}
	days, err := h.Store.Waiting(access.OnlyForms([]string{typed.ID}))
	if err != nil {
		// No number stands there without those that wait.
		log.Printf("form settings: waiting for %s: %v", typed.ID, err)
		data.Count, data.Degraded = unknownFigure, true
	}
	data.Waiting = waitingOf(days, typed.ID, "")
	return data
}

// refuse answers a save of a form that was refused or failed.
func (h *AdminHandler) refuse(w http.ResponseWriter, r *http.Request, typed store.Form, wrong mistakes, failed string) {
	refused(&h.Base, w, r, "form_edit.html", failed,
		func() (store.Form, error) { return h.Store.GetForm(typed.ID) }, store.Form{ID: typed.ID},
		func(saved store.Form, not unsaved) any {
			data := h.settings(w, r, typed, &saved)
			data.mistakes, data.unsaved = wrong, not
			data.Degraded = data.Degraded || not.Unread
			return data
		})
}

// EditForm handles POST to update a form.
func (h *AdminHandler) EditForm(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	typed := typedForm(r)
	typed.ID = id
	// 0 means "inherit the instance default", which is also what an unparseable
	// or out-of-range value falls back to — never a literal threshold of zero,
	// which would hold every submission the form ever received.
	if v, err := strconv.Atoi(r.FormValue("spam_threshold")); err == nil && v >= screen.MinThreshold && v <= screen.MaxThreshold {
		typed.SpamThreshold = v
	}

	f, wrong, err := checkForm(typed, !h.Hosted, func() (string, error) {
		saved, err := h.Store.GetForm(id)
		return saved.EmailTo, err
	})
	switch {
	case len(wrong) > 0:
		h.refuse(w, r, typed, wrong, "")
		return
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
		return
	case err != nil:
		// Whether the address was changed is not known, so nobody is told that it is wrong.
		log.Printf("edit form: the address of %s: %v", logline.ID(id), err)
		h.refuse(w, r, typed, nil, notSaved)
		return
	}

	switch err := h.Store.UpdateForm(f); {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		// Nothing was stored, and what was typed stays on the page.
		log.Printf("edit form: update %s: %v", logline.ID(id), err)
		h.refuse(w, r, typed, nil, notSaved)
	default:
		h.tellSaved(w, r, "Saved.", f.EmailTo)
		http.Redirect(w, r, h.Root+"/admin/forms/"+id+"/edit", http.StatusFound)
	}
}

// DeleteForm handles POST to delete a form and its submissions.
func (h *AdminHandler) DeleteForm(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	switch err := h.Limits.Delete(id, func() error { return h.Store.DeleteForm(id) }); {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		h.Broke(w, fmt.Errorf("delete form %s: %w", logline.ID(id), err))
	default:
		h.tell(w, "success", "Form deleted.")
		http.Redirect(w, r, h.Root+"/admin/forms", http.StatusFound)
	}
}

// TestWebhook handles POST to try a form's chat address. A browser, which asks
// for a page, is sent back to the settings with how it went; a script gets JSON.
func (h *AdminHandler) TestWebhook(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	page := strings.Contains(r.Header.Get("Accept"), "text/html")
	answer := func(status int, ok bool, message string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		body := map[string]any{"success": ok, "message": message}
		if !ok {
			body = map[string]any{"success": false, "error": message}
		}
		if err := json.NewEncoder(w).Encode(body); err != nil {
			log.Printf("test webhook: answer: %v", err) // the browser has gone
		}
	}

	form, err := h.Store.GetForm(id)
	switch {
	case errors.Is(err, store.ErrNotFound) && page:
		h.NotFound(w, r)
		return
	case errors.Is(err, store.ErrNotFound):
		answer(http.StatusNotFound, false, "form not found")
		return
	case err != nil && page:
		h.Broke(w, fmt.Errorf("test webhook: %w", err))
		return
	case err != nil:
		log.Printf("test webhook: get form %s: %v", logline.ID(id), err)
		if dbconn.Busy(err) {
			w.Header().Set("Retry-After", auth.RetryAfter)
			answer(http.StatusServiceUnavailable, false, "busy, try again")
			return
		}
		answer(http.StatusInternalServerError, false, "internal error")
		return
	}

	if h.MayTest != nil {
		if refusal := h.MayTest(); refusal != "" {
			if page {
				h.tell(w, "error", refusal)
				http.Redirect(w, r, h.Root+"/admin/forms/"+form.ID+"/edit", http.StatusSeeOther)
				return
			}
			answer(http.StatusTooManyRequests, false, refusal)
			return
		}
	}

	reason, sentOn := h.tryWebhook(form)
	ok := reason == ""
	message := "Failed: " + reason
	switch {
	case ok && sentOn:
		message = "Delivered. The address answered by sending us on, so check that the message arrived."
	case ok:
		message = "Delivered."
	}
	if !page {
		if !ok {
			message = reason
		}
		answer(http.StatusOK, ok, message)
		return
	}
	kind := "success"
	if !ok {
		kind = "error"
	}
	h.tell(w, kind, message)
	http.Redirect(w, r, h.Root+"/admin/forms/"+form.ID+"/edit", http.StatusSeeOther)
}

// trier is a sender that also says when a delivery is uncertain.
type trier interface {
	Try(form store.Form, sub store.Submission) (sentOn bool, err error)
}

// tryWebhook sends a test message to a form's chat address. It says why it did
// not arrive, or nothing when it did, and whether the address sent us on.
func (h *AdminHandler) tryWebhook(form store.Form) (reason string, sentOn bool) {
	if form.WebhookURL == "" {
		return "No webhook configured", false
	}
	if h.Webhook == nil {
		return "webhook sender not configured", false
	}
	sub := store.Submission{
		ID:        "test",
		FormID:    form.ID,
		CreatedAt: time.Now().UTC(),
		Data: map[string]string{
			"name":    "Test User",
			"email":   "test@example.com",
			"message": "This is a test from Formward",
		},
		IP: "127.0.0.1",
	}
	var err error
	if t, ok := h.Webhook.(trier); ok {
		sentOn, err = t.Try(form, sub)
	} else {
		err = h.Webhook.Send(form, sub)
	}
	if err != nil {
		return err.Error(), false
	}
	return "", sentOn
}
