package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/screen"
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
}

// dashboardData holds the data passed to dashboard.html.
type dashboardData struct {
	PageData
	Cards       []formCard
	TotalForms  int
	TotalUnread figure
	TotalAll    figure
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

// mistake is what stops a form from being saved, and the field it is about.
type mistake struct{ Field, Text string }

// formNewData holds the data passed to form_new.html.
type formNewData struct {
	PageData
	Form    store.Form
	Formats []option
	Field   string
	Error   string
}

// At is the mistake to show at a field, or nothing.
func (d formNewData) At(field string) string { return mistake{d.Field, d.Error}.at(field) }

// formEditData holds the data passed to form_edit.html.
type formEditData struct {
	PageData
	Form       store.Form
	BaseURL    string
	Formats    []option
	Strictness []option
	Field      string
	Error      string
	// NotSaved says that the save itself failed.
	NotSaved string
}

// At is the mistake to show at a field, or nothing.
func (d formEditData) At(field string) string { return mistake{d.Field, d.Error}.at(field) }

func (m mistake) at(field string) string {
	if m.Field != field {
		return ""
	}
	return m.Text
}

// Dashboard renders the admin dashboard with form list and stats.
func (h *AdminHandler) Dashboard(w http.ResponseWriter, r *http.Request) {
	// The list counts nothing, so the forms can be shown when the counts can't.
	forms, err := h.Store.Forms(store.AllForms())
	if err != nil {
		h.broke(w, fmt.Errorf("dashboard: %w", err))
		return
	}

	data := dashboardData{
		PageData:   h.Shell(w, r, "Forms", "forms"),
		TotalForms: len(forms),
	}
	failed := func(what string, err error) bool {
		if err == nil {
			return false
		}
		log.Printf("dashboard: %s: %v", what, err)
		data.Degraded = true
		return true
	}

	total, err := h.Store.CountAllSubmissions(store.AllForms())
	data.TotalAll = figure(total)
	if failed("count submissions", err) {
		data.TotalAll = unknownFigure
	}

	// Counts and sparklines come from two grouped queries rather than a pair
	// per form: an instance with fifty forms would otherwise issue a hundred
	// queries to draw one page.
	stats, err := h.Store.PerFormStats(store.AllForms())
	statsRead := !failed("per-form stats", err)
	byForm := make(map[string]store.FormStats, len(stats))
	for _, st := range stats {
		byForm[st.FormID] = st
	}
	series, err := h.Store.SubmissionsPerFormPerDay(sparkDays)
	seriesRead := !failed("per-form series", err)

	for _, f := range forms {
		card := formCard{Form: f, Total: unknownFigure, Unread: unknownFigure, Held: unknownFigure}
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
	h.Render(w, "dashboard.html", data)
}

// NewFormPage renders the new form creation page.
func (h *AdminHandler) NewFormPage(w http.ResponseWriter, r *http.Request) {
	h.newForm(w, r, store.Form{}, mistake{})
}

// newForm renders the creation page with what was typed.
func (h *AdminHandler) newForm(w http.ResponseWriter, r *http.Request, f store.Form, wrong mistake) {
	h.Render(w, "form_new.html", formNewData{
		PageData: h.Shell(w, r, "New form", "forms"),
		Form:     f,
		Formats:  formats(f.WebhookFormat),
		Field:    wrong.Field,
		Error:    wrong.Text,
	})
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

// checkForm gives the form as it is stored, or why it can't be.
func checkForm(f store.Form) (store.Form, mistake) {
	if strings.TrimSpace(f.Name) == "" {
		return f, mistake{"name", "Form name is required."}
	}
	switch {
	case f.WebhookURL == "":
		f.WebhookFormat = ""
	case f.WebhookFormat != "generic" && f.WebhookFormat != "slack" && f.WebhookFormat != "discord":
		f.WebhookFormat = "generic"
	}
	// A stored redirect is also the allowlist for _redirect on this form, so a
	// typo here fails twice and silently: the redirect stops working, and every
	// _redirect that named that origin starts falling back with no visible
	// cause. Which origin the operator picks is their business; whether it can
	// be a destination at all is not.
	if !urlsafe.ConfiguredRedirect(f.Redirect) {
		return f, mistake{"redirect", "Redirect must be a full http(s) URL or a path starting with /."}
	}
	if f.WebhookURL != "" && !urlsafe.HTTPScheme(f.WebhookURL) {
		return f, mistake{"webhook_url", "Webhook URL must use http or https."}
	}
	return f, mistake{}
}

// CreateForm handles POST to create a new form.
func (h *AdminHandler) CreateForm(w http.ResponseWriter, r *http.Request) {
	typed := typedForm(r)
	f, wrong := checkForm(typed)
	if wrong.Text != "" {
		h.newForm(w, r, typed, wrong)
		return
	}
	f.ID = uuid.New().String()
	if err := h.Store.CreateForm(f); err != nil {
		h.broke(w, fmt.Errorf("create form: %w", err))
		return
	}
	http.Redirect(w, r, "/admin/forms/"+f.ID+"/edit", http.StatusFound)
}

// storedForm reads the form of the address, and answers when it can't.
func (h *AdminHandler) storedForm(w http.ResponseWriter, r *http.Request) (store.Form, bool) {
	f, err := h.Store.GetForm(chi.URLParam(r, "id"))
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		h.broke(w, fmt.Errorf("form settings: %w", err))
	default:
		return f, true
	}
	return store.Form{}, false
}

// EditFormPage renders the form edit page.
func (h *AdminHandler) EditFormPage(w http.ResponseWriter, r *http.Request) {
	if f, ok := h.storedForm(w, r); ok {
		h.Render(w, "form_edit.html", h.settings(w, r, f.Name, f))
	}
}

// settings is what a form's settings show: f in the fields, under its heading.
func (h *AdminHandler) settings(w http.ResponseWriter, r *http.Request, heading string, f store.Form) formEditData {
	return formEditData{
		PageData:   h.Shell(w, r, heading, "forms"),
		Form:       f,
		BaseURL:    h.BaseURL,
		Formats:    formats(f.WebhookFormat),
		Strictness: strictness(f.SpamThreshold),
	}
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

	f, wrong := checkForm(typed)
	if wrong.Text != "" {
		// The stored form is read for its name, and to say when it is gone.
		stored, ok := h.storedForm(w, r)
		if !ok {
			return
		}
		data := h.settings(w, r, stored.Name, typed)
		data.Field, data.Error = wrong.Field, wrong.Text
		h.Render(w, "form_edit.html", data)
		return
	}

	switch err := h.Store.UpdateForm(f); {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		// Nothing was stored, and what was typed stays on the page.
		log.Printf("edit form: update %s: %v", id, err)
		data := h.settings(w, r, f.Name, f)
		data.NotSaved = "Your changes were not saved. Try again."
		h.Render(w, "form_edit.html", data)
	default:
		flash.Set(w, h.SecretKey, "success", "Saved.")
		http.Redirect(w, r, "/admin/forms/"+id+"/edit", http.StatusFound)
	}
}

// DeleteForm handles POST to delete a form and its submissions.
func (h *AdminHandler) DeleteForm(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	switch err := h.Store.DeleteForm(id); {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		h.broke(w, fmt.Errorf("delete form %s: %w", id, err))
	default:
		http.Redirect(w, r, "/admin/forms", http.StatusFound)
	}
}

// TestWebhook handles POST to try a form's chat address. A browser, which asks
// for a page, is sent back to the settings with how it went; a script gets JSON.
func (h *AdminHandler) TestWebhook(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	page := strings.Contains(r.Header.Get("Accept"), "text/html")
	answer := func(status int, reason string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		body := map[string]any{"success": reason == ""}
		if reason != "" {
			body["error"] = reason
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
		answer(http.StatusNotFound, "form not found")
		return
	case err != nil && page:
		h.broke(w, fmt.Errorf("test webhook: %w", err))
		return
	case err != nil:
		log.Printf("test webhook: get form %s: %v", id, err)
		answer(http.StatusInternalServerError, "internal error")
		return
	}

	reason := h.tryWebhook(form)
	if !page {
		answer(http.StatusOK, reason)
		return
	}
	if reason == "" {
		flash.Set(w, h.SecretKey, "success", "Delivered.")
	} else {
		flash.Set(w, h.SecretKey, "error", "Failed: "+reason)
	}
	http.Redirect(w, r, "/admin/forms/"+form.ID+"/edit", http.StatusSeeOther)
}

// tryWebhook sends a test message to a form's chat address, and says why it did
// not arrive, or nothing when it did.
func (h *AdminHandler) tryWebhook(form store.Form) string {
	if form.WebhookURL == "" {
		return "No webhook configured"
	}
	if h.Webhook == nil {
		return "webhook sender not configured"
	}
	err := h.Webhook.Send(form, store.Submission{
		ID:     "test",
		FormID: form.ID,
		Data: map[string]string{
			"name":    "Test User",
			"email":   "test@example.com",
			"message": "This is a test from Formward",
		},
		IP: "127.0.0.1",
	})
	if err != nil {
		return err.Error()
	}
	return ""
}
