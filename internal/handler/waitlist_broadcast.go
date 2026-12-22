package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// Writing to the people of a waitlist, and how it went.

type broadcastNewData struct {
	PageData
	Waitlist   store.Waitlist
	EntryCount figure
	Broadcasts []store.BroadcastSummary
	// BroadcastsUnread says that what was sent before can't be read.
	BroadcastsUnread bool
	Subject          string
	Body             string
	// Error is why nothing was sent, when no field is the reason.
	Error string

	// RecipientCountKnown suppresses the count rather than rendering 0 into a
	// confirmation dialog that says the send cannot be recalled.
	RecipientCountKnown bool
	mistakes
}

// Whom is who a send goes to, as the button and the question say it. A
// waitlist without people has no number to say.
func (d broadcastNewData) Whom() string {
	if !d.RecipientCountKnown || d.Nobody() {
		return "everyone"
	}
	return counted(int(d.EntryCount), "person", "people")
}

// Nobody says that there is nobody to send to.
func (d broadcastNewData) Nobody() bool { return d.RecipientCountKnown && d.EntryCount == 0 }

// SubjectFocus says whether the focus belongs on the subject.
func (d broadcastNewData) SubjectFocus() bool { return len(d.mistakes) == 0 || d.First("subject") }

// compose is the page to write to a waitlist, with what was typed. A part of it
// that can't be read is said to be that, never to be nothing.
func (h *WaitlistHandler) compose(w http.ResponseWriter, r *http.Request, wl store.Waitlist, subject, body string) broadcastNewData {
	data := broadcastNewData{
		PageData: h.Shell(w, r, "Write to everyone", "waitlists"),
		Waitlist: wl, Subject: subject, Body: body,
		EntryCount: h.people(wl.ID),
	}
	data.RecipientCountKnown = data.EntryCount != unknownFigure
	past, err := h.Store.ListBroadcasts(wl.ID)
	if err != nil {
		log.Printf("broadcast page: list broadcasts %s: %v", wl.ID, err)
	}
	data.Broadcasts, data.BroadcastsUnread = past, err != nil
	data.Degraded = data.Degraded || err != nil || !data.RecipientCountKnown
	return data
}

// BroadcastPage renders the compose form plus past broadcasts.
func (h *WaitlistHandler) BroadcastPage(w http.ResponseWriter, r *http.Request) {
	if wl, ok := h.getWaitlistOr404(w, r, chi.URLParam(r, "id")); ok {
		h.Render(w, "broadcast_new.html", h.compose(w, r, wl, "", ""))
	}
}

// CreateBroadcast validates input, snapshots recipients into a queue, and wakes the worker.
func (h *WaitlistHandler) CreateBroadcast(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	wl, ok := h.getWaitlistOr404(w, r, id)
	if !ok {
		return
	}
	subject, body := r.FormValue("subject"), r.FormValue("body")

	var wrong mistakes
	if strings.TrimSpace(subject) == "" {
		wrong = append(wrong, mistake{"subject", "Type a subject."})
	}
	if strings.TrimSpace(body) == "" {
		wrong = append(wrong, mistake{"body", "Type a text."})
	}
	if len(wrong) > 0 {
		data := h.compose(w, r, wl, subject, body)
		data.mistakes = wrong
		h.Render(w, "broadcast_new.html", data)
		return
	}

	entries, err := h.Store.ListEntries(id)
	if err != nil {
		h.notSent(w, r, wl, subject, body, fmt.Errorf("broadcast create: list entries %s: %w", id, err))
		return
	}
	if len(entries) == 0 {
		data := h.compose(w, r, wl, subject, body)
		data.Error = "This waitlist has no signups to send to."
		h.Render(w, "broadcast_new.html", data)
		return
	}
	emails := make([]string, 0, len(entries))
	for _, e := range entries {
		emails = append(emails, e.Email)
	}

	b := store.Broadcast{ID: uuid.New().String(), WaitlistID: id, Subject: subject, Body: body}
	if err := h.Store.CreateBroadcast(b, emails); err != nil {
		h.notSent(w, r, wl, subject, body, fmt.Errorf("broadcast create %s: %w", id, err))
		return
	}

	if h.Broadcaster != nil {
		h.Broadcaster.Notify()
	}
	http.Redirect(w, r, "/admin/waitlists/"+id+"/broadcasts/"+b.ID, http.StatusFound)
}

