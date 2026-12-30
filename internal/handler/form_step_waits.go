package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
)

// A step that an agent added waits until a person turns it on: its page, and the press. Whoever
// may change forms sees the whole address, and turns on the very step that they were shown.
// Whoever may only read the form sees what the list says of a step that is on, and of an email
// or a page no address at all, as the list says those whole.

// stepWaitsData is form_step_waits.html.
type stepWaitsData struct {
	PageData
	Form   store.Form
	StepID string
	Kind   KindPage
	// Box says that the plan has no such step, Says what there is to know before it is turned on.
	Box   map[string]any
	Says  string
	Facts []stepFact
	// May is set for whoever may change the form, CanTurnOn where it can be turned on as it is.
	May, CanTurnOn bool
	Shown          string // what "Turn it on" sends back: the step as it stands on the page
	RemoveText     string
}

// stepFact is one line of what the page says of the step.
type stepFact struct {
	Name, Value string
	Address     bool   // it is where the step leads, which stands out
	Under       string // a line under it
}

// ListAddress is the list.
func (d stepWaitsData) ListAddress() string {
	return d.Root + "/admin/forms/" + d.Form.ID + afterSection
}

// shownAs tells one step from another by all that it would do once it is on.
func shownAs(step store.Step) string {
	return hashed(string(step.Kind), step.Target, step.OnlyTag, fmt.Sprint(step.Fields))
}

// hashed is another text for every other one of these, in signs that a browser sends as they are.
func hashed(texts ...string) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%q", texts))
	return hex.EncodeToString(sum[:])
}

// waitsAt is the address of the page of a step that waits.
func (h *AdminHandler) waitsAt(step store.Step) string {
	return h.Root + "/admin/forms/" + step.FormID + afterSection + "/" + step.ID + "/turn-on"
}

// ownStep is theStep for a press on the pages of a step that is on or off. One that waits is led to
// its own page, and nothing else is done with it.
func (h *AdminHandler) ownStep(w http.ResponseWriter, r *http.Request) (store.Form, store.Step, bool) {
	form, step, ok := h.theStep(w, r)
	if ok && step.Waits {
		http.Redirect(w, r, h.waitsAt(step), http.StatusFound)
		return store.Form{}, store.Step{}, false
	}
	return form, step, ok
}

// WaitingStep shows a step that waits.
func (h *AdminHandler) WaitingStep(w http.ResponseWriter, r *http.Request) {
	form, step, ok := h.theStep(w, r)
	if !ok {
		return
	}
	if !step.Waits {
		to := h.Root + "/admin/forms/" + form.ID
		if h.Can(r, roles.Forms) {
			to += afterSection + "/" + step.ID
		}
		http.Redirect(w, r, to, http.StatusFound)
		return
	}
	kind, ok := StepPage(step.Kind)
	if !ok {
		h.NotFound(w, r)
		return
	}
	h.Render(w, "form_step_waits.html", h.waitingData(w, r, form, kind, step))
}

// waitingData is that page.
func (h *AdminHandler) waitingData(w http.ResponseWriter, r *http.Request, form store.Form, kind KindPage, step store.Step) stepWaitsData {
	data := stepWaitsData{PageData: h.Shell(w, r, kind.Title, "forms"), Form: form, StepID: step.ID, Kind: kind,
		May: h.Can(r, roles.Forms), RemoveText: removeQuestion(step).Text}
	data.Bar, data.CanTurnOn = form.Name, data.May
	to := h.leadsTo(&data, step)
	data.Says = waitingSays(step, data.May)
	if to != "" {
		data.Facts = []stepFact{{Name: "Goes to", Value: to, Address: true}}
		if step.Kind == store.StepEmail {
			data.Facts[0].Under = otherLetters(step.Target)
		}
	}
	data.Facts = append(data.Facts, []stepFact{
		{Name: "What is sent", Value: whatIsSent(step)},
		{Name: "Added by", Value: step.AddedBy},
		{Name: "When", Value: step.AddedAt.UTC().Format(lineTime)},
	}...)
	if step.Kind == store.StepTwenty {
		box, closed := h.twentyBox(r)
		data.Box = box
		if closed {
			data.CanTurnOn = false
		}
	}
	if data.CanTurnOn {
		data.Shown = shownAs(step)
	}
	return data
}

