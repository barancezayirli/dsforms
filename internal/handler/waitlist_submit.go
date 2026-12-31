package handler

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	netmail "net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/sender"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// ConfirmationMailer sends a single confirmation email. Implemented by *mail.Mailer.
type ConfirmationMailer interface {
	SendLetter(to, subject string, l letter.Letter) error
}

// WaitlistSubmitStore is what the public waitlist endpoint needs from storage.
//
// Every method is scoped to one waitlist by id. Like SubmitStore this is
// unauthenticated-request surface.
type WaitlistSubmitStore interface {
	GetWaitlist(id string) (store.Waitlist, error)
	NextPosition(waitlistID string) (int, error)
	TakeEntry(e store.WaitlistEntry, a store.Allowance) (store.Joined, error)
	OweConfirmation(id string) error
	OwedStore
	EntryOf(waitlistID, email string) (store.WaitlistEntry, error)
	LeaveKey(waitlistID, email string) (string, error)
}

// WaitlistSubmitHandler handles public waitlist signups via POST /w/{waitlistID}.
type WaitlistSubmitHandler struct {
	Store   WaitlistSubmitStore
	Limits  Limits
	Mailer  ConfirmationMailer
	BaseURL string
	Pages   VisitorPages
	// Foot is the foot of an email to a waitlist (letter.Foot); nil adds none.
	Foot func(*letter.Letter) error
	Work *underway.Work // counts what goes out
	// Owed is what sends the owed confirmations of an install; nil where the service does.
	Owed *Confirmations
	// Failed is told of a confirmation that could not be handed over, nil for nobody.
	Failed func(to string, err error)
}

// Handle processes a waitlist signup.
// Flow: lookup waitlist → validate email → honeypot → dedup upsert → position →
// async confirmation (if ConfirmSubject is set, the signup is new and does not wait, and a
// Mailer is configured) → JSON or redirect.
func (h *WaitlistSubmitHandler) Handle(w http.ResponseWriter, r *http.Request) {
	waitlistID := chi.URLParam(r, "waitlistID")
	wl, err := h.Store.GetWaitlist(waitlistID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			h.Pages.refuse(w, r, aSignup, waitlistGone)
			return
		}
		log.Printf("waitlist submit: get %s: %v", logline.ID(waitlistID), err)
		h.Pages.failed(w, r, aSignup, err)
		return
	}

	files, err := readPost(w, r)
	if err != nil {
		log.Printf("waitlist submit: parse %s: %v", waitlistID, err)
		h.Pages.unread(w, r, aSignup, err)
		return
	}

	// Resolved once, above the honeypot branch, for the same reason as in
	// submit.go: both ways out of this handler send the browser somewhere.
	redirectURL := redirectTarget(r, "waitlist submit: "+waitlistID, wl.Redirect, h.BaseURL, ExtractIP(r))

	email := strings.TrimSpace(fields.First(sentAs(r, "email")))
	// Extra fields → JSON data (exclude email + internal fields).
	extra := url.Values{}
	for key, values := range r.PostForm {
		if key != "email" && !internalFields[key] {
			extra[key] = values
		}
	}
	data := fields.Every(extra)
	if email == "" {
		what := noAddress
		if len(data) == 0 && !r.PostForm.Has("email") {
			what = noFields
			// A program is told what it always was.
			what.bare = noAddress.bare
		}
		h.Pages.refuse(w, r, aSignup, what)
		return
	}
	_, isFile := files.named["email"]
	email, ok := listAddress(email)
	if !ok || isFile {
		h.Pages.refuse(w, r, aSignup, badAddress)
		return
	}

	if tooLongToKeep(data, r.PostForm) {
		log.Printf("waitlist submit: %s: a field is too long", waitlistID)
		h.Pages.unread(w, r, aSignup, &http.MaxBytesError{Limit: maxText})
		return
	}

	// Somebody caught is told what a new sign-up would be. The address is never
	// looked up, or this would say who is on the list, and leave no trace.
	if trapped(r, files, store.UsualTrap, "waitlist submit: dropped sign-up for "+waitlistID) {
		next, err := h.Store.NextPosition(waitlistID)
		if err != nil {
			log.Printf("waitlist submit: next position of %s: %v", waitlistID, err)
			h.Pages.failed(w, r, aSignup, err)
			return
		}
		respondJoined(w, r, redirectURL, next, false)
		return
	}

	rawData, err := json.Marshal(data)
	if err != nil {
		log.Printf("waitlist submit: marshal data: %v", err)
		h.Pages.failed(w, r, aSignup, err)
		return
	}

	entry := store.WaitlistEntry{
		ID:         uuid.New().String(),
		WaitlistID: waitlistID,
		Email:      email,
		RawData:    string(rawData),
		IP:         ExtractIP(r),
	}
	joined, err := h.Store.TakeEntry(entry, h.Limits.Allowance())
	if errors.Is(err, store.ErrNotFound) { // it went since the look above
		h.Pages.refuse(w, r, aSignup, waitlistGone)
		return
	}
	if err != nil {
		log.Printf("waitlist submit: create entry: %v", err)
		h.Pages.failed(w, r, aSignup, err)
		return
	}

	h.Limits.Counted()

	// One who waits gets the confirmation when they are let in.
	if !joined.Already && !joined.Waits && wl.ConfirmSubject != "" && h.Mailer != nil {
		came := time.Now()
		h.Work.Go("email", func() { h.sendConfirmation(wl, entry.ID, email, came, joined.Back) })
	}

	respondJoined(w, r, redirectURL, joined.Position, joined.Already)
}

