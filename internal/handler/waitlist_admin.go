package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"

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
}

type waitlistListData struct {
	PageData
	Waitlists []store.WaitlistSummary
}

type waitlistFormData struct {
	PageData
	// Waitlist is what the fields show.
	Waitlist store.Waitlist
	// Saved is the waitlist as it is stored, when the fields show something
	// else: after a mistake.
	Saved   *store.Waitlist
	BaseURL string
	Error   string
	unsaved
}

// Kept is the waitlist as stored, for the heading and the code to copy.
func (d waitlistFormData) Kept() store.Waitlist {
	if d.Saved != nil {
		return *d.Saved
	}
	return d.Waitlist
}

// List renders all waitlists.
func (h *WaitlistHandler) List(w http.ResponseWriter, r *http.Request) {

	wls, err := h.Store.ListWaitlists()
	if err != nil {
		log.Printf("waitlist list: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	data := waitlistListData{
		PageData:  h.Shell(w, r, "Waitlist", "waitlists"),
		Waitlists: wls,
	}
	h.Render(w, "waitlists.html", data)
}

// NewPage renders the create-waitlist form.
func (h *WaitlistHandler) NewPage(w http.ResponseWriter, r *http.Request) {
	data := waitlistFormData{
		PageData: h.Shell(w, r, "New Waitlist", "waitlists"),
		BaseURL:  h.BaseURL,
	}
	h.Render(w, "waitlist_new.html", data)
}

// checkWaitlist gives everything that stops a waitlist from being saved. A
// redirect is held to the same rule as a form's, and for the same reason: it is
// the allowlist for _redirect on this waitlist, so a typo disables it silently.
func checkWaitlist(wl store.Waitlist) mistakes {
	var wrong mistakes
	if wl.Name == "" {
		wrong = append(wrong, mistake{"name", "Waitlist name is required."})
	}
	if !urlsafe.ConfiguredRedirect(wl.Redirect) {
		wrong = append(wrong, mistake{"redirect", "Redirect must be a full http(s) URL or a path starting with /."})
	}
	return wrong
}

// Create handles POST to create a new waitlist.
func (h *WaitlistHandler) Create(w http.ResponseWriter, r *http.Request) {

	wl := store.Waitlist{
		Name:           r.FormValue("name"),
		Redirect:       r.FormValue("redirect"),
		ConfirmSubject: r.FormValue("confirm_subject"),
		ConfirmBody:    r.FormValue("confirm_body"),
	}

	if wrong := checkWaitlist(wl); len(wrong) > 0 {
		h.Render(w, "waitlist_new.html", waitlistFormData{
			PageData: h.Shell(w, r, "New Waitlist", "waitlists"),
			Waitlist: wl, BaseURL: h.BaseURL, Error: wrong.said(),
		})
		return
	}

	wl.ID = uuid.New().String()
	if err := h.Store.CreateWaitlist(wl); err != nil {
		log.Printf("waitlist create: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/waitlists/"+wl.ID+"/edit", http.StatusFound)
}

// getWaitlistOr404 fetches a waitlist or writes a 404/500.
func (h *WaitlistHandler) getWaitlistOr404(w http.ResponseWriter, id string) (store.Waitlist, bool) {
	wl, err := h.Store.GetWaitlist(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "waitlist not found", http.StatusNotFound)
			return store.Waitlist{}, false
		}
		log.Printf("waitlist get %s: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return store.Waitlist{}, false
	}
	return wl, true
}

// EditPage renders the edit form for a waitlist.
func (h *WaitlistHandler) EditPage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	wl, ok := h.getWaitlistOr404(w, id)
	if !ok {
		return
	}
	data := waitlistFormData{
		PageData: h.Shell(w, r, "Edit Waitlist", "waitlists"),
		Waitlist: wl,
		BaseURL:  h.BaseURL,
	}
	h.Render(w, "waitlist_edit.html", data)
}

