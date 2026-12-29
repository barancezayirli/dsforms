package handler

import (
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"github.com/barancezayirli/formward/internal/store"
)

// The words of the pages of what happens after a submit (form_steps.go, form_step_edit.go), kept in
// one place. Those that no drawing has are marked "not drawn".

const (
	stepGone      = "This action is no longer there" // not drawn
	actionRemoved = "Action removed."                // not drawn
	stepsUnread   = "The actions can't be read right now. Try again."

	inList     = "Already in the list"
	stepsFull  = "This form has 10 actions, and can have no more. Remove one to add another." // not drawn
	pageTwice  = "Already in the list. A form shows one page."                                // not drawn
	basicsFull = "This form has 10 actions. Remove one to add an address."                    // not drawn
	unsavedYet = "Not saved yet. Press Save action to keep it."                               // not drawn

	addressChanged = "This address was changed in the meantime. "                         // not drawn; only of a page that said what it showed
	addressAgain   = "Nothing was saved. Press Save changes again to use what you typed." // not drawn
	addressNow     = "It is %s now. "                                                     // not drawn
	addressGone    = "It is empty now. "                                                  // not drawn

	noAddressTyped = "Type the address."                                                            // not drawn
	noEmailTyped   = "Type an email address."                                                       // not drawn
	noPageTyped    = "Type the address of your page."                                               // not drawn
	noHTTPS        = "Start the address with https://"                                              // drawn
	notWebAddress  = "This is not a web address. It starts with https:// and names a server."       // not drawn
	insideAddress  = "This address is inside a private network, so it can't be used."               // not drawn
	notAPage       = "Type a full address that starts with https://, or a path that starts with /." // not drawn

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

	removeTitle = "Remove this action?"                                           // not drawn
	removeAsks  = "New messages will not run it. What it has already done stays." // not drawn
	removePage  = "Visitors will land on our thank-you page."                     // not drawn

	visitorsLand = "Visitors land on our thank-you page. To send them to a page of your own, set it first."
	oursPage     = "Our thank-you page"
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
	if kind == store.StepEmail {
		failed = "was not sent"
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
