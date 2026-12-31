package handler

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/logline"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// "Who got it" of a form's freebie with "Send again", and "See the email" (form_freebie.go sets
// it up).

// giftsPerPage is how many lines one page of the list has.
const giftsPerPage = 100

// The made-up person of "See the email": an address at example.com reaches nobody.
const seenName, seenEmail = "Elif Demir", "elif@example.com"

// The tags of an email. Drawn are "email" and "email failed".
const (
	emailSent    = "email"
	emailWaits   = "email waits"
	emailFailed  = "email failed"
	emailNotSent = "email not sent"
)

// giftTag is one of the marks of how a person got it.
type giftTag struct {
	Text    string
	Warning bool
}

// giftLine is one line of "Who got it".
type giftLine struct {
	Name, Under, When string
	Tags              []giftTag
	Why               string // why the email did not go, or waits
	Again             string // the message that "Send again" sends for, "" where there is none
}

// giftPeopleData is recipients.html.
type giftPeopleData struct {
	PageData
	Form  store.Form
	Given string // what is given now, "" for nothing
	Lines []giftLine
	Pager Pagination
}

// giftButton is what the button of the email says: the preview and the email have the same.
func giftButton(f store.Freebie) string {
	if f.Link == "" {
		return "Download " + letter.Apart(f.Name)
	}
	return strings.TrimSpace("Open " + letter.Apart(f.Name))
}

// lineOf is how a line reads.
func (h *AdminHandler) lineOf(one store.GiftLine) giftLine {
	line := giftLine{Name: one.Name, Under: one.Email, When: one.At.UTC().Format(lineTime), Again: one.Again}
	switch {
	case one.Email == "" && one.Name == "":
		line.Name = runs.NoAddress
	case one.Email == "":
		line.Under = runs.NoAddress
	case one.Name == "":
		line.Name, line.Under = one.Email, ""
	}
	if one.OnPage {
		line.Tags = append(line.Tags, giftTag{Text: "page"})
	}
	run := one.Run
	switch {
	case run.ID == "" || run.Why == store.WhyNoAddress:
	// Left out since they had it by an earlier email.
	case run.State == store.RunIsDone || run.Why == store.WhyHasIt:
		line.Tags = append(line.Tags, giftTag{Text: emailSent})
	case run.State == store.RunWaits:
		line.Tags = append(line.Tags, giftTag{Text: emailWaits})
		if isClaimed(run, h.Limits.Now()) {
			line.Why = runs.Trying
		} else {
			line.Why = runs.Reason(run, h.Hosted)
		}
	case run.State == store.RunFails:
		line.Tags = append(line.Tags, giftTag{Text: emailFailed, Warning: true})
		line.Why = runs.Reason(run, h.Hosted)
	default:
		line.Tags = append(line.Tags, giftTag{Text: emailNotSent, Warning: true})
		line.Why = runs.Reason(run, h.Hosted)
	}
	return line
}

// FreebiePeople is "Who got it".
func (h *AdminHandler) FreebiePeople(w http.ResponseWriter, r *http.Request) {
	form, ok := h.readForm(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	given, err := h.Store.Freebie(form.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.Broke(w, fmt.Errorf("who got it of %s: %w", logline.ID(form.ID), err))
		return
	}
	pager := pageWithoutTotal(r)
	lines, more, err := h.Store.GiftLines(form.ID, (pager.Page-1)*giftsPerPage, giftsPerPage, h.Limits.Now())
	if err != nil {
		h.Broke(w, fmt.Errorf("who got it of %s: %w", logline.ID(form.ID), err))
		return
	}
	pager.HasNext = more
	data := giftPeopleData{PageData: h.Shell(w, r, form.Name, "forms"), Form: form, Given: given.Name, Pager: pager}
	if given.Name == "" && given.Link != "" {
		data.Given = linkSays(given.Link)
	}
	for _, one := range lines {
		data.Lines = append(data.Lines, h.lineOf(one))
	}
	h.Render(w, "recipients.html", data)
}

// FreebieAgain is "Send again" on a line: one try, with a new key.
func (h *AdminHandler) FreebieAgain(w http.ResponseWriter, r *http.Request) {
	form, ok := h.readForm(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	message := chi.URLParam(r, "message")
	back := h.Root + "/admin/forms/" + form.ID + freebieSection + "/recipients"
	// Noted before it waits again, so that a start after a stop finds it.
	defer noteTries(h.Limits)()
	_, sends, err := h.Store.SendFreebieAgain(form.ID, message, h.Limits.Now())
	switch {
	case err != nil:
		log.Printf("freebie: send again, submission %s: %v", logline.ID(message), err)
		h.tell(w, "error", notTriedAway)
	case sends:
		h.tell(w, "success", triedAgain)
		h.Runner.Message(message)
	case !h.whyNotAgain(w, form.ID, message):
		h.NotFoundSaying(w, messageGone)
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// whyNotAgain says why a press sent nothing, by what is so now. It says nothing and returns false
// where the form has no such message in its inbox.
func (h *AdminHandler) whyNotAgain(w http.ResponseWriter, form, message string) (there bool) {
	sub, err := h.Store.GetSubmission(message)
	if errors.Is(err, store.ErrNotFound) || err == nil && (sub.IsHeld || sub.FormID != form) {
		return false
	}
	var all []store.RunNow
	if err == nil {
		all, err = h.Store.RunsOf(message)
	}
	if err != nil {
		log.Printf("freebie: what became of submission %s: %v", logline.ID(message), err)
		h.tell(w, "error", notTriedAway)
		return true
	}
	for _, one := range all {
		switch {
		case one.Kind != store.StepFreebie:
		case one.State == store.RunIsDone:
			h.tell(w, "success", sentBefore)
			return true
		case one.State == store.RunWaits:
			h.tell(w, "success", alreadySent)
			return true
		}
	}
	h.tell(w, "error", nothingSent)
	return true
}

// FreebieEmail is "See the email": the email of what is saved, as a visitor would get it, to a
// made-up person. Its button leads to the page of thanks without a key, so it gives nothing, and
// nothing is sent or noted.
func (h *AdminHandler) FreebieEmail(w http.ResponseWriter, r *http.Request) {
	form, ok := h.readForm(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	given, err := h.Store.Freebie(form.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
		return
	case err != nil:
		h.Broke(w, fmt.Errorf("see the email of %s: %w", logline.ID(form.ID), err))
		return
	}
	brand := form.Name
	if of, is := h.Letters.(BrandNamer); is {
		if name, err := of.Brand(); err == nil {
			brand = name
		} else {
			log.Printf("see the email of %s: whose it is: %v", logline.ID(form.ID), err)
		}
	}
	_, l := letter.ForFreebie(brand, form.Name, given.Subject, given.Text,
		letter.Link{Text: giftButton(given), URL: strings.TrimSuffix(letter.GiftAt(h.BaseURL, form.ID, ""), "/")},
		letter.Person{Name: seenName, Email: seenEmail})
	if h.Sign != nil {
		h.Sign(&l)
	}
	_, page, err := letter.Render(l)
	if err != nil {
		h.Broke(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if _, err := io.WriteString(w, page); err != nil {
		log.Printf("see the email of %s: %v", logline.ID(form.ID), err)
	}
}
