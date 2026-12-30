package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/sheet"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// The people of a waitlist: the list, taking one off it, and the download.

// peoplePerPage is how many people a page of a waitlist lists.
const peoplePerPage = 25

type waitlistDetailData struct {
	CameIn map[string]any
	PageData
	Addresses Addresses
	Waitlist  store.Waitlist
	Entries   []store.WaitlistEntry
	// TotalCount is how many are on the waitlist. When it can't be read the
	// pager has only the way back and on, from the fields below it.
	TotalCount figure
	// Unsubscribed is how many of them left.
	Unsubscribed figure
	Page         int
	HasPrev      bool
	HasNext      bool
	PrevPage     int
	NextPage     int
	// Box says how many wait for room in the plan. Nothing else is said of them.
	Box map[string]any
}

// Pager is the control under the list.
func (d waitlistDetailData) Pager() Pagination {
	if d.TotalCount != unknownFigure {
		return NewPagination(d.Page, peoplePerPage, int(d.TotalCount))
	}
	return Pagination{Page: d.Page, PageSize: peoplePerPage, HasPrev: d.HasPrev, HasNext: d.HasNext, PrevPage: d.PrevPage, NextPage: d.NextPage}
}

// personRow is one person of the list.
type personRow struct {
	ID, Name, Under, Label string
	// Asked is the label as a question says it, each typed part set apart.
	Asked    string
	Email    string
	Position int
	Joined   string
	Left     bool
}

// namePerson says how a person of a waitlist is named: the only place that does.
// The address is always the stored one, which gets the emails, never a field of
// what a stranger sent. A name they typed stands with it: name over under, and
// label is both in one line.
func namePerson(e store.WaitlistEntry) (name, under, label string) {
	key, ok := sender.NameField(e.Data)
	if !ok || e.Data[key] == e.Email {
		return e.Email, "", e.Email
	}
	name = sender.Label(map[string]string{key: e.Data[key]})
	return name, e.Email, name + " (" + e.Email + ")"
}

// People are the rows of the list.
func (d waitlistDetailData) People() []personRow {
	rows := make([]personRow, 0, len(d.Entries))
	for _, e := range d.Entries {
		name, under, label := namePerson(e)
		asked := isolate(name)
		if under != "" {
			asked += " (" + isolate(under) + ")"
		}
		rows = append(rows, personRow{ID: e.ID, Name: name, Under: under, Label: label, Asked: asked, Email: e.Email,
			Position: e.Position, Joined: e.CreatedAt.Format("Jan 2, 15:04"), Left: !e.LeftAt.IsZero()})
	}
	return rows
}

// farthestPage keeps the offset of a page a number, when the count that would
// clamp it can't be read.
const farthestPage = 1 << 40

// pageAsked is the page a request names: at least the first.
func pageAsked(r *http.Request) int {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	return min(max(page, 1), farthestPage)
}

// Detail renders the paginated entries table for a waitlist.
func (h *WaitlistHandler) Detail(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	wl, ok := h.getWaitlistOr404(w, r, id)
	if !ok {
		return
	}

	page, total := pageAsked(r), h.people(id)
	if total != unknownFigure {
		page = NewPagination(page, peoplePerPage, int(total)).Page
	}
	// One more than a page has, to know whether there is a next one.
	entries, err := h.Store.ListEntriesPaged(id, peoplePerPage+1, (page-1)*peoplePerPage)
	if err == nil && len(entries) == 0 && page > 1 {
		page = 1
		entries, err = h.Store.ListEntriesPaged(id, peoplePerPage+1, 0)
	}
	if err != nil {
		h.Broke(w, fmt.Errorf("waitlist detail: list entries %s: %w", id, err))
		return
	}
	more := len(entries) > peoplePerPage
	entries = entries[:min(len(entries), peoplePerPage)]

	data := waitlistDetailData{
		PageData: h.Shell(w, r, wl.Name, "waitlists"), Addresses: h.addresses(),
		Waitlist: wl, Entries: entries, TotalCount: total, Unsubscribed: whoLeft(total, h.subscribed(id)),
		Page: page, HasPrev: page > 1, HasNext: more, PrevPage: page - 1, NextPage: page + 1,
	}
	days, err := h.whatWaits(h.Store.Waiting, access.AllForms())
	if err != nil {
		log.Printf("waitlist %s: waiting: %v", id, err)
	}
	box, whole := h.waits(r, h.Store.Tally, waitingFor(days, "", id), func(may plan.InForce) bool { return may.Emails > 0 && wl.ConfirmSubject != "" })
	data.Box = box
	data.Degraded = data.Degraded || total == unknownFigure || data.Unsubscribed == unknownFigure || err != nil || !whole
	came, read := h.cameIn(r, "", id, nil, func(user string, since func() (time.Time, error), now time.Time) (store.CameIn, error) {
		return h.Store.TellCameIn("", id, user, since, now)
	})
	data.CameIn, data.Degraded = came, data.Degraded || !read
	h.Render(w, "waitlist_detail.html", data)
}

// DeleteEntry handles POST to delete one entry, scoped to its waitlist. It goes
// back to the page of the list the person was on.
func (h *WaitlistHandler) DeleteEntry(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	entryID := chi.URLParam(r, "entryID")
	switch err := h.Store.DeleteEntry(id, entryID); {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		h.Broke(w, fmt.Errorf("waitlist delete entry %s/%s: %w", logline.ID(id), logline.ID(entryID), err))
	default:
		h.tell(w, "success", "Person removed.")
		to := h.Root + "/admin/waitlists/" + id
		if page := pageAsked(r); page > 1 {
			to += "?page=" + strconv.Itoa(page)
		}
		http.Redirect(w, r, to, http.StatusFound)
	}
}

// ExportCSV handles GET to export entries as CSV.
func (h *WaitlistHandler) ExportCSV(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	wl, ok := h.getWaitlistOr404(w, r, id)
	if !ok {
		return
	}

	entries, err := h.Store.ListEntries(id)
	if err != nil {
		h.Broke(w, fmt.Errorf("waitlist export %s: %w", id, err))
		return
	}

	err = sendCSV(w, wl.ID+"-waitlist.csv", []string{"position", "email", "joined_at", "left_at"}, entries, nil, func(e store.WaitlistEntry) ([]string, map[string]string) {
		left := "" // for who is on the list
		if !e.LeftAt.IsZero() {
			left = sheet.Stamp(e.LeftAt)
		}
		return []string{strconv.Itoa(e.Position), e.Email, sheet.Stamp(e.CreatedAt), left}, e.Data
	})
	if err != nil {
		log.Printf("waitlist export: waitlist %s download is truncated: %v", id, err)
	}
}
