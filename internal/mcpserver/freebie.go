package mcpserver

import (
	"context"
	"errors"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tool set_freebie: what a form gives to whoever fills it in. A file only a person adds.

type setFreebieIn struct {
	FormID   string `json:"form_id"`
	Link     string `json:"link" jsonschema:"what visitors get; it waits until a person turns it on"`
	LinkName string `json:"link_name,omitempty" jsonschema:"what the page calls the link; no address or link"`
	Subject  string `json:"subject" jsonschema:"of the email; no address or link"`
	Text     string `json:"text" jsonschema:"of the email; no address or link"`
}

type setFreebieOut struct {
	State   string `json:"state" jsonschema:"on, or waits for a person"`
	Open    string `json:"open,omitempty" jsonschema:"where a person turns the link on, while it waits"`
	Message string `json:"message"`
}

const (
	linkGiven = "Saved. The form gives this link already."
	linkWaits = "The words are saved. The link waits until a person turns it on: "
)

func (s *Server) registerSetFreebie(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:  "set_freebie",
		Title: "Set a freebie",
		Description: "Set the link that a form gives to whoever fills it in, and the email that brings it. " +
			"The words hold at once; a new link waits until a person turns it on. " +
			"On a form that has messages and gives something already, only a person can change it.",
		Annotations: mutating(),
	}, func(_ context.Context, req *mcp.CallToolRequest, in setFreebieIn) (*mcp.CallToolResult, setFreebieOut, error) {
		out, err := s.setFreebie(req, in)
		return nil, out, err
	})
}

func (s *Server) setFreebie(req *mcp.CallToolRequest, in setFreebieIn) (setFreebieOut, error) {
	var none setFreebieOut
	if err := requireSetup(req, false); err != nil {
		return none, err
	}
	if err := s.reach(req, "set_freebie", in.FormID); err != nil {
		return none, err
	}
	what := "set_freebie: " + logline.ID(in.FormID)
	why, lacks, err := s.opts.Setup.Rules.Lacks(plan.Freebie)
	if err != nil {
		return none, broke(what, err)
	}
	if lacks {
		return none, errors.New(why.Title + ". " + why.Text)
	}
	link, name, wrong := s.opts.Setup.Rules.Link(in.Link, in.LinkName)
	subject, text, more := setup.Letter(in.Subject, in.Text)
	wrong = append(append(wrong, more...), setup.NoAddresses(name, subject, text)...)
	if err := refused(wrong); err != nil {
		return none, err
	}
	by, err := s.agentName(req)
	if err != nil {
		return none, err
	}
	now, err := s.store.SetWaitingLink(store.Freebie{FormID: in.FormID, Link: link, Name: name, Subject: subject, Text: text, LinkBy: by, LinkAt: s.now()},
		func(hasMessages bool, was store.Freebie) error { return refused(setup.MayGive(hasMessages, was)) })
	var no setup.Refused
	switch {
	case errors.As(err, &no):
		return none, errors.New(no.Error() + " A person can do it here: " + s.page(in.FormID, setup.InFreebie))
	case err != nil:
		return none, broke(what, err)
	case now.LinkWaits == "":
		return setFreebieOut{State: "on", Message: linkGiven}, nil
	}
	open := s.page(in.FormID, setup.InFreebie)
	return setFreebieOut{State: "waits", Open: open, Message: linkWaits + open}, nil
}
