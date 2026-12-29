package handler

import (
	"cmp"
	"log"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/store"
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
	case store.StepEmail:
		return one.Target
	case store.StepPage:
		if one.Target == "" {
			return oursPage
		}
		return one.Target
	}
	end := one.Target
	if n := utf8.RuneCountInString(end); n > endOfAddress {
		end = string([]rune(end)[n-endOfAddress:])
	}
	u, err := url.Parse(one.Target)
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
}

// stepsData is the list of a form's steps.
type stepsData struct {
	Rows    []stepRow
	Notices []map[string]any // those that fail
	Unread  bool
}

// listNames is the names of the waitlists by their ids, asked once however many steps have
// one, and nil where none has or they can't be read.
func (h *AdminHandler) listNames(all []store.Step, data *formEditData) map[string]string {
	if !slices.ContainsFunc(all, func(o store.Step) bool { return o.Kind == store.StepWaitlist }) {
		return nil
	}
	lists, err := h.Store.ListWaitlists()
	if err != nil {
		log.Printf("form settings: waitlists: %v", err)
		data.Degraded = true
		return nil
	}
	names := map[string]string{}
	for _, one := range lists {
		names[one.ID] = one.Name
	}
	return names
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
	lists := h.listNames(all, data)
	for i, one := range all {
		row := stepRow{Step: one, Index: i + 1, Title: rowTitle(one.Kind), Says: saysOf(one), Icon: stepLooks[one.Kind].icon}
		if one.Kind == store.StepWaitlist {
			row.Says = ""
			if lists != nil {
				row.Says = cmp.Or(lists[one.Target], waitlistRowGone)
			}
		}
		row.Up, row.Down, row.Switch = moveName("up", row.Title, row.Index), moveName("down", row.Title, row.Index), switchName(row.Title, row.Index)
		if n := failing[one.ID]; n > 0 {
			row.Failing = true
			says, link := failingWords(one.Kind, n)
			list.Notices = append(list.Notices, map[string]any{"Kind": "info", "Icon": "warning", "Text": says,
				"Link": h.Root + "/admin/forms/" + id + afterSection + "/" + one.ID, "LinkText": link})
		}
		list.Rows = append(list.Rows, row)
	}
}
