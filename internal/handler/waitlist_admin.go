package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// BroadcastNotifier lets the handler wake the broadcast worker. Implemented by
// *broadcaster.Worker.
type BroadcastNotifier interface {
	Notify()
}

// WaitlistStore is what the waitlist admin needs from storage.
//
// Disjoint from the forms and quarantine side entirely — no method here appears
// on any other admin handler's surface, and its only overlap anywhere is
// GetWaitlist, shared with the public WaitlistSubmitStore.
//
// Stated as an observation, not a guarantee: nothing stops a future AdminStore
// from gaining ListWaitlists, and no test asserts the disjointness.
type WaitlistStore interface {
	CountEntries(waitlistID string) (int, error)
	CreateBroadcast(b store.Broadcast, emails []string) error
	CreateWaitlist(wl store.Waitlist) error
	DeleteEntry(waitlistID, id string) error
	DeleteWaitlist(id string) error
	GetBroadcastSummary(id string) (store.BroadcastSummary, error)
	GetWaitlist(id string) (store.Waitlist, error)
	ListBroadcasts(waitlistID string) ([]store.BroadcastSummary, error)
	ListFailedDeliveries(broadcastID string, limit int) ([]store.Delivery, error)
	ListEntries(waitlistID string) ([]store.WaitlistEntry, error)
	ListEntriesPaged(waitlistID string, limit, offset int) ([]store.WaitlistEntry, error)
	ListWaitlists() ([]store.WaitlistSummary, error)
	UpdateWaitlist(wl store.Waitlist) error
}

// WaitlistHandler handles admin waitlist pages.
type WaitlistHandler struct {
	Base
	Store       WaitlistStore
	Broadcaster BroadcastNotifier
	// Tries is after how many of them the worker gives an email up.
	Tries int
}

// The waitlists and the settings of one. Its people are in waitlist_people.go,
// and writing to them in waitlist_broadcast.go.

type waitlistListData struct {
	PageData
	Waitlists []store.WaitlistSummary
}

// Line counts the waitlists and everyone on them.
func (d waitlistListData) Line() string {
	people := 0
	for _, wl := range d.Waitlists {
		people += wl.EntryCount
	}
	return plural(len(d.Waitlists), "waitlist") + " · " + plural(people, "signup")
}

type waitlistFormData struct {
	PageData
	// Waitlist is what the fields show.
	Waitlist store.Waitlist
	// Saved is the waitlist as it is stored, when the fields show something
	// else: after a mistake.
	Saved   *store.Waitlist
	BaseURL string
	// Error is what stopped a save that no field is the reason of.
	Error string
	// New marks the page that makes one.
	New bool
	// People is how many are on the waitlist that is being edited.
	People figure
	mistakes
	unsaved
}

// Kept is the waitlist as stored, for the heading and the code to copy.
func (d waitlistFormData) Kept() store.Waitlist {
	if d.Saved != nil {
		return *d.Saved
	}
	return d.Waitlist
}

// NameFocus says whether the focus belongs on the name: after a mistake there,
// and when a new waitlist's page is opened.
func (d waitlistFormData) NameFocus() bool {
	return d.First("name") || d.New && len(d.mistakes) == 0
}

// AddressFields and EmailFields are the fields of a waitlist, as the part
// "field" takes them: the page that makes one and its settings have the same.
func (d waitlistFormData) AddressFields() []map[string]any {
	return []map[string]any{
		{"Name": "name", "Label": "Name", "Value": d.Waitlist.Name, "Required": true, "Autofocus": d.NameFocus(),
			"Placeholder": "Workshop places", "Error": d.At("name")},
		{"Name": "redirect", "Label": "Page after joining", "Value": d.Waitlist.Redirect, "Autofocus": d.First("redirect"),
			"Placeholder": "https://yoursite.com/joined", "Error": d.At("redirect"),
			"Hint": "Leave it empty for our own page. If this is a full URL, it is also the allowlist for _redirect: any page on that origin is accepted."},
	}
}

