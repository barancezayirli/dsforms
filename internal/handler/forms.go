package handler

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// dashboardData holds the data passed to dashboard.html.
// formCard is one tile in the forms grid: the form itself, its counts, and the
// 30-day sparkline drawn on it.
type formCard struct {
	store.Form
	Total  int
	Unread int
	Held   int
	Spark  Spark
}

type dashboardData struct {
	PageData
	Cards       []formCard
	TotalForms  int
	TotalUnread int
	TotalAll    int
}

// formNewData holds the data passed to form_new.html.
type formNewData struct {
	PageData
	Form  store.Form
	Error string
}

// formEditData holds the data passed to form_edit.html.
type formEditData struct {
	PageData
	Form    store.Form
	BaseURL string
	Error   string
}

// Dashboard renders the admin dashboard with form list and stats.
func (h *AdminHandler) Dashboard(w http.ResponseWriter, r *http.Request) {

	forms, err := h.Store.ListForms(store.AllForms())
	if err != nil {
		log.Printf("dashboard: list forms error: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	totalAll, err := h.Store.CountAllSubmissions(store.AllForms())
	if err != nil {
		log.Printf("dashboard: count submissions error: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// Counts and sparklines come from two grouped queries rather than a pair
	// per form: an instance with fifty forms would otherwise issue a hundred
	// queries to draw one page.
	stats, err := h.Store.PerFormStats(store.AllForms())
	degraded := err != nil
	if err != nil {
		log.Printf("dashboard: per-form stats: %v", err)
	}
	byForm := make(map[string]store.FormStats, len(stats))
	for _, st := range stats {
		byForm[st.FormID] = st
	}
	series, err := h.Store.SubmissionsPerFormPerDay(sparkDays)
	if err != nil {
		log.Printf("dashboard: per-form series: %v", err)
		degraded = true
	}

	totalUnread := 0
	cards := make([]formCard, 0, len(forms))
	for _, f := range forms {
		totalUnread += f.UnreadCount
		st := byForm[f.ID]
		cards = append(cards, formCard{
			Form:   f.Form,
			Total:  st.Received,
			Unread: f.UnreadCount,
			Held:   st.Held,
			Spark:  Sparkline(series[f.ID], sparkWidth, formSparkHeight, 3),
		})
	}

	data := dashboardData{
		PageData:    h.Shell(w, r, "Forms", "forms"),
		Cards:       cards,
		TotalForms:  len(forms),
		TotalUnread: totalUnread,
		TotalAll:    totalAll,
	}
	// Without this the cards read Total 0 / Held 0 while the header above them
	// reports a real submission count from a query that succeeded — a page
	// contradicting itself and flagging nothing.
	data.Degraded = data.Degraded || degraded
	h.Render(w, "dashboard.html", data)
}

// NewFormPage renders the new form creation page.
func (h *AdminHandler) NewFormPage(w http.ResponseWriter, r *http.Request) {

	data := formNewData{
		PageData: h.Shell(w, r, "New Form", "forms"),
	}

	if err := h.Templates["form_new.html"].ExecuteTemplate(w, "base", data); err != nil {
		log.Printf("form_new template error: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// CreateForm handles POST to create a new form.
func (h *AdminHandler) CreateForm(w http.ResponseWriter, r *http.Request) {

	name := r.FormValue("name")
	emailTo := r.FormValue("email_to")
	redirect := r.FormValue("redirect")
	webhookURL := r.FormValue("webhook_url")
	webhookFormat := r.FormValue("webhook_format")

	if name == "" {
		data := formNewData{
			PageData: h.Shell(w, r, "New Form", "forms"),
			Form: store.Form{
				Name:          name,
				EmailTo:       emailTo,
				Redirect:      redirect,
				WebhookURL:    webhookURL,
				WebhookFormat: webhookFormat,
			},
			Error: "Form name is required.",
		}
		if err := h.Templates["form_new.html"].ExecuteTemplate(w, "base", data); err != nil {
			log.Printf("form_new template error: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}

	if webhookURL != "" {
		switch webhookFormat {
		case "generic", "slack", "discord":
		default:
			webhookFormat = "generic"
		}
	} else {
		webhookFormat = ""
	}

	// A stored redirect is also the allowlist for _redirect on this form, so a
	// typo here fails twice and silently: the redirect stops working, and every
	// _redirect that named that origin starts falling back with no visible
	// cause. Which origin the operator picks is their business; whether it can
	// be a destination at all is not.
	if !urlsafe.ConfiguredRedirect(redirect) {
		data := formNewData{
			PageData: h.Shell(w, r, "New Form", "forms"),
			Form: store.Form{
				Name: name, EmailTo: emailTo, Redirect: redirect,
				WebhookURL: webhookURL, WebhookFormat: webhookFormat,
			},
			Error: "Redirect must be a full http(s) URL or a path starting with /.",
		}
		if err := h.Templates["form_new.html"].ExecuteTemplate(w, "base", data); err != nil {
			log.Printf("form_new template error: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}

	if webhookURL != "" && !urlsafe.HTTPScheme(webhookURL) {
		data := formNewData{
			PageData: h.Shell(w, r, "New Form", "forms"),
			Form: store.Form{
				Name: name, EmailTo: emailTo, Redirect: redirect,
				WebhookURL: webhookURL, WebhookFormat: webhookFormat,
			},
			Error: "Webhook URL must use http or https.",
		}
		if err := h.Templates["form_new.html"].ExecuteTemplate(w, "base", data); err != nil {
			log.Printf("form_new template error: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}

	f := store.Form{
		ID:            uuid.New().String(),
		Name:          name,
		EmailTo:       emailTo,
		Redirect:      redirect,
		WebhookURL:    webhookURL,
		WebhookFormat: webhookFormat,
	}
	if err := h.Store.CreateForm(f); err != nil {
		log.Printf("create form error: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/forms/"+f.ID+"/edit", http.StatusFound)
}

// EditFormPage renders the form edit page.
func (h *AdminHandler) EditFormPage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	f, err := h.Store.GetForm(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "form not found", http.StatusNotFound)
			return
		}
		log.Printf("edit form page: get form %s error: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	data := formEditData{
		PageData: h.Shell(w, r, "Edit Form", "forms"),
		Form:     f,
		BaseURL:  h.BaseURL,
	}

	if err := h.Templates["form_edit.html"].ExecuteTemplate(w, "base", data); err != nil {
		log.Printf("form_edit template error: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// renderFormEditError re-renders the edit page with the operator's submitted
// values and a reason.
//
// It exists because this block was already written twice — fetch the form,
// overlay what was posted, render with a message — and a redirect check makes
// three. The overlay matters: re-reading the stored form alone would show the
// operator their old values beside a complaint about the new ones.
func (h *AdminHandler) renderFormEditError(w http.ResponseWriter, r *http.Request, id, name, emailTo, redirect, webhookURL, webhookFormat, msg string) {
	f, err := h.Store.GetForm(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "form not found", http.StatusNotFound)
			return
		}
		log.Printf("edit form: get form %s error: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	f.Name = name
	f.EmailTo = emailTo
	f.Redirect = redirect
	f.WebhookURL = webhookURL
	f.WebhookFormat = webhookFormat

	data := formEditData{
		PageData: h.Shell(w, r, "Edit Form", "forms"),
		Form:     f,
		BaseURL:  h.BaseURL,
		Error:    msg,
	}
	if err := h.Templates["form_edit.html"].ExecuteTemplate(w, "base", data); err != nil {
		log.Printf("form_edit template error: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// EditForm handles POST to update a form.
func (h *AdminHandler) EditForm(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	name := r.FormValue("name")
	emailTo := r.FormValue("email_to")
	redirect := r.FormValue("redirect")
	webhookURL := r.FormValue("webhook_url")
	webhookFormat := r.FormValue("webhook_format")
	// 0 means "inherit the instance default", which is also what an unparseable
	// or out-of-range value falls back to — never a literal threshold of zero,
	// which would hold every submission the form ever received.
	spamThreshold := 0
	if v, err := strconv.Atoi(r.FormValue("spam_threshold")); err == nil && v >= screen.MinThreshold && v <= screen.MaxThreshold {
		spamThreshold = v
	}

	if name == "" {
		f, err := h.Store.GetForm(id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				http.Error(w, "form not found", http.StatusNotFound)
				return
			}
			log.Printf("edit form: get form %s error: %v", id, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		f.Name = name
		f.EmailTo = emailTo
		f.Redirect = redirect
		f.WebhookURL = webhookURL
		f.WebhookFormat = webhookFormat

		data := formEditData{
			PageData: h.Shell(w, r, "Edit Form", "forms"),
			Form:     f,
			BaseURL:  h.BaseURL,
			Error:    "Form name is required.",
		}
		if err := h.Templates["form_edit.html"].ExecuteTemplate(w, "base", data); err != nil {
			log.Printf("form_edit template error: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}

	if webhookURL != "" {
		switch webhookFormat {
		case "generic", "slack", "discord":
		default:
			webhookFormat = "generic"
		}
	} else {
		webhookFormat = ""
	}

	if !urlsafe.ConfiguredRedirect(redirect) {
		h.renderFormEditError(w, r, id, name, emailTo, redirect, webhookURL, webhookFormat,
			"Redirect must be a full http(s) URL or a path starting with /.")
		return
	}

	if webhookURL != "" && !urlsafe.HTTPScheme(webhookURL) {
		h.renderFormEditError(w, r, id, name, emailTo, redirect, webhookURL, webhookFormat,
			"Webhook URL must use http or https.")
		return
	}

	f := store.Form{
		ID:            id,
		Name:          name,
		SpamThreshold: spamThreshold,
		EmailTo:       emailTo,
		Redirect:      redirect,
		WebhookURL:    webhookURL,
		WebhookFormat: webhookFormat,
	}

	if err := h.Store.UpdateForm(f); err != nil {
		log.Printf("edit form: update %s error: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/forms/"+id+"/edit", http.StatusFound)
}

// DeleteForm handles POST to delete a form and its submissions.
func (h *AdminHandler) DeleteForm(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	if err := h.Store.DeleteForm(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "form not found", http.StatusNotFound)
			return
		}
		log.Printf("delete form: %s error: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/forms", http.StatusFound)
}

// TestWebhook handles POST to test a form's webhook configuration.
func (h *AdminHandler) TestWebhook(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	w.Header().Set("Content-Type", "application/json")

	form, err := h.Store.GetForm(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false,
				"error":   "form not found",
			})
			return
		}
		log.Printf("test webhook: get form %s error: %v", id, err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "internal error",
		})
		return
	}

	if form.WebhookURL == "" {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "No webhook configured",
		})
		return
	}

	testSub := store.Submission{
		ID:     "test",
		FormID: form.ID,
		Data: map[string]string{
			"name":    "Test User",
			"email":   "test@example.com",
			"message": "This is a test from Formward",
		},
		IP: "127.0.0.1",
	}

	if h.Webhook == nil {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "webhook sender not configured",
		})
		return
	}

	if err := h.Webhook.Send(form, testSub); err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   err.Error(),
		})
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
	})
}
