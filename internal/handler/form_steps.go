package handler

import (
	"cmp"
	"fmt"
	"log"
	"net/url"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
)

// KindPage is what a kind of step is on the pages: the words where one is picked, and what its
// own page can do.
type KindPage struct {
	Kind        store.StepKind
	Title, Hint string
	Tested      bool // it has "Send a test"
}

// stepPages are the kinds that have a page, in the order in which they are offered.
var stepPages = []KindPage{
	{store.StepEmail, "Send an email", "to you or a colleague", true},
	{store.StepTwenty, "Save in Twenty", "the person, as a contact", true},
	{store.StepSlack, "Post to Slack", "in a channel", true},
	{store.StepDiscord, "Post to Discord", "in a channel", true},
	{store.StepWaitlist, "Add to a waitlist", "one of yours", false},
	{store.StepWebhook, "Send to a webhook", "as JSON, to any address", true},
	{store.StepPage, "Show a page", "where the visitor lands", false},
}

// StepPage is the page of a kind of step, and false where nobody has made one. It is the one
// list of them: a kind that is not in it is offered nowhere.
func StepPage(kind store.StepKind) (KindPage, bool) {
	for _, one := range stepPages {
		if one.Kind == kind {
			return one, true
		}
	}
	return KindPage{}, false
}

// rowTitle is what a step of a kind is called in the list.
func rowTitle(kind store.StepKind) string {
	if row := stepLooks[kind].row; row != "" {
		return row
	}
	page, _ := StepPage(kind)
	return page.Title
}

// endOfAddress is how many signs of an address of a chat or a webhook are shown.
const endOfAddress = 4

// saysOf is what a row says of where its step goes. The address of a chat or a webhook works like
// a password, so only its server and its last signs stand there.
func saysOf(one store.Step) string {
	switch one.Kind {
	case store.StepTwenty:
		if n := len(one.Fields.Rows()); n != 1 {
			return fmt.Sprintf("%d fields", n)
		}
		return "1 field"
	case store.StepEmail:
		return readableAddress(one.Target)
	case store.StepPage:
		if one.Target == "" {
			return oursPage
		}
		return readableAddress(one.Target)
	}
	address := readableAddress(one.Target)
	end := address
	if r := []rune(end); len(r) > endOfAddress {
		end = string(r[sender.WholeSigns(r, len(r)-endOfAddress):])
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || strings.Contains(u.Hostname(), end) {
		return "Ends in " + end
	}
	return u.Hostname() + ", ends in " + end
}

// stepRow is a step as the list shows it.
type stepRow struct {
	store.Step
	Index             int // from 1
	Title, Says, Icon string
	Failing           bool
	Up, Down, Switch  string // the names of its buttons
	LookAt, Look      string // of one that waits: its page, and the name of the link to it
	Letters           string // what an email address has that looks like a to z and is not
}

// stepsData is the list of a form's steps.
type stepsData struct {
	Rows    []stepRow
	Notices []map[string]any // those that fail
	Unread  bool
}

// stepList adds the list to the section "After a submit".
func (h *AdminHandler) stepList(data *formEditData) {
	id := data.Form.ID
	list := &stepsData{}
	data.Steps = list
	all, err := h.Store.Steps(id)
	if err != nil {
		log.Printf("form settings: steps of %s: %v", logline.ID(id), err)
		list.Unread = true
		return
	}
	failing, err := h.Store.Failing(id)
	if err != nil {
		log.Printf("form settings: failed steps of %s: %v", logline.ID(id), err)
		data.Degraded = true
	}
	names := h.chosenNames(all, data)
	twentySays := h.twentyRows(data, all)
	ended := h.endedAmong(data, all)
	if slices.ContainsFunc(all, func(o store.Step) bool { return o.Waits }) {
		list.Notices = append(list.Notices, map[string]any{"Kind": "info", "Icon": "robot", "Text": agentAdded})
	}
	for i, one := range all {
		row := stepRow{Step: one, Index: i + 1, Title: rowTitle(one.Kind), Says: saysOf(one), Icon: stepLooks[one.Kind].icon}
		if kind := stepLooks[one.Kind].choices; kind != nil {
			row.Says = ""
			// One whose names can't be read is not said to be gone.
			if of := names[one.Kind]; of != nil {
				name, there := of[one.Target]
				row.Says, row.Failing = cmp.Or(name, kind.GoneRow), !there
			}
		}
		if one.Kind == store.StepTwenty && twentySays != "" {
			row.Says = twentySays
		}
		if one.Kind == store.StepEmail {
			row.Letters = otherLetters(one.Target)
		}
		if one.Waits {
			// Whoever reads this list may change the form, and has to know the whole address.
			switch one.Kind {
			case store.StepEmail, store.StepSlack, store.StepDiscord, store.StepWebhook, store.StepPage:
				row.Says = cmp.Or(readableAddress(one.Target), oursPage)
			}
			row.LookAt, row.Look = h.waitsAt(one), fmt.Sprintf("%s: %s, action %d", lookAtIt, row.Title, row.Index)
		}
		if c, no := ended[one.Target]; no && one.Kind == store.StepEmail && !one.Waits {
			row.Says, row.Failing = c.Address+saidNo, true
		}
		row.Up, row.Down, row.Switch = moveName("up", row.Title, row.Index), moveName("down", row.Title, row.Index), switchName(row.Title, row.Index)
		if n := failing[one.ID]; n > 0 {
			row.Failing = true
			says, link := failingWords(one.Kind, n)
			at := h.Root + "/admin/forms/" + id + afterSection + "/" + one.ID
			if one.Kind == store.StepTwenty {
				at = h.twentyAt()
			}
			// What is said of the connection says more than what is said of its messages.
			if one.Kind != store.StepTwenty || twentySays == "" {
				list.Notices = append(list.Notices, map[string]any{"Kind": "info", "Icon": "warning", "Text": says, "Link": at, "LinkText": link})
			}
		}
		if one.Kind == store.StepTwenty && (twentySays == twenty.KeyLost || twentySays == twenty.NotConnected) {
			list.Notices = append(list.Notices, map[string]any{"Kind": "info", "Icon": "warning", "Text": twentySays + ".",
				"Link": h.twentyAt(), "LinkText": "Check Twenty"})
		}
		row.Failing = row.Failing && one.On // one that is switched off does nothing that could fail
		list.Rows = append(list.Rows, row)
	}
}

// endedAmong is, by the address as a step has it, how each address stands that the steps of a
// form write to and that said no. An install writes to whomever it is told.
func (h *AdminHandler) endedAmong(data *formEditData, all []store.Step) map[string]Consent {
	if h.EndedAmong == nil {
		return nil
	}
	var addresses []string
	for _, one := range all {
		if one.Kind == store.StepEmail {
			addresses = append(addresses, one.Target)
		}
	}
	if len(addresses) == 0 {
		return nil
	}
	ended, err := h.EndedAmong(addresses)
	if err != nil {
		log.Printf("form settings: the addresses of the steps of %s can't be read", logline.ID(data.Form.ID)) // err can hold one of them
		data.Degraded = true
	}
	return ended
}
