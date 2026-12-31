package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// Writing to the people of a waitlist, and how it went.

type broadcastNewData struct {
	PageData
	Waitlist   store.Waitlist
	EntryCount figure
	// Unsubscribed is how many are on the list and left it, so that they get nothing.
	Unsubscribed figure
	Broadcasts   []store.BroadcastSummary
	// BroadcastsUnread says that what was sent before can't be read.
	BroadcastsUnread bool
	Subject          string
	Body             string
	// Postal is the postal address in its field: the one that is kept, or what was typed.
	// PostalUnread says that it can't be read, and there is no field then, which would write
	// over it.
	Postal       string
	PostalUnread bool
	// PostalShown is what the field had when the page was first shown, at most one: what
	// is sent as it was says nothing of the address, so that a page that was left open
	// takes back none that was given meanwhile. None is a send that did not say it.
	PostalShown []string
	// Error is why nothing was sent, when no field is the reason.
	Error string

	// RecipientCountKnown suppresses the count rather than rendering 0 into a
	// confirmation dialog that says the send cannot be recalled.
	RecipientCountKnown bool
	// NoMail says that no mail server is set up.
	NoMail bool
	// MailBox says that the plan has no emails to waitlists: it stands in place of the
	// form, and beside what was typed where that was refused.
	MailBox map[string]any
	Refused bool
	// UsedBox says that the emails of the month are used: what is written waits.
	UsedBox map[string]any
	// Later is asked before sending where not all get it now; "" where they do.
	Later string
	mistakes
}

// Counted is what the form carries of the number of people that the page shows,
// so that a send to another number is stopped.
func (d broadcastNewData) Counted() string {
	if !d.RecipientCountKnown {
		return everyone
	}
	return strconv.Itoa(int(d.EntryCount))
}

// everyone is what the form carries when the number can't be read.
const everyone = "everyone"

// Whom is who a send goes to, as the button and the question say it. A
// waitlist without people has no number to say.
func (d broadcastNewData) Whom() string {
	if !d.RecipientCountKnown || d.Nobody() {
		return "everyone"
	}
	return Counted(int(d.EntryCount), "person", "people")
}

// Nobody says that there is nobody to send to.
func (d broadcastNewData) Nobody() bool { return d.RecipientCountKnown && d.EntryCount == 0 }

// AllLeft says that there are people on the list, and every one of them left.
func (d broadcastNewData) AllLeft() bool { return d.Nobody() && d.Unsubscribed > 0 }

// WhoGetsNothing says how many are left out, "" where nobody is, or everybody.
func (d broadcastNewData) WhoGetsNothing() string {
	if d.Unsubscribed <= 0 || d.AllLeft() {
		return ""
	}
	gets := " unsubscribed and get nothing."
	if d.Unsubscribed == 1 {
		gets = " unsubscribed and gets nothing."
	}
	return Counted(int(d.Unsubscribed), "person", "people") + gets
}

// PostalHint is what stands under the field of the address. A reason takes its place.
func (d broadcastNewData) PostalHint() string {
	switch {
	case d.At("postal") != "":
		return ""
	case d.Hosted:
		return "A PO box is fine. We keep it for the next time."
	}
	return "A PO box is fine. You can also leave this empty."
}

// asks sets what is asked before sending where the email does not go now.
func (d *broadcastNewData) asks(later string) {
	d.Later = later
	if d.PostalUnread && !d.Hosted { // the service sends nothing then
		d.Later = "The email waits until the postal address can be read."
	}
}

// SubjectFocus says whether the focus belongs on the subject.
func (d broadcastNewData) SubjectFocus() bool { return d.FirstOrNone("subject") }

