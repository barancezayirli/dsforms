package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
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
	// on, for whoever may, and whose tag, where a tag made it, is still there.
	Again, Name string
}

// lineTime is a time as the lines have it.
const lineTime = "Jan 2, 15:04"

var kindIcons = map[store.StepKind]string{
	store.StepEmail: "envelope-simple", store.StepSlack: "slack-logo", store.StepDiscord: "discord-logo", store.StepWaitlist: "users-three", store.StepWebhook: "webhooks-logo",
	store.StepTwenty: "user-plus", store.StepFreebie: "package",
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
	// Asked once, however many emails are still to be tried.
	noEmail := sync.OnceValues(h.noEmail)
	for _, run := range all {
		claimed := isClaimed(run.Run, now)
		stands := runs.StandsOf(run.Run, claimed)
		// An email that nobody is at yet is promised only where the plan has one for it, and
		// reads at once as it will after the try where it has none. One that is being sent may
		// be counted already, so the plan is not asked about it.
		unsure := false
		if (run.Kind == store.StepEmail || run.Kind == store.StepFreebie) && run.Step == store.StepIsOn && !claimed && (stands == runs.StandsOnWay || stands == runs.StandsTried) {
			why, known := noEmail()
			if unsure = !known; why != "" {
				run.State, run.Why = store.RunIsOut, why
				stands = runs.StandsOf(run.Run, claimed)
			}
		}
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
				why = append(why, runs.NextTry+run.NotBefore.UTC().Format(lineTime))
			}
		case runs.StandsTried:
			if claimed {
				why = append(why, runs.Trying)
			} else {
				why = append(why, runs.Waiting)
			}
		}
		// That it was put off says more than how its tries stand, as long as nobody is at it.
		if run.Kind == store.StepTwenty && run.State == store.RunWaits && run.Why == store.WhyPutOff && !claimed && run.Step == store.StepIsOn {
			why = []string{runs.AskedToWait}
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
		if unsure { // nothing is said of whether it goes
			line.Title, why = runs.Name(run.Kind), []string{runs.Waiting}
		}
		line.Why = sentences(why)
		if run.State != store.RunWaits && !run.At.IsZero() {
			line.At = run.At.UTC().Format(lineTime)
		}
		// That of a freebie is sent again from "Who got it".
		if may && run.State == store.RunFails && run.Step == store.StepIsOn && run.Kind != store.StepFreebie && !run.TagGone {
			line.Again, line.Name = run.ID, runs.Name(run.Kind)
		}
		data.Lines = append(data.Lines, line)
	}
	// A message that got a freebie with no address has no run of an email.
	if !slices.ContainsFunc(all, func(run store.RunNow) bool { return run.Kind == store.StepFreebie }) {
		gift, err := h.Store.GiftOf(message)
		switch {
		case errors.Is(err, store.ErrNotFound):
		case logged("submission detail: the gift of a message", err):
			data.Unread = true
		case sender.Blank(gift.Email):
			data.Lines = append(data.Lines, happenedLine{Icon: "prohibit", Title: runs.Title(store.StepFreebie, runs.StandsNotDone), Why: sentences([]string{runs.NoAddress})})
		}
	}
	return data
}

// noEmail is why the plan has no email to send now, or "" where it has one. known is false
// where that can't be read. An install has no plan.
func (h *AdminHandler) noEmail() (why store.Why, known bool) {
	if isNil(h.Plan) {
		return "", true
	}
	room, err := h.Plan.Room(plan.Emails)
	switch {
	case logged("emails: the count", err):
		return "", false
	case !room.Full():
		return "", true
	case room.Of == 0:
		return store.WhyPlan, true
	}
	return store.WhyUsedUp, true
}

// isClaimed says that somebody is at a run at a moment: a claim that ran out is nobody's, and
// so is one of a clock that was wrong.
func isClaimed(run store.Run, now time.Time) bool {
	return run.ClaimedUntil.After(now) && !run.ClaimedUntil.After(now.Add(store.FarAhead))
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
	triedAgain     = "Tried again."
	alreadySent    = "It is being sent already."
	sentBefore     = "It was sent before."
	messageGone    = "This message is not in the inbox any more."
	stepSwitched   = "This step is switched off. Nothing was sent."
	stepRemoved    = "This step was removed. Nothing was sent."
	notTriedAway   = "That could not be done. Nothing was sent."
	nothingSent    = "Nothing was sent."
	triedAndFailed = "It was tried just now and failed."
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
	run, found := runOf(all, runID)
	if !found {
		h.NotFound(w, r)
		return
	}
	if !h.again(w, run.Run) {
		h.NotFoundSaying(w, messageGone)
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func runOf(all []store.RunNow, id string) (store.RunNow, bool) {
	i := slices.IndexFunc(all, func(one store.RunNow) bool { return one.ID == id })
	if i < 0 {
		return store.RunNow{}, false
	}
	return all[i], true
}

// again has one run tried, and says what became of the press. It says nothing and returns false
// where the message left the inbox since it was read.
func (h *AdminHandler) again(w http.ResponseWriter, run store.Run) (there bool) {
	// Noted before it waits again, so that a start after a stop finds it.
	defer noteTries(h.Limits)()
	mine, err := h.Store.AgainRun(run.ID, h.Limits.Now())
	if err == nil && mine {
		h.tell(w, "success", triedAgain)
		h.Runner.Message(run.SubmissionID)
		return true
	}
	if err == nil {
		return h.whyNot(w, run)
	}
	log.Printf("try again: submission %s: %v", logline.ID(run.SubmissionID), err)
	h.tell(w, "error", notTriedAway)
	return true
}

// whyNot says why a press noted nothing, by what is so now and not by what was read before.
func (h *AdminHandler) whyNot(w http.ResponseWriter, run store.Run) (there bool) {
	sub, err := h.Store.GetSubmission(run.SubmissionID)
	if errors.Is(err, store.ErrNotFound) || err == nil && sub.IsHeld {
		return false
	}
	var all []store.RunNow
	if err == nil {
		all, err = h.Store.RunsOf(run.SubmissionID)
	}
	now, found := runOf(all, run.ID)
	if err != nil || !found {
		log.Printf("try again: what became of submission %s: %v", logline.ID(run.SubmissionID), err)
		h.tell(w, "error", notTriedAway)
		return true
	}
	// One that waits and that nobody is at is left out when its time comes, where its step is
	// not on.
	over := now.State != store.RunWaits || !isClaimed(now.Run, h.Limits.Now())
	switch {
	case now.State == store.RunIsDone:
		h.tell(w, "success", sentBefore)
	case over && now.Step == store.StepIsOff:
		h.tell(w, "error", stepSwitched)
	case over && now.Step == store.StepIsGone:
		h.tell(w, "error", stepRemoved)
	case now.State == store.RunWaits:
		h.tell(w, "success", alreadySent)
	// Somebody else's try, which ended before this was read.
	case now.State == store.RunFails && now.Tries > run.Tries:
		h.tell(w, "error", triedAndFailed)
	case now.State == store.RunFails, now.State == store.RunIsOut:
		h.tell(w, "error", nothingSent)
	}
	return true
}