// leadsTo is where the step leads, for this reader; "" where they are not told.
func (h *AdminHandler) leadsTo(data *stepWaitsData, step store.Step) string {
	switch step.Kind {
	case store.StepTwenty:
		return "Twenty"
	case store.StepPage:
		if step.Target == "" {
			return oursPage
		}
	case store.StepWaitlist:
		lists, err := h.waitlists()
		if err != nil {
			log.Printf("steps: a step that waits: %v", err)
			data.Degraded, data.CanTurnOn = true, false
			return "A waitlist"
		}
		for _, one := range lists {
			if one.ID == step.Target {
				return one.Name
			}
		}
		data.CanTurnOn = false
		return waitlistChoices.GoneRow
	}
	if data.May {
		return readableTarget(step)
	}
	if step.Kind == store.StepEmail || step.Kind == store.StepPage {
		return ""
	}
	return setup.Says(step)
}

// waitingSays is what stands above the facts.
func waitingSays(step store.Step, may bool) string {
	switch {
	case !may:
		return waitsForOthers
	case step.Kind == store.StepTwenty:
		return waitsTwenty
	case step.Kind == store.StepWaitlist:
		return waitsList
	case step.Kind == store.StepPage:
		return waitsPage
	case step.OnlyTag != "":
		return waitsTagged
	}
	return waitsEvery
}

// whatIsSent says what goes there once it is on.
func whatIsSent(step store.Step) string {
	tagged := step.OnlyTag != ""
	switch step.Kind {
	case store.StepPage:
		return sendsVisitors
	case store.StepWaitlist:
		if tagged {
			return fmt.Sprintf(sendsPersonTagged, step.OnlyTag)
		}
		return sendsPerson
	case store.StepTwenty:
		var rows string
		for i, row := range step.Fields.Rows() {
			if i > 0 {
				rows += ", "
			}
			rows += row.From + " to " + row.Called()
		}
		if tagged {
			return fmt.Sprintf(sendsRowsTagged, rows, step.OnlyTag)
		}
		return rows
	}
	if tagged {
		return fmt.Sprintf(sendsTagged, step.OnlyTag)
	}
	return sendsEvery
}

// TurnOnStep is "Turn it on": on as it was shown, or not at all.
func (h *AdminHandler) TurnOnStep(w http.ResponseWriter, r *http.Request) {
	form, step, ok := h.theStep(w, r)
	if !ok {
		return
	}
	if !step.Waits { // somebody else was first
		h.toList(w, r, form.ID)
		return
	}
	again := func(kind, says string) {
		h.tell(w, kind, says)
		http.Redirect(w, r, h.waitsAt(step), http.StatusFound)
	}
	if r.PostFormValue("shown") != shownAs(step) {
		again(refusedNotice, stepChanged)
		return
	}
	if step.Kind == store.StepTwenty {
		if _, closed := h.twentyBox(r); closed {
			http.Redirect(w, r, h.waitsAt(step), http.StatusFound)
			return
		}
	}
	turned, err := h.Store.TurnOn(step)
	switch {
	case errors.Is(err, store.ErrStepChanged):
		again(refusedNotice, stepChanged)
	case errors.Is(err, store.ErrNotFound):
		h.gone(w, r, form.ID)
	case err != nil:
		log.Printf("steps: turn on step %s of form %s: %v", logline.ID(step.ID), logline.ID(form.ID), err)
		again("error", notSaved)
	default:
		if turned {
			address := ""
			if step.Kind == store.StepEmail {
				address = step.Target
			}
			h.tellSaved(w, r, h.isOn(step), address)
		}
		h.toList(w, r, form.ID)
	}
}

// isOn is what is said of a step that was just turned on. Of an address that still has to say yes
// nothing is promised.
func (h *AdminHandler) isOn(step store.Step) string {
	to := readableTarget(step)
	switch step.Kind {
	case store.StepSlack, store.StepDiscord, store.StepWebhook:
		u, err := url.Parse(to)
		if err != nil || u.Hostname() == "" {
			return onNow
		}
		to = u.Hostname()
	case store.StepEmail:
		if h.Consents != nil {
			of, err := h.Consents.Of(step.Target)
			if logged("steps: an address that was turned on", err) || of.Needed {
				return onNow
			}
		}
	case store.StepPage:
		return onPage
	default:
		return onNow
	}
	said := fmt.Sprintf(onEvery, to)
	if step.OnlyTag != "" {
		said = fmt.Sprintf(onTagged, to, step.OnlyTag)
	}
	if step.Kind == store.StepEmail {
		return withLetters(said, step.Target)
	}
	return said
}