// compose is the page to write to a waitlist, with what was typed. A part of it
// that can't be read is said to be that, never to be nothing.
func (h *WaitlistHandler) compose(w http.ResponseWriter, r *http.Request, wl store.Waitlist, subject, body string) broadcastNewData {
	data := broadcastNewData{
		PageData: h.Shell(w, r, "Write to everyone", "waitlists"),
		Waitlist: wl, Subject: subject, Body: body,
		EntryCount: h.subscribed(wl.ID),
		NoMail:     h.NoMail,
	}
	data.RecipientCountKnown = data.EntryCount != unknownFigure
	data.Unsubscribed = whoLeft(h.people(wl.ID), data.EntryCount)
	past, err := h.Store.ListBroadcasts(wl.ID)
	if err != nil {
		log.Printf("broadcast page: list broadcasts %s: %v", wl.ID, err)
	}
	data.Broadcasts, data.BroadcastsUnread = past, err != nil
	var unread error
	if typed, has := r.PostForm["postal"]; has {
		data.Postal, data.PostalShown = typed[0], r.PostForm["postal_shown"]
	} else if data.Postal, unread = h.Store.Postal(); unread != nil {
		log.Printf("broadcast page: %s: %v", logline.ID(wl.ID), unread)
		data.PostalUnread = true
	} else {
		data.PostalShown = []string{data.Postal}
	}
	box, degraded := h.noEmailOr(r, toWriteTo(data.EntryCount), toWriteToAdded(data.EntryCount))
	data.MailBox = box
	data.asks(h.later(data.EntryCount))
	if box == nil {
		var unsure bool
		data.UsedBox, unsure = h.usedUp(r, func(again string) string {
			return "What you write now waits, and goes out from " + again + ", or sooner with more emails."
		})
		degraded = degraded || unsure
	}
	data.Degraded = data.Degraded || degraded || err != nil || unread != nil || data.Unsubscribed == unknownFigure
	return data
}

// BroadcastPage renders the compose form plus past broadcasts.
func (h *WaitlistHandler) BroadcastPage(w http.ResponseWriter, r *http.Request) {
	if wl, ok := h.getWaitlistOr404(w, r, chi.URLParam(r, "id")); ok {
		h.Render(w, "broadcast_new.html", h.compose(w, r, wl, "", ""))
	}
}

// CreateBroadcast validates input, has the store queue it for those on the list, and wakes the worker.
func (h *WaitlistHandler) CreateBroadcast(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	wl, ok := h.getWaitlistOr404(w, r, id)
	if !ok {
		return
	}
	subject, body := r.FormValue("subject"), r.FormValue("body")

	// Refused before anything is judged: nothing is queued, and what was typed stays. A
	// plan that can't be read refuses nothing: the sender holds it until it can.
	if box, _ := h.noEmail(r, ""); box != nil {
		data := h.compose(w, r, wl, subject, body)
		data.Refused = true
		h.Render(w, "broadcast_new.html", data)
		return
	}

	var wrong mistakes
	if sender.Blank(subject) {
		wrong = append(wrong, mistake{"subject", "Type a subject."})
	}
	if sender.Blank(body) {
		wrong = append(wrong, mistake{"body", "Type a text."})
	}
	// A page without the field, or with the field as it was shown, says nothing of the
	// address. An emptied one takes it away where it may be left out.
	var postal *string
	if typed, has := r.PostForm["postal"]; has {
		address, why := letter.Postal(typed[0])
		switch {
		case asShown(typed[0], r.PostForm["postal_shown"]):
			// The service asks where there is nothing to leave as it is, with all else
			// that is missing.
			if !h.Hosted || !sender.Blank(typed[0]) || h.postalKept() {
				why = ""
			}
		default:
			postal = &address
			if !h.Hosted && sender.Blank(typed[0]) {
				why = ""
			}
		}
		if why != "" {
			wrong = append(wrong, mistake{"postal", why})
		}
	}
	if len(wrong) > 0 {
		data := h.compose(w, r, wl, subject, body)
		data.mistakes = wrong
		h.Render(w, "broadcast_new.html", data)
		return
	}

	// Nobody gets it whom the question did not count.
	var shown *int
	if said := r.FormValue("people"); said != everyone {
		n, err := strconv.Atoi(said)
		if err != nil {
			n = -1 // no number of people: it matches none
		}
		shown = &n
	}
	b := store.Broadcast{ID: uuid.New().String(), WaitlistID: id, Subject: subject, Body: body, Postal: postal}
	n, err := h.Store.BroadcastToWaitlist(b, shown)
	switch {
	case errors.Is(err, store.ErrNobody):
		data := h.compose(w, r, wl, subject, body)
		if !data.AllLeft() {
			data.Error = "This waitlist has no signups to send to."
		}
		h.Render(w, "broadcast_new.html", data)
		return
	case errors.Is(err, store.ErrCountChanged):
		data := h.compose(w, r, wl, subject, body)
		data.EntryCount, data.RecipientCountKnown = figure(n), true
		data.asks(h.later(data.EntryCount))
		if !data.AllLeft() {
			data.Error = "Nothing was sent: the number of people has changed. It would go to " + Counted(n, "person", "people") + " now."
		}
		h.Render(w, "broadcast_new.html", data)
		return
	case errors.Is(err, store.ErrNoPostal):
		data := h.compose(w, r, wl, subject, body)
		_, none := letter.Postal("")
		data.mistakes = mistakes{{"postal", none}}
		data.PostalShown = nil // what the page showed is kept no more: the next send gives it
		h.Render(w, "broadcast_new.html", data)
		return
	case err != nil:
		h.notSent(w, r, wl, subject, body, fmt.Errorf("broadcast create %s: %w", logline.ID(id), err))
		return
	}

	if h.Broadcaster != nil {
		h.Broadcaster.Notify()
	}
	http.Redirect(w, r, h.Root+"/admin/waitlists/"+id+"/broadcasts/"+b.ID, http.StatusFound)
}