func (d waitlistFormData) EmailFields() []map[string]any {
	return []map[string]any{
		{"Name": "confirm_subject", "Label": "Subject", "Value": d.Waitlist.ConfirmSubject, "Placeholder": "You are number {{position}}"},
		{"Name": "confirm_body", "Label": "Text", "Type": "textarea", "Value": d.Waitlist.ConfirmBody,
			"Placeholder": "Hi {{name}},\n\nyou are number {{position}} on the list.", "Hint": "You can use {{name}}, {{email}} and {{position}}."},
	}
}

// Goes says what a delete takes with it.
func (d waitlistFormData) Goes() string {
	switch d.People {
	case unknownFigure:
		return "Its signups go with it."
	case 0:
		return "No signups are on it."
	case 1:
		return "Its 1 signup goes with it."
	}
	return "Its " + d.People.String() + " signups go with it."
}

// DeleteTitle and DeleteQuestion are asked before a waitlist is deleted.
func (d waitlistFormData) DeleteTitle() string {
	if name := d.Kept().Name; name != "" {
		return "Delete " + name + "?"
	}
	return "Delete this waitlist?"
}

func (d waitlistFormData) DeleteQuestion() string {
	const forGood = " This can't be undone."
	switch d.People {
	case unknownFigure:
		return "Its signups and their positions are deleted." + forGood
	case 0:
		return "No signups are on it." + forGood
	case 1:
		return "Its 1 signup and its position are deleted." + forGood
	}
	return "Its " + d.People.String() + " signups and their positions are deleted." + forGood
}

// List renders all waitlists.
func (h *WaitlistHandler) List(w http.ResponseWriter, r *http.Request) {
	wls, err := h.Store.ListWaitlists()
	if err != nil {
		h.broke(w, fmt.Errorf("waitlist list: %w", err))
		return
	}
	h.Render(w, "waitlists.html", waitlistListData{PageData: h.Shell(w, r, "Waitlists", "waitlists"), Waitlists: wls})
}

// NewPage renders the create-waitlist form.
func (h *WaitlistHandler) NewPage(w http.ResponseWriter, r *http.Request) {
	h.Render(w, "waitlist_new.html", h.newWaitlist(w, r, store.Waitlist{}))
}

func (h *WaitlistHandler) newWaitlist(w http.ResponseWriter, r *http.Request, typed store.Waitlist) waitlistFormData {
	return waitlistFormData{PageData: h.Shell(w, r, "New waitlist", "waitlists"), Waitlist: typed, BaseURL: h.BaseURL, New: true}
}

// checkWaitlist gives everything that stops a waitlist from being saved. A
// redirect is held to the same rule as a form's, and for the same reason: it is
// the allowlist for _redirect on this waitlist, so a typo disables it silently.
func checkWaitlist(wl store.Waitlist) mistakes {
	var wrong mistakes
	if strings.TrimSpace(wl.Name) == "" {
		wrong = append(wrong, mistake{"name", "Type a name."})
	}
	if !urlsafe.ConfiguredRedirect(wl.Redirect) {
		wrong = append(wrong, mistake{"redirect", "Redirect must be a full http(s) URL or a path starting with /."})
	}
	return wrong
}

func typedWaitlist(r *http.Request) store.Waitlist {
	return store.Waitlist{
		Name:           r.FormValue("name"),
		Redirect:       r.FormValue("redirect"),
		ConfirmSubject: r.FormValue("confirm_subject"),
		ConfirmBody:    r.FormValue("confirm_body"),
	}
}

