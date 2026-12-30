package handler

import (
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
)

// The words of the pages of what happens after a submit (form_steps.go, form_step_edit.go), kept in
// one place. Those that no drawing has are marked "not drawn".

const (
	stepGone      = "This action is no longer there" // not drawn
	actionRemoved = "Action removed."                // not drawn
	stepsUnread   = "The actions can't be read right now. Try again."

	inList     = "Already in the list"
	stepsFull  = setup.StepsFull
	pageTwice  = setup.PageTwice
	unsavedYet = "Not saved yet. Press Save action to keep it." // not drawn

	addressChanged = "This address was changed in the meantime. "                         // not drawn; only of a page that said what it showed
	addressAgain   = "Nothing was saved. Press Save changes again to use what you typed." // not drawn
	addressNow     = "It is %s now."                                                      // not drawn
	addressGone    = "It is empty now. "                                                  // not drawn

	noHTTPS       = setup.NoHTTPS
	notWebAddress = setup.NotWebAddress
	insideAddress = setup.InsideAddress
	notAPage      = setup.NotAPage

	testArrived  = "The test arrived. The address answered in %.1f seconds."
	testSentOn   = "The test arrived. The address answered by sending us on, so check that the message arrived."
	testNotThere = "The test did not arrive. "
	checkAgain   = " Check it and try again."
	answeredWith = "The address answered %d%s."
	hostedMoved  = "It answered with status %d."
	unreachable  = "The address could not be reached."
	movedSays    = "It says that the address has moved; put the new one here." // not drawn

	mailTested    = "The test email was sent to %s."                                                            // not drawn
	mailNoServer  = "No mail server is set up, so no test can be sent."                                         // not drawn
	mailNotAgreed = "This address has not said yes yet, so it gets no test. Save the action to send it a link." // not drawn
	mailSaidNo    = "This address said no to these emails, so it gets no test."                                 // not drawn
	mailUsedUp    = "The emails of this month are used up, so no test was sent."                                // not drawn
	mailNoPlan    = "Your plan sends no emails, so no test was sent."                                           // not drawn
	mailHeld      = "The test can't be sent right now. Try again."                                              // not drawn
	mailUnsure    = "The mail server did not say whether it took the test. Check the inbox."                    // not drawn
	mailRefused   = "The mail server did not take it. Check the address and try again."                         // not drawn

	removeTitle   = "Remove this action?" // not drawn
	removeWaiting = "Nothing was sent there."
	removeAsks    = "New messages will not run it. What it has already done stays." // not drawn
	removePage    = "Visitors will land on our thank-you page."                     // not drawn

	visitorsLand = "Visitors land on our thank-you page. To send them to a page of your own, set it first."
	oursPage     = setup.OursPage
)

// The words of a step that waits for a person (form_step_waits.go, form_freebie_waits.go). Those
// that no drawing has are marked "not drawn".
const (
	agentAdded = "An agent added an action that sends messages to a new place. Nothing goes there until you turn it on."
	lookAtIt   = "Look at it"

	waitsEvery        = "Do you know this address? Whoever owns it gets every new message."
	waitsForOthers    = "Nothing goes there yet. An owner or an admin of your organization can turn it on."
	waitsTagged       = "Do you know this address? Whoever owns it gets each message that is given the tag." // not drawn
	waitsPage         = "Do you know this page? Visitors are sent there after a submit."                     // not drawn
	waitsList         = "Nobody is added to it until you turn it on."                                        // not drawn
	waitsTwenty       = "Nothing is saved in Twenty until you turn it on."                                   // not drawn
	sendsEvery        = "Every new message, with all its fields"
	sendsTagged       = "Each message that is given the tag %s, with all its fields" // not drawn
	sendsVisitors     = "Nothing. Visitors are sent there."                          // not drawn
	sendsPerson       = "The person who wrote is added to it."                       // not drawn
	sendsRowsTagged   = "%s, when a message gets the tag %s."                        // not drawn
	sendsPersonTagged = "The person who wrote, once their message gets the tag %s."  // not drawn

	hasOtherLetters = "It has letters other than a to z: "

	onEvery     = "It is on. New messages go to %s from now on."
	onTagged    = "It is on. A message goes to %s when it is given the tag %s."              // not drawn
	onNow       = "It is on."                                                                // not drawn alone
	onPage      = "It is on. Visitors are sent there from now on."                           // not drawn
	stepChanged = "This action was changed in the meantime. Check it before you turn it on." // not drawn

	linkWaitsSays = "Do you know this link? Nobody gets it until you turn it on."                           // not drawn
	linkIsOn      = "It is on. Visitors get this link from now on."                                         // not drawn
	linkChanged   = "This link or its email was changed in the meantime. Check both before you turn it on." // not drawn
	linkDropped   = "Link removed."                                                                         // not drawn
	dropTitle     = "Remove this link?"                                                                     // not drawn
	dropAsksEmpty = "The link that waits is taken away. The form gives nothing until you add a freebie."
	goesToo       = "The link that waits is taken away too."
	dropAsks      = "The link that waits is taken away. What the form gives now stays." // not drawn
)

