package mcpserver

import (
	"context"
	"errors"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tool get_form: one form as it is set up.

type getFormIn struct {
	FormID string `json:"form_id"`
}

type formFieldOut struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Required bool   `json:"required"`
}

type actionOut struct {
	ActionID string `json:"action_id"`
	Kind     string `json:"kind"`
	State    string `json:"state" jsonschema:"on, off, or waits for a person"`
	GoesTo   string `json:"goes_to" jsonschema:"where it goes; the address of a chat or a webhook is never whole"`
	Tag      string `json:"tag,omitempty" jsonschema:"it runs only for messages that get this tag"`
	AddedBy  string `json:"added_by,omitempty"`
	Open     string `json:"open,omitempty" jsonschema:"where a person turns it on, while it waits"`
}

type freebieOut struct {
	Name    string `json:"name"`
	Subject string `json:"subject"`
	Text    string `json:"text"`
	State   string `json:"state" jsonschema:"on, or waits where a link waits for a person"`
	Open    string `json:"open,omitempty"`
}

type waitlistOut struct {
	WaitlistID string `json:"waitlist_id"`
	Name       string `json:"name"`
}

type getFormOut struct {
	FormID          string         `json:"form_id"`
	Name            string         `json:"name"`
	FormFields      []formFieldOut `json:"form_fields" jsonschema:"the list; it counts where only_these_fields is true"`
	OnlyTheseFields bool           `json:"only_these_fields" jsonschema:"true where no other field is accepted"`
	Trap            string         `json:"trap" jsonschema:"the name of the field that people don't see"`
	Title           string         `json:"title"`
	Button          string         `json:"button"`
	Thanks          string         `json:"thanks"`
	Colours         string         `json:"colours" jsonschema:"light, dark or visitor; empty for the usual ones"`
	SpamThreshold   int            `json:"spam_threshold" jsonschema:"0 for the usual one"`
	HasMessages     bool           `json:"has_messages" jsonschema:"true where it has or had messages: then only adding is possible"`
	Actions         []actionOut    `json:"actions"`
	Freebie         *freebieOut    `json:"freebie,omitempty"`
	Waitlists       []waitlistOut  `json:"waitlists" jsonschema:"those that an action can add to"`
}

func stateOf(step store.Step) string {
	switch {
	case step.Waits:
		return "waits"
	case step.On:
		return "on"
	}
	return "off"
}

func (s *Server) registerGetForm(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_form",
		Title:       "Get a form",
		Description: "One form as it is set up.",
		Annotations: readOnly(),
	}, func(_ context.Context, req *mcp.CallToolRequest, in getFormIn) (*mcp.CallToolResult, getFormOut, error) {
		if err := requireSetup(req, false); err != nil {
			return nil, getFormOut{}, err
		}
		if _, err := s.formNamed(req, "get_form", in.FormID); err != nil {
			return nil, getFormOut{}, err
		}
		// The waitlists are of no form, so a token for some forms is not told which there are.
		out, err := s.formAsSetUp(in.FormID, tokenForms(req).All())
		if err != nil {
			return nil, getFormOut{}, broke("get_form: "+logline.ID(in.FormID), err)
		}
		return nil, out, nil
	})
}

func (s *Server) formAsSetUp(id string, everyForm bool) (out getFormOut, err error) {
	f, err := s.store.GetForm(id)
	if err != nil {
		return out, err
	}
	rules, err := s.store.FieldRules(id)
	if err != nil {
		return out, err
	}
	has, err := s.store.HasMessages(id)
	if err != nil {
		return out, err
	}
	steps, err := s.store.Steps(id)
	if err != nil {
		return out, err
	}
	lists, err := s.store.ListWaitlists()
	if err != nil {
		return out, err
	}
	out = getFormOut{FormID: id, Name: f.Name, FormFields: []formFieldOut{}, OnlyTheseFields: !rules.Any, Trap: f.Trap,
		Title: f.ReadyTitle, Button: f.ReadyButton, Thanks: f.ReadyThanks, Colours: f.ReadyColours,
		SpamThreshold: f.SpamThreshold, HasMessages: has, Actions: []actionOut{}, Waitlists: []waitlistOut{}}
	for _, one := range rules.List {
		out.FormFields = append(out.FormFields, formFieldOut{one.Name, string(one.Kind), one.Required})
	}
	named := map[string]string{}
	for _, one := range lists {
		named[one.ID] = one.Name
		if everyForm {
			out.Waitlists = append(out.Waitlists, waitlistOut{one.ID, one.Name})
		}
	}
	for _, one := range steps {
		action := actionOut{ActionID: one.ID, Kind: string(one.Kind), State: stateOf(one), Tag: one.OnlyTag, AddedBy: one.AddedBy}
		switch {
		case one.Kind != store.StepWaitlist:
			action.GoesTo = setup.Says(one)
		case everyForm:
			name, there := named[one.Target]
			if !there {
				name = setup.WaitlistIsGone
			}
			action.GoesTo = name
		default:
			action.GoesTo = "A waitlist"
		}
		if one.Waits {
			action.Open = setup.TurnOnPage(s.opts.Setup.Root, one.FormID, one.ID)
		}
		out.Actions = append(out.Actions, action)
	}
	given, err := s.store.Freebie(id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return out, nil
	case err != nil:
		return out, err
	}
	out.Freebie = &freebieOut{Name: given.Name, Subject: given.Subject, Text: given.Text, State: "on"}
	if given.LinkWaits != "" {
		out.Freebie.Name, out.Freebie.State, out.Freebie.Open = given.LinkName, "waits", s.page(id, setup.InFreebie)
	}
	return out, nil
}