// asShown says that a field was sent as the page first showed it. A browser ends the lines
// of each in its own way.
func asShown(typed string, shown []string) bool {
	lines := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	return len(shown) > 0 && lines(typed) == lines(shown[0])
}

// postalKept says that a postal address is kept. One that can't be read counts as kept:
// the send judges it then.
func (h *WaitlistHandler) postalKept() bool {
	kept, err := h.Store.Postal()
	if err != nil {
		log.Printf("broadcast create: %v", err)
	}
	return err != nil || kept != ""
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
	Tries int
	// FailedAfter is the number of tries that is true of each who failed, or 0.
	// TriesUnread says that it can't be read.
	FailedAfter int
	TriesUnread bool
	NotSent     []store.Delivery
	// NotSentUnread says that who it did not reach can't be read.
	NotSentUnread bool
	// MailBox says that the plan, or the month's number, holds up an email that is on its way.
	MailBox map[string]any
	// Next are those who wait for their next try.
	Next store.NextTries
}

// NotTaken says of those who wait how many they are, why where that is known of each, and when
// the next is tried, in the time of UTC as the pages have it. "" is nobody.
func (d broadcastDetailData) NotTaken() string {
	n := d.Next.Count
	if n == 0 {
		return ""
	}
	were, why := "were", ""
	if d.Next.Later {
		why = ": their mail server said to try later"
	}
	if n == 1 {
		were = "was"
		if d.Next.Later {
			why = ": its mail server said to try later"
		}
	}
	return sender.Count(n) + " " + were + " not taken yet" + why + ". The next try is at " + d.Next.At.Format("15:04") + "."
}

// Stopped says that it is on its way and can't go now.
func (d broadcastDetailData) Stopped() bool { return d.MailBox != nil }

// UnderWay says that emails are going out.
func (d broadcastDetailData) UnderWay() bool { return d.Broadcast.IsSending() && !d.Stopped() }

// GivenUp says after how many tries an email counts as failed, and no more than
// is known: with someone failed, only a number that is true of every one of them.
func (d broadcastDetailData) GivenUp() string {
	n := d.Tries
	if d.Broadcast.Failed > 0 {
		switch {
		case d.TriesUnread:
			return ""
		case d.FailedAfter == 0:
			return "see why below"
		}
		n = d.FailedAfter
	}
	return "after " + Counted(n, "try", "tries")
}

// State is the word beside the subject.
func (d broadcastDetailData) State() string {
	switch {
	case d.Broadcast.Total == 0:
		return "" // everyone it was for has left: nothing was or will be sent
	case d.Stopped():
		return "stopped"
	case d.Broadcast.IsSending():
		return "sending"
	case d.Broadcast.Failed > 0:
		return sender.Count(d.Broadcast.Failed) + " failed"
	}
	return "sent"
}

// StateIcon marks the word, so that it is not told by colour alone.
func (d broadcastDetailData) StateIcon() string {
	switch {
	case d.Broadcast.IsSending(), d.Broadcast.Total == 0:
		return ""
	case d.Broadcast.Failed > 0:
		return "warning"
	}
	return "check"
}