// The words of the pages of Twenty (twenty_page.go, twenty_step.go). Those that no drawing has
// are marked "not drawn".
const (
	twentyTitle     = "Twenty"
	connectedNow    = "Connected to Twenty."
	goneMeanwhile   = "Twenty was disconnected meanwhile. Connect it again."
	cloudOfTwenty   = "https://api.twenty.com"
	disconnected    = "Twenty is disconnected."                                                          // not drawn
	disconnectTitle = "Disconnect Twenty?"                                                               // not drawn
	disconnectAsks  = "The key is deleted."                                                              // not drawn
	disconnectKeeps = " These forms keep their step, which saves nobody until you connect again: %s."    // not drawn
	noTwentyAddress = "Type the address of your Twenty."                                                 // not drawn
	noTwentyKey     = "Type the API key."                                                                // not drawn
	notAKey         = "This is not an API key. Copy it again from Twenty."                               // not drawn
	keyNotTaken     = "Twenty does not take this key. Make a new one and paste it here."                 // not drawn
	noTwentyThere   = "No Twenty answered at this address. Twenty's own cloud is " + cloudOfTwenty + "." // not drawn
	tooOld          = "This Twenty is %s. Formward needs %s or newer."                                   // not drawn
	mayNotSee       = "This key may not see %s. Give its role that right, or use another key."           // not drawn
	slowedDown      = "Twenty asks to slow down. Try again in a minute."                                 // not drawn
	missedOne       = "%d message was not saved."                                                        // not drawn
	missedMany      = "%d messages were not saved."                                                      // not drawn
	tryMissedOne    = "Try %d message again"                                                             // not drawn
	tryMissedMany   = "Try %d messages again"                                                            // not drawn
	triesNow        = "Trying again."                                                                    // not drawn
	noneToTry       = "Nothing was left to try."                                                         // not drawn
	lostNotice      = ". New people are not saved until you connect again. Nothing is lost: try the messages again after it."
	fieldsChanged   = "The form has other fields by now. Nothing was saved." // not drawn
	// What is said at the choices where some are left out. The second is not drawn.
	moreOfTwenty     = "Your Twenty has more fields than fit here. The first %d are shown."
	moreOfTheForm    = "This form has more fields than fit here. The first %d are shown."
	fieldGoneForm    = "The form no longer has “%s”."                                    // not drawn
	fieldGoneThere   = "%s is gone from Twenty. Choose another place for it."            // not drawn
	twentyAway       = "Twenty did not answer. Try again."                               // not drawn
	twentyTestWorked = "Twenty answers, the key holds, and the chosen fields are there." // not drawn
	doNotSaveWords   = "Do not save"
)

// pageHint is what stands under the address of a page.
const pageHint = template.HTML(`Other pages of the same site are allowed too, with <code>_redirect</code> in your form.`)

// stepLooks is what the pages of a kind of step have beside its KindPage: its icon, its name in
// the list, the label of its field, what stands in the empty field and under it, and what is said
// of it when it fails. The list and the pages read it, and nothing else.
type stepLook struct {
	icon, row, label, placeholder, subject string
	hint                                   template.HTML
	// choices is set where the target is picked among what there is, and not typed.
	choices *stepChoosing
}

var stepLooks = map[store.StepKind]stepLook{
	store.StepEmail:    {icon: "envelope", row: "Send me an email", label: "To", subject: "The email"},
	store.StepSlack:    {icon: "slack-logo", label: "Webhook address", placeholder: "https://hooks.slack.com/services/...", subject: "Slack", hint: "In Slack: make an app at api.slack.com/apps, turn on Incoming Webhooks, add one to a channel, and copy its address."}, // hint not drawn
	store.StepTwenty:   {icon: "user-plus", row: "Save the person in Twenty", subject: "Twenty"},
	store.StepDiscord:  {icon: "discord-logo", label: "Webhook address", placeholder: "https://discord.com/api/webhooks/...", subject: "Discord", hint: "In Discord: channel settings, then Integrations."},
	store.StepWaitlist: {icon: "users-three", label: "Waitlist", subject: "The waitlist", hint: "The person gets a position, and that list's confirmation email.", choices: &waitlistChoices},
	store.StepWebhook:  {icon: "webhooks-logo", label: "Address", subject: "The webhook", hint: "We send each message there as JSON."},
	store.StepPage:     {icon: "arrow-right", label: "Address", hint: pageHint},
}

// failingWords is what the notice above the list says of a step that fails, not drawn but for
// Twenty's, and the words of its link.
func failingWords(kind store.StepKind, count int) (says, link string) {
	subject := stepLooks[kind].subject
	failed := "failed" // whether or not anything answered
	switch kind {
	case store.StepEmail:
		failed = "was not sent"
	case store.StepTwenty:
		failed = "did not answer"
	}
	if count == 1 {
		says = fmt.Sprintf("%s %s for the last message. You can try it again on that message.", subject, failed)
	} else {
		says = fmt.Sprintf("%s %s for the last %d messages. You can try them again on each message.", subject, failed, count)
	}
	link = subject
	if rest, ok := strings.CutPrefix(subject, "The "); ok {
		link = "the " + rest
	}
	return says, "Check " + link
}

// statusWords is how the answer with a number is named, not drawn but for 404.
func statusWords(code int) string {
	text := ""
	if name := http.StatusText(code); name != "" {
		text = ", " + strings.ToLower(name)
	}
	return fmt.Sprintf(answeredWith, code, text)
}

// moveName and switchName are what a button of a step in the list is called, each row by its own.
func moveName(way, title string, n int) string {
	return fmt.Sprintf("Move %s %s, action %d", way, title, n)
}
func switchName(title string, n int) string { return fmt.Sprintf("Run %s, action %d", title, n) }
