package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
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
	// Start is the way to the form that is chosen.
	Start string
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
		Start:    chosenStart(r.PostFormValue("start")),
	}
	box, degraded := h.noEmailOr(r, noNoticeEmails, noticesAdded)
	data.MailBox, data.Degraded = box, data.Degraded || degraded
	return data
}

// The two ways to a form that a new one is chosen with.
const (
	startOwnHTML = "html"
	startReady   = "ready"
)

// chosenStart is the way that was chosen: one's own HTML where nothing or something unknown was.
func chosenStart(picked string) string {
	if picked == startReady {
		return startReady
	}
	return startOwnHTML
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
	}{{0, "As for every form"}, {9, "Lenient · 9"}, {6, "Balanced · 6"}, {4, "Strict · 4"}}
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

// rules are what a form is set up by (internal/setup). They are asked nothing of a plan: the pages
// show what it lacks by NotInPlan.
func (h *AdminHandler) rules() setup.Rules { return setup.Rules{Hosted: h.Hosted, Judge: h.Judge} }

// CreateForm handles POST to create a new form.
func (h *AdminHandler) CreateForm(w http.ResponseWriter, r *http.Request) {
	typed := typedForm(r)
	f, found := h.rules().Form(typed)
	if len(found) > 0 {
		h.newForm(w, r, typed, ofRules(found))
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
	section := connectSection
	if chosenStart(r.PostFormValue("start")) == startReady {
		section = readySection
	}
	http.Redirect(w, r, h.Root+"/admin/forms/"+f.ID+section, http.StatusFound)
}

// DeleteForm handles POST to delete a form and its submissions. Of a suspended organization it leads back
// to the list of them, as its forms are closed.
func (h *AdminHandler) DeleteForm(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if Unasked(r) {
		h.askDeleteForm(w, r, id)
		return
	}
	switch err := h.Limits.Delete(id, func() error { return h.Store.DeleteForm(id) }); {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		h.Broke(w, fmt.Errorf("delete form %s: %w", logline.ID(id), err))
	default:
		h.tell(w, "success", "Form deleted.")
		to := "forms"
		if suspendedName(r) != "" {
			to = suspendedForms
		}
		http.Redirect(w, r, h.Root+"/admin/"+to, http.StatusFound)
	}
}