// Full is how full the bar is: all the way once nobody waits, whatever failed,
// which the page says in figures.
func (d broadcastDetailData) Full() int {
	if d.Broadcast.Pending == 0 {
		return 100
	}
	return d.Percent()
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

// serverSaid is the reason of a send that the mail server itself answered: the
// program's own words for the step it was at, and then the server's reply. The
// plain form is how 1.3.0 wrote it down.
var serverSaid = regexp.MustCompile(`(?s)^send mail: (?:(?:greeting|hello|start TLS|MAIL|RCPT|data|text|end of text|log in|the mail server refused the (?:email|login)): )?([0-9]{3}) (.*)$`)

// whyNot is a kept reason as a person reads it. What is kept is the program's own
// error, which stays as it is in the data file.
func whyNot(kept string, tries int) string {
	if m := serverSaid.FindStringSubmatch(kept); m != nil {
		said := m[2]
		// Some replies are kept in quotation marks, and a long one is cut.
		if strings.HasPrefix(said, `"`) {
			if plain, err := strconv.Unquote(said); err == nil {
				said = plain
			} else {
				said = said[1:]
			}
		}
		return "The mail server said: " + m[1] + " " + said
	}
	switch {
	case kept == store.ReasonNoMailer:
		return "Email sending isn't set up. Set SMTP_HOST to send email."
	case strings.HasPrefix(kept, store.ReasonSentUnsaved):
		if tries > 1 {
			return "It was sent, but that could not be saved. It may have arrived more than once."
		}
		return "It was sent, but that could not be saved."
	case strings.HasPrefix(kept, "send mail: reach the mail server"), strings.HasPrefix(kept, "send mail: dial "):
		return unreached
	case strings.HasPrefix(kept, "send mail: the address it goes to"):
		return "An email can't be sent to this address."
	case strings.HasSuffix(kept, "may have arrived."), kept == store.ReasonRestored:
		return kept
	}
	return "The email could not be sent."
}

// whyHere is a kept reason as the pages of this program say it. Nobody who uses the hosted
// service can set up how email goes out, so there it names none of that.
func (h *WaitlistHandler) whyHere(kept string, tries int) string {
	why := whyNot(kept, tries)
	switch {
	case !h.Hosted:
		return why
	case kept == store.ReasonNoMailer:
		return "Email sending is off just now."
	case kept == store.ReasonRestored:
		return "It may have been sent already."
	case strings.HasSuffix(why, "may have arrived.") && strings.HasPrefix(why, "The mail server"):
		return "This email was not confirmed, so it may have arrived."
	case why == unreached:
		return "The email could not be sent just now."
	}
	return why
}

const unreached = "The mail server could not be reached."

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
		h.Broke(w, fmt.Errorf("broadcast detail %s: %w", logline.ID(bid), err))
		return
	}

	data := broadcastDetailData{
		PageData: h.Shell(w, r, wl.Name, "waitlists"),
		Waitlist: wl, Broadcast: sum, Tries: h.Tries,
	}
	if sum.IsSending() && sum.Total > 0 {
		box, degraded := h.noEmail(r, stoppedAt(sum.Sent, sum.Total, "when email is in your plan again"))
		if box == nil {
			var unsure bool
			box, unsure = h.usedUp(r, func(again string) string {
				return stoppedAt(sum.Sent, sum.Total, "on "+again+", or sooner with more emails")
			})
			degraded = degraded || unsure
		}
		data.MailBox, data.Degraded = box, data.Degraded || degraded
		if box == nil {
			if data.Next, err = h.Store.NextTries(bid, time.Now()); err != nil {
				log.Printf("broadcast detail %s: next tries: %v", logline.ID(bid), err)
				data.Degraded = true
			}
		}
	}
	if sum.Failed > 0 {
		if data.FailedAfter, err = h.Store.FailedTries(bid); err != nil {
			log.Printf("broadcast detail %s: tries: %v", bid, err)
			data.TriesUnread, data.Degraded = true, true
		}
		list, err := h.Store.ListFailedDeliveries(bid, notReachedShown)
		if err != nil {
			log.Printf("broadcast detail %s: not reached: %v", bid, err)
			data.NotSentUnread, data.Degraded = true, true
		}
		for i := range list {
			list[i].Error = sender.HeadDots(h.whyHere(list[i].Error, list[i].Attempts), reasonShown)
		}
		data.NotSent = list
	}
	h.Render(w, "broadcast_detail.html", data)
}