// Edit handles POST to update a waitlist.
func (h *WaitlistHandler) Edit(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	wl := store.Waitlist{
		ID:             id,
		Name:           r.FormValue("name"),
		Redirect:       r.FormValue("redirect"),
		ConfirmSubject: r.FormValue("confirm_subject"),
		ConfirmBody:    r.FormValue("confirm_body"),
	}

	if wrong := checkWaitlist(wl); len(wrong) > 0 {
		h.refuse(w, r, wl, wrong.said(), "")
		return
	}

	switch err := h.Store.UpdateWaitlist(wl); {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		log.Printf("waitlist edit %s: %v", id, err)
		h.refuse(w, r, wl, "", notSaved)
	default:
		http.Redirect(w, r, "/admin/waitlists/"+id+"/edit", http.StatusFound)
	}
}

// refuse answers a save of a waitlist that was refused or failed.
func (h *WaitlistHandler) refuse(w http.ResponseWriter, r *http.Request, typed store.Waitlist, wrong, failed string) {
	refused(&h.Base, w, r, "waitlist_edit.html", failed,
		func() (store.Waitlist, error) { return h.Store.GetWaitlist(typed.ID) }, store.Waitlist{ID: typed.ID},
		func(saved store.Waitlist, not unsaved) any {
			data := waitlistFormData{
				PageData: h.Shell(w, r, "Edit Waitlist", "waitlists"),
				Waitlist: typed, Saved: &saved, BaseURL: h.BaseURL, Error: wrong, unsaved: not,
			}
			data.Degraded = data.Degraded || not.Unread
			return data
		})
}

// Delete handles POST to delete a waitlist and its entries/broadcasts.
func (h *WaitlistHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.Store.DeleteWaitlist(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "waitlist not found", http.StatusNotFound)
			return
		}
		log.Printf("waitlist delete %s: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/waitlists", http.StatusFound)
}

type waitlistDetailData struct {
	PageData
	Waitlist   store.Waitlist
	Entries    []store.WaitlistEntry
	TotalCount int
	Page       int
	HasPrev    bool
	HasNext    bool
	PrevPage   int
	NextPage   int
}

