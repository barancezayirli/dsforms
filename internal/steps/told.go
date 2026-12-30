package steps

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/barancezayirli/formward/internal/store"
)

// Every word that says what a step did, for the page of a message and for an agent alike
// (design/phase-4-after-a-submit.md E4, E14).

// Stands is where a run is for whoever reads of it.
type Stands int

const (
	StandsDone    Stands = iota
	StandsNotDone        // it failed or was left out
	StandsOnWay          // it waits for its first try
	StandsTried          // somebody is at it, or it is due for a try that nobody noted a reason for
	StandsAgain          // a try failed, and another one comes
)

// StandsOf says where a run is, given whether somebody is at it.
func StandsOf(run store.Run, claimed bool) Stands {
	switch {
	case run.State == store.RunIsDone:
		return StandsDone
	case run.State != store.RunWaits:
		return StandsNotDone
	case claimed || run.Tries > 0 && run.Said == "":
		return StandsTried
	case run.Tries > 0:
		return StandsAgain
	}
	return StandsOnWay
}

// titles are what a line is called, by the kind of its step and where it stands.
var titles = map[store.StepKind][5]string{
	store.StepEmail:    {"Email sent", "Email not sent", "Email is on its way", "Email is on its way", "Email not sent yet"},
	store.StepSlack:    {"Posted to Slack", "Not posted to Slack", "On its way to Slack", "On its way to Slack", "Not posted to Slack yet"},
	store.StepDiscord:  {"Posted to Discord", "Not posted to Discord", "On its way to Discord", "On its way to Discord", "Not posted to Discord yet"},
	store.StepWaitlist: {"On the waitlist", "Waitlist step not done", "On its way to the waitlist", "On its way to the waitlist", "Waitlist step not done yet"},
	store.StepWebhook:  {"Sent to your webhook", "Not sent to your webhook", "On its way to your webhook", "On its way to your webhook", "Not sent to your webhook yet"},
	store.StepTwenty:   {"Saved in Twenty", "Not saved in Twenty", "On its way to Twenty", "On its way to Twenty", "Not saved in Twenty yet"},
	store.StepFreebie:  {"Freebie sent", "Freebie not sent", "Freebie not sent yet", "Freebie not sent yet", "Freebie not sent yet"},
}

// Name is what a step of a kind is called.
func Name(kind store.StepKind) string {
	if name := map[store.StepKind]string{store.StepEmail: "Email", store.StepSlack: "Slack", store.StepDiscord: "Discord", store.StepWaitlist: "Waitlist", store.StepWebhook: "Webhook", store.StepTwenty: "Twenty", store.StepFreebie: "Freebie"}[kind]; name != "" {
		return name
	}
	return "Step"
}

// Title is the first words of a line.
func Title(kind store.StepKind, stands Stands) string {
	of, known := titles[kind]
	if !known {
		of = [5]string{"Step done", "Step not done", "Step waits", "Step waits", "Step not done yet"}
	}
	return of[stands]
}

const (
	// Trying is under a line whose step somebody is at, and Waiting under one that is due for a
	// try that nobody is at.
	Trying  = "Trying now"
	Waiting = "Waits to be tried"
	// AskedToWait is under a line that waits because Twenty asked for a pause (RunFailed); not
	// drawn.
	AskedToWait = "Twenty asked us to wait. We go on by ourselves."
	// NextTry is before the time of the next try.
	NextTry = "Next try at "
	// SwitchedOff and NoLongerAStep are said of a step that is not on any more.
	SwitchedOff = "Switched off"
	// NoAddress is said of a freebie that no email could take to its person.
	NoAddress     = "No address"
	NoLongerAStep = "No longer a step of this form"
)

// Reason is why a run is not done, or what is to be said of one that is, in one short sentence
// of our own, or "". On the hosted service it speaks of no server.
func Reason(run store.Run, hosted bool) string {
	said := run.Said
	switch {
	case run.State == store.RunIsDone:
		switch said {
		case SaidSent:
			return ""
		case SaidSentOn:
			return "The address sent it on elsewhere, so it may not have arrived"
		}
		return said
	case run.Why == store.WhyOld:
		return "It is from before an update, and was too old to send"
	case run.Why == store.WhyCopy:
		return "It was waiting when a backup was restored"
	case run.State == store.RunIsOut:
		return leftOut(run.Kind, run.Why, hosted)
	case said == "" && run.State == store.RunFails:
		return cmp.Or(map[store.Why]string{store.WhyRefused: "It was refused", store.WhyTries: "Each try failed"}[run.Why], "It was not taken")
	case said == SaidMailRefused && hosted:
		return "The email was refused"
	case said == SaidLoginRefused && hosted:
		return saidNotTaken
	}
	said = strings.TrimPrefix(said, "send webhook: ")
	if status, is := strings.CutPrefix(said, "status "); is {
		return fmt.Sprintf("It answered with status %s", status)
	}
	if said == "" {
		return ""
	}
	return strings.ToUpper(said[:1]) + said[1:]
}

func leftOut(kind store.StepKind, why store.Why, hosted bool) string {
	switch why {
	case store.WhyOff:
		return SwitchedOff
	case store.WhyRemoved:
		return NoLongerAStep
	case store.WhyUntagged:
		return "The tag was removed"
	case store.WhyOtherTag:
		return "The step is for another tag now"
	case store.WhyNoServer:
		if hosted {
			return "Email is not set up"
		}
		return "No mail server is set up"
	case store.WhyPlan:
		return "Not in your plan"
	case store.WhyUsedUp:
		return "This month's emails are used up"
	case store.WhyNotAgreed:
		return "The address has not been confirmed yet"
	case store.WhySaidNo:
		return "The address said no to these emails"
	case store.WhySpam:
		return "It was spam"
	case store.WhyNoAddress:
		if kind == store.StepWaitlist {
			return "No email address"
		}
		return NoAddress
	case store.WhyLeft:
		return "Left the list"
	case store.WhyTakenOff:
		return "Removed from the list"
	case store.WhyDay:
		return "No more emails to this address today"
	case store.WhyHasIt:
		return "They have it already"
	case store.WhyGone:
		return "It is no longer given"
	case "": // a line of who got a freebie that says no more than that it was not sent
		return ""
	}
	return "Nothing here does this step"
}
