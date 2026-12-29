package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/roles"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// "What happened next" of an open message, and "Try again" (design/phase-4-after-a-submit.md E4,
// E5, E7, E8). The words of each line are in internal/steps/told.go.

// happenedData is the section. It is not there for a message that nothing was done for.
type happenedData struct {
	Lines  []happenedLine
	Unread bool
}

type happenedLine struct {
	Icon, Title, Why, At string
	Done, Failed         bool
	// Again is the run that "Try again" asks for, or "": only of one that failed, whose step is
	// on, for whoever may.
	Again string
}

// lineTime is a time as the lines have it.
const lineTime = "Jan 2, 15:04"

var kindIcons = map[store.StepKind]string{
	store.StepEmail: "envelope-simple", store.StepSlack: "slack-logo", store.StepDiscord: "discord-logo", store.StepWebhook: "webhooks-logo",
}

// happened is what the page of a message says of its steps.
func (h *AdminHandler) happened(r *http.Request, message string) happenedData {
	all, err := h.Store.RunsOf(message)
	if err != nil {
		log.Printf("submission detail: steps of %s: %v", logline.ID(message), err)
		return happenedData{Unread: true}
	}
	now, may := h.Limits.Now(), h.Can(r, roles.Mark)
	var data happenedData
	for _, run := range all {
		stands := runs.StandsOf(run.Run, run.ClaimedUntil.After(now) && !run.ClaimedUntil.After(now.Add(store.FarAhead)))
		line := happenedLine{Icon: kindIcons[run.Kind], Title: runs.Title(run.Kind, stands), Done: stands == runs.StandsDone, Failed: run.State == store.RunFails}
		why := []string{}
		switch stands {
		case runs.StandsDone:
			why = append(why, runs.Reason(run.Run, h.Hosted))
		case runs.StandsNotDone:
			why = append(why, runs.Reason(run.Run, h.Hosted))
			line.Icon = "warning"
			if run.State == store.RunIsOut {
				line.Icon = "prohibit"
			}
		case runs.StandsAgain:
			why = append(why, runs.Reason(run.Run, h.Hosted))
			if run.NotBefore.After(now) {
				why = append(why, runs.TriedAgain+run.NotBefore.UTC().Format(lineTime))
			}
		case runs.StandsTried:
			why = append(why, runs.Trying)
		}
		// What its step is now, of one that was not left out for that very reason.
		if run.Why != store.WhyOff && run.Why != store.WhyRemoved {
			switch run.Step {
			case store.StepIsOff:
				why = append(why, runs.SwitchedOff)
			case store.StepIsGone:
				why = append(why, runs.NoLongerAStep)
			}
		}
		line.Why = sentences(why)
		if run.State != store.RunWaits && !run.At.IsZero() {
			line.At = run.At.UTC().Format(lineTime)
		}
		if may && run.State == store.RunFails && run.Step == store.StepIsOn {
			line.Again = run.ID
		}
		data.Lines = append(data.Lines, line)
	}
	return data
}

// sentences joins what is to be said under a title.
func sentences(all []string) string {
	said := []string{}
	for _, one := range all {
		if one != "" {
			said = append(said, one)
		}
	}
	return strings.Join(said, ". ")
}

// What is said after "Try again".
const (
	triedAgain   = "Tried again."
	alreadySent  = "It is being sent already."
	sentBefore   = "It was sent before."
	messageGone  = "This message is not in the inbox any more."
	notTriedAway = "That could not be done. Nothing was sent."
)

// TryAgain handles the button of a step that failed: one more try of that step, and of no
// other. It answers at once, and the try goes on beside it.
func (h *AdminHandler) TryAgain(w http.ResponseWriter, r *http.Request) {
	formID, subID, runID := chi.URLParam(r, "formID"), chi.URLParam(r, "subID"), chi.URLParam(r, "runID")
	if _, ok := h.readForm(w, r, formID); !ok {
		return
	}
	at := placeOf(r, fromPage)
	sub, err := h.Store.GetSubmission(subID)
	gone := errors.Is(err, store.ErrNotFound)
	switch {
	case err != nil && !gone:
		h.Broke(w, fmt.Errorf("try again, submission %s: %w", logline.ID(subID), err))
		return
	// One that was never there, one of another form, one that is held and one that was
	// deleted are answered alike, so that the answer says nothing of which it is.
	case gone || sub.FormID != formID || sub.IsHeld:
		h.NotFoundSaying(w, messageGone)
		return
	}
	back := h.Root + "/admin/forms/" + formID + "/submissions/" + subID + at.Query(fromPage)
	all, err := h.Store.RunsOf(subID)
	if err != nil {
		log.Printf("try again: steps of %s: %v", logline.ID(subID), err)
		h.tell(w, "error", notTriedAway)
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	for _, run := range all {
		if run.ID != runID {
			continue
		}
		h.again(w, run.Run)
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	h.NotFound(w, r)
}

// again has one run tried, and says what became of the press.
func (h *AdminHandler) again(w http.ResponseWriter, run store.Run) {
	// Noted before it waits again, so that a start after a stop finds it.
	defer noteTries(h.Limits)()
	mine, err := h.Store.AgainRun(run.ID, h.Limits.Now())
	switch {
	case err != nil:
		log.Printf("try again: submission %s: %v", logline.ID(run.SubmissionID), err)
		h.tell(w, "error", notTriedAway)
	case mine:
		h.tell(w, "success", triedAgain)
		h.Runner.Message(run.SubmissionID)
	case run.State == store.RunIsDone:
		h.tell(w, "success", sentBefore)
	default:
		h.tell(w, "success", alreadySent)
	}
}