// Detail renders the paginated entries table for a waitlist.
func (h *WaitlistHandler) Detail(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	wl, ok := h.getWaitlistOr404(w, id)
	if !ok {
		return
	}

	page := 1
	if p := r.URL.Query().Get("page"); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			page = n
		}
	}
	offset := (page - 1) * pageSize

	entries, err := h.Store.ListEntriesPaged(id, pageSize, offset)
	if err != nil {
		log.Printf("waitlist detail: list entries %s: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	total, err := h.Store.CountEntries(id)
	if err != nil {
		log.Printf("waitlist detail: count entries %s: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	data := waitlistDetailData{
		PageData:   h.Shell(w, r, wl.Name, "waitlists"),
		Waitlist:   wl,
		Entries:    entries,
		TotalCount: total,
		Page:       page,
		HasPrev:    page > 1,
		HasNext:    offset+pageSize < total,
		PrevPage:   page - 1,
		NextPage:   page + 1,
	}
	h.Render(w, "waitlist_detail.html", data)
}

// DeleteEntry handles POST to delete one entry, scoped to its waitlist.
func (h *WaitlistHandler) DeleteEntry(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	entryID := chi.URLParam(r, "entryID")
	if err := h.Store.DeleteEntry(id, entryID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "entry not found", http.StatusNotFound)
			return
		}
		log.Printf("waitlist delete entry %s/%s: %v", id, entryID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/waitlists/"+id, http.StatusFound)
}

// ExportCSV handles GET to export entries as CSV.
func (h *WaitlistHandler) ExportCSV(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	wl, ok := h.getWaitlistOr404(w, id)
	if !ok {
		return
	}

	entries, err := h.Store.ListEntries(id)
	if err != nil {
		log.Printf("waitlist export %s: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// Union of all extra-field keys.
	keySet := map[string]struct{}{}
	for _, e := range entries {
		for k := range e.Data {
			keySet[k] = struct{}{}
		}
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-waitlist.csv"`, wl.ID))

	header := append([]string{"position", "email", "joined_at"}, keys...)
	rows := make([][]string, 0, len(entries))
	for _, e := range entries {
		row := []string{strconv.Itoa(e.Position), e.Email, e.CreatedAt.Format("2006-01-02T15:04:05Z")}
		for _, k := range keys {
			row = append(row, e.Data[k])
		}
		rows = append(rows, row)
	}

	if err := writeCSV(w, header, rows); err != nil {
		log.Printf("waitlist export: waitlist %s download is truncated: %v", id, err)
	}
}

type broadcastNewData struct {
	PageData
	Waitlist   store.Waitlist
	EntryCount int
	Broadcasts []store.BroadcastSummary
	Subject    string
	Body       string
	Error      string

	// RecipientCountKnown suppresses the count rather than rendering 0 into a
	// confirmation dialog that says the send cannot be recalled.
	RecipientCountKnown bool
}

type broadcastDetailData struct {
	PageData
	Waitlist  store.Waitlist
	Broadcast store.BroadcastSummary
}

// BroadcastPage renders the compose form plus past broadcasts.
func (h *WaitlistHandler) BroadcastPage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	wl, ok := h.getWaitlistOr404(w, id)
	if !ok {
		return
	}
	count, err := h.Store.CountEntries(id)
	if err != nil {
		log.Printf("broadcast page: count entries %s: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	past, err := h.Store.ListBroadcasts(id)
	if err != nil {
		log.Printf("broadcast page: list broadcasts %s: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	h.Render(w, "broadcast_new.html", broadcastNewData{
		PageData:   h.Shell(w, r, "Broadcast", "waitlists"),
		Waitlist:   wl,
		EntryCount: count,
		Broadcasts: past,
	})
}

// CreateBroadcast validates input, snapshots recipients into a queue, and wakes the worker.
func (h *WaitlistHandler) CreateBroadcast(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	wl, ok := h.getWaitlistOr404(w, id)
	if !ok {
		return
	}

	subject := r.FormValue("subject")
	body := r.FormValue("body")

	// The GET path 500s on these same two queries. Degrading them to zero here
	// renders "0 recipients" into both the page and the send-confirmation
	// dialog for a list that may have thousands, and silently empties the past-
	// broadcasts panel — so the reasonable read is that the signups are gone.
	rerender := func(errMsg string) {
		count, countErr := h.Store.CountEntries(id)
		if countErr != nil {
			log.Printf("broadcast rerender: count entries %s: %v", id, countErr)
		}
		past, listErr := h.Store.ListBroadcasts(id)
		if listErr != nil {
			log.Printf("broadcast rerender: list broadcasts %s: %v", id, listErr)
		}
		data := broadcastNewData{
			PageData: h.Shell(w, r, "Broadcast", "waitlists"),
			Waitlist: wl, EntryCount: count, Broadcasts: past,
			Subject: subject, Body: body, Error: errMsg,
		}
		data.Degraded = data.Degraded || countErr != nil || listErr != nil
		data.RecipientCountKnown = countErr == nil
		h.Render(w, "broadcast_new.html", data)
	}

	if subject == "" || body == "" {
		rerender("Subject and body are required.")
		return
	}

	entries, err := h.Store.ListEntries(id)
	if err != nil {
		log.Printf("broadcast create: list entries %s: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if len(entries) == 0 {
		rerender("This waitlist has no signups to send to.")
		return
	}
	emails := make([]string, 0, len(entries))
	for _, e := range entries {
		emails = append(emails, e.Email)
	}

	b := store.Broadcast{
		ID:         uuid.New().String(),
		WaitlistID: id,
		Subject:    subject,
		Body:       body,
	}
	if err := h.Store.CreateBroadcast(b, emails); err != nil {
		log.Printf("broadcast create %s: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	if h.Broadcaster != nil {
		h.Broadcaster.Notify()
	}
	http.Redirect(w, r, "/admin/waitlists/"+id+"/broadcasts/"+b.ID, http.StatusFound)
}

// BroadcastDetail renders a single broadcast's progress.
func (h *WaitlistHandler) BroadcastDetail(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	bid := chi.URLParam(r, "bid")
	wl, ok := h.getWaitlistOr404(w, id)
	if !ok {
		return
	}
	sum, err := h.Store.GetBroadcastSummary(bid)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "broadcast not found", http.StatusNotFound)
			return
		}
		log.Printf("broadcast detail %s: %v", bid, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if sum.WaitlistID != id {
		http.Error(w, "broadcast not found", http.StatusNotFound)
		return
	}

	h.Render(w, "broadcast_detail.html", broadcastDetailData{
		PageData:  h.Shell(w, r, "Broadcast", "waitlists"),
		Waitlist:  wl,
		Broadcast: sum,
	})
}