// notSent answers a send that failed, with what was typed.
func (h *WaitlistHandler) notSent(w http.ResponseWriter, r *http.Request, wl store.Waitlist, subject, body string, err error) {
	log.Print(err)
	data := h.compose(w, r, wl, subject, body)
	data.Error = "Nothing was sent. Try again."
	h.send(w, "broadcast_new.html", "base", http.StatusInternalServerError, data)
}

// The page of an email lists the first of those it did not reach, and of each
// reason its start: a mail server may say as much as it likes.
const (
	notReachedShown = 100
	reasonShown     = 200
)

type broadcastDetailData struct {
	PageData
	Waitlist  store.Waitlist
	Broadcast store.BroadcastSummary
	// Tries is after how many of them an email is given up.
	Tries   int
	NotSent []store.Delivery
	// NotSentUnread says that who it did not reach can't be read.
	NotSentUnread bool
}

// GivenUp says after how many tries an email counts as failed.
func (d broadcastDetailData) GivenUp() string { return "after " + counted(d.Tries, "try", "tries") }

// State is the word beside the subject.
func (d broadcastDetailData) State() string {
	switch {
	case d.Broadcast.IsSending():
		return "sending"
	case d.Broadcast.Failed > 0:
		return fmt.Sprintf("%d failed", d.Broadcast.Failed)
	}
	return "sent"
}

// StateIcon marks the word, so that it is not told by colour alone.
func (d broadcastDetailData) StateIcon() string {
	switch {
	case d.Broadcast.IsSending():
		return ""
	case d.Broadcast.Failed > 0:
		return "warning"
	}
	return "check"
}

// Percent is how much of it has gone, for the bar.
func (d broadcastDetailData) Percent() int { return Percent(d.Broadcast.Sent, d.Broadcast.Total) }

// More is how many more were not reached than are listed.
func (d broadcastDetailData) More() int {
	if d.NotSentUnread {
		return 0
	}
	return max(d.Broadcast.Failed-len(d.NotSent), 0)
}

// startOf is the start of a reason, cut between letters.
func startOf(reason string) string {
	letters := []rune(reason)
	if len(letters) <= reasonShown {
		return reason
	}
	return string(letters[:reasonShown]) + "…"
}

// BroadcastDetail renders a single broadcast's progress.
func (h *WaitlistHandler) BroadcastDetail(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	bid := chi.URLParam(r, "bid")
	wl, ok := h.getWaitlistOr404(w, r, id)
	if !ok {
		return
	}
	sum, err := h.Store.GetBroadcastSummary(bid)
	switch {
	case errors.Is(err, store.ErrNotFound), err == nil && sum.WaitlistID != id:
		h.NotFound(w, r)
		return
	case err != nil:
		h.broke(w, fmt.Errorf("broadcast detail %s: %w", bid, err))
		return
	}

	data := broadcastDetailData{
		PageData: h.Shell(w, r, wl.Name, "waitlists"),
		Waitlist: wl, Broadcast: sum, Tries: h.Tries,
	}
	if sum.Failed > 0 {
		list, err := h.Store.ListFailedDeliveries(bid, notReachedShown)
		if err != nil {
			log.Printf("broadcast detail %s: not reached: %v", bid, err)
			data.NotSentUnread, data.Degraded = true, true
		}
		for i := range list {
			list[i].Error = startOf(list[i].Error)
		}
		data.NotSent = list
	}
	h.Render(w, "broadcast_detail.html", data)
}