// listAddress is what was typed as the address that a waitlist takes, and false where it takes
// none: the list shows the address that gets the email, or it isn't taken.
func listAddress(typed string) (string, bool) {
	addr, err := netmail.ParseAddress(sender.WithoutDot(typed))
	if err != nil || !sender.ReadsAsItself(addr.Address) {
		return "", false
	}
	return addr.Address, true
}

// respondJoined answers a sign-up that is taken, and one that only looks it.
func respondJoined(w http.ResponseWriter, r *http.Request, redirectURL string, position int, alreadyJoined bool) {
	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, map[string]any{
			"success":        true,
			"position":       position,
			"already_joined": alreadyJoined,
		})
		return
	}
	// appendPosition decorates a destination that has already been vetted —
	// order matters, and this is the order that keeps it safe.
	http.Redirect(w, r, appendPosition(redirectURL, position), http.StatusFound)
}

// sendConfirmation sends the confirmation email, recovering from any panic. It says what was
// typed the first time: who left and signs up again is in their old place, and whoever typed
// this may be a stranger.
func (h *WaitlistSubmitHandler) sendConfirmation(wl store.Waitlist, id, email string, came time.Time, back bool) {
	// Where the log has nobody's address, the sign-up is named by its id.
	whom := email
	if h.Work.Hides() {
		whom = "sign-up " + id
	}
	h.Work.Do("waitlist submit: confirmation for "+whom, func() {
		// One that can't go now stays owed, where something sends those later.
		typed := id
		later := func(err error) {
			// Who comes back has the row they had, and that is the one it is owed to: where
			// it could not be read, it is asked for once more.
			if back && id == typed {
				one, err := h.Store.EntryOf(wl.ID, email)
				if errors.Is(err, store.ErrNotFound) {
					return // they left since
				}
				if err != nil {
					log.Printf("waitlist submit: a confirmation of waitlist %s is owed to nobody, as whose it is can't be read: %v", wl.ID, err)
					return
				}
				id = one.ID
			}
			if err := HeldBack(err, Waiting{Entry: true, ID: id, Came: came}, func() error { return h.Store.OweConfirmation(id) }); err != nil {
				log.Printf("waitlist submit: %v", err)
			}
		}
		entry, err := h.Store.EntryOf(wl.ID, email)
		var key string
		if err == nil {
			id = entry.ID
			key, err = h.Store.LeaveKey(wl.ID, entry.Email)
		}
		switch {
		case errors.Is(err, store.ErrNotFound):
			return // they left since
		case err != nil:
			log.Printf("waitlist submit: the confirmation of sign-up %s: %v", id, err)
			later(err)
			return
		}
		switch err := Confirm(footed(h.Mailer, h.Foot), wl, entry.Email, sender.NameTyped(entry.Data), entry.Position, letter.LeaveAt(h.BaseURL, wl.ID, key)); {
		case errors.Is(err, OutOfDay):
			log.Printf("waitlist submit: no confirmation for sign-up %s: its address has had its emails of the day", id)
		case err == nil, errors.Is(err, ErrLeftOut):
		case errors.Is(err, ErrHeldBack):
			later(err)
		// One that a stop cut off before it was handed over goes at the next start.
		case cutOff(err) && !Unsure(err):
			h.Work.GiveUp("email")
			later(err)
		default:
			if h.Failed != nil {
				h.Failed(entry.Email, err)
			}
			logUnsent(h.Work, "email", err, "waitlist submit: confirmation email to %s failed: %s", whom, h.Work.Cleaned(err))
			// What may be taken later is owed: not a clear no, nor what may have arrived.
			if runs.Result(err).Is == runs.Failed {
				owed := h.Owed
				if owed == nil {
					owed = &Confirmations{Store: h.Store, Work: h.Work}
				}
				if err := owed.NotTaken(id); err != nil {
					log.Printf("waitlist submit: the confirmation of sign-up %s: %s", id, h.Work.Cleaned(err))
				}
			}
		}
	})
}

// appendPosition adds a position query param to a redirect URL.
func appendPosition(redirectURL string, position int) string {
	u, err := url.Parse(redirectURL)
	if err != nil {
		return redirectURL
	}
	q := u.Query()
	q.Set("position", strconv.Itoa(position))
	u.RawQuery = q.Encode()
	return u.String()
}