// Create handles POST to create a new waitlist.
func (h *WaitlistHandler) Create(w http.ResponseWriter, r *http.Request) {
	wl := typedWaitlist(r)
	if wrong := checkWaitlist(wl); len(wrong) > 0 {
		data := h.newWaitlist(w, r, wl)
		data.mistakes = wrong
		h.Render(w, "waitlist_new.html", data)
		return
	}

	wl.ID = uuid.New().String()
	if err := h.Store.CreateWaitlist(wl); err != nil {
		log.Printf("waitlist create: %v", err)
		data := h.newWaitlist(w, r, wl)
		data.NotSaved = "The waitlist was not created. Try again."
		h.send(w, "waitlist_new.html", "base", http.StatusInternalServerError, data)
		return
	}
	http.Redirect(w, r, "/admin/waitlists/"+wl.ID+"/edit", http.StatusFound)
}

// getWaitlistOr404 fetches a waitlist, or answers that it is gone or can't be read.
func (h *WaitlistHandler) getWaitlistOr404(w http.ResponseWriter, r *http.Request, id string) (store.Waitlist, bool) {
	wl, err := h.Store.GetWaitlist(id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		h.broke(w, fmt.Errorf("waitlist get %s: %w", id, err))
	default:
		return wl, true
	}
	return store.Waitlist{}, false
}

// EditPage renders the edit form for a waitlist.
func (h *WaitlistHandler) EditPage(w http.ResponseWriter, r *http.Request) {
	if wl, ok := h.getWaitlistOr404(w, r, chi.URLParam(r, "id")); ok {
		h.Render(w, "waitlist_edit.html", h.settings(w, r, wl, nil))
	}
}

// settings is what a waitlist's settings show: typed in the fields, under the
// heading and beside the code of saved. A nil saved means they are the same.
func (h *WaitlistHandler) settings(w http.ResponseWriter, r *http.Request, typed store.Waitlist, saved *store.Waitlist) waitlistFormData {
	data := waitlistFormData{Waitlist: typed, Saved: saved, BaseURL: h.BaseURL}
	title := data.Kept().Name
	if title == "" {
		title = "Waitlist settings"
	}
	data.PageData = h.Shell(w, r, title, "waitlists")
	data.People = h.people(typed.ID)
	data.Degraded = data.Degraded || data.People == unknownFigure
	return data
}

// people is how many are on a waitlist, or unknownFigure.
func (h *WaitlistHandler) people(id string) figure {
	n, err := h.Store.CountEntries(id)
	if err != nil {
		log.Printf("waitlist %s: count entries: %v", id, err)
		return unknownFigure
	}
	return figure(n)
}

// Edit handles POST to update a waitlist.
func (h *WaitlistHandler) Edit(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	wl := typedWaitlist(r)
	wl.ID = id

	if wrong := checkWaitlist(wl); len(wrong) > 0 {
		h.refuse(w, r, wl, wrong, "")
		return
	}

	switch err := h.Store.UpdateWaitlist(wl); {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		log.Printf("waitlist edit %s: %v", id, err)
		h.refuse(w, r, wl, nil, notSaved)
	default:
		flash.Set(w, h.SecretKey, "success", "Saved.")
		http.Redirect(w, r, "/admin/waitlists/"+id+"/edit", http.StatusFound)
	}
}

// refuse answers a save of a waitlist that was refused or failed.
func (h *WaitlistHandler) refuse(w http.ResponseWriter, r *http.Request, typed store.Waitlist, wrong mistakes, failed string) {
	refused(&h.Base, w, r, "waitlist_edit.html", failed,
		func() (store.Waitlist, error) { return h.Store.GetWaitlist(typed.ID) }, store.Waitlist{ID: typed.ID},
		func(saved store.Waitlist, not unsaved) any {
			data := h.settings(w, r, typed, &saved)
			data.mistakes, data.unsaved = wrong, not
			data.Degraded = data.Degraded || not.Unread
			return data
		})
}

// Delete handles POST to delete a waitlist and its entries/broadcasts.
func (h *WaitlistHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	switch err := h.Store.DeleteWaitlist(id); {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		h.broke(w, fmt.Errorf("waitlist delete %s: %w", id, err))
	default:
		http.Redirect(w, r, "/admin/waitlists", http.StatusFound)
	}
}
