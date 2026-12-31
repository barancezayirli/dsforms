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
	LinkName string `json:"link_name,omitempty" jsonschema:"what the page calls the link; no address, link or phone number"`
	Subject  string `json:"subject" jsonschema:"of the email; no address, link or phone number"`
	Text     string `json:"text" jsonschema:"of the email; no address, link or phone number"`
}

type setFreebieOut struct {
	State   string `json:"state" jsonschema:"on, or waits for a person"`
	Open    string `json:"open,omitempty" jsonschema:"where a person turns the link on, while it waits"`
	Message string `json:"message"`
}

const (
	linkGiven = "Saved. The form gives this link already."
	linkWaits = "Saved. The link waits until a person turns it on: "
	wordsKept = " What a person set stays as it is; a person can change it here: "
)

func (s *Server) registerSetFreebie(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:  "set_freebie",
		Title: "Set a freebie",
		Description: "Set the link that a form gives, and the email that brings it. A new link waits " +
			"until a person turns it on. Words and a name that a person set stay.",
		Annotations: Mutating(),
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
	if _, err := s.formNamed(req, "set_freebie", in.FormID); err != nil {
		return none, err
	}
	what := "set_freebie: " + logline.ID(in.FormID)
	why, lacks, err := s.opts.Setup.Rules.Lacks(plan.Freebie)
	if err != nil {
		return none, broke(what, err)
	}
	if lacks {
		return none, errors.New(why.Said())
	}
	link, name, wrong := s.opts.Setup.Rules.Link(in.Link, in.LinkName)
	subject, text, more := setup.Letter(in.Subject, in.Text)
	wrong = append(append(wrong, more...), setup.NoAddresses(subject, text)...)
	wrong = append(wrong, setup.NoAddressesAsTheyStand(name)...)
	if err := refused(wrong); err != nil {
		return none, err
	}
	by, err := s.agentName(req)
	if err != nil {
		return none, err
	}
	nobody, err := s.nobodyReached(what, in.FormID, setup.NoneSentFreebie)
	if err != nil {
		return none, err
	}
	var kept bool
	now, err := s.store.SetWaitingLink(store.Freebie{FormID: in.FormID, Link: link, Name: name, Subject: subject, Text: text, LinkBy: by, LinkAt: s.now()},
		func(was, asked store.Freebie) store.Freebie {
			is := setup.Given(was, asked)
			kept = is.Subject != asked.Subject || is.Text != asked.Text ||
				!was.Empty() && asked.Link == was.Link && was.Name != "" && was.Name != asked.Name
			return is
		})
	if err != nil {
		return none, broke(what, err)
	}
	open := s.page(in.FormID, setup.InFreebie)
	out := setFreebieOut{State: "waits", Open: open, Message: linkWaits + open}
	if now.LinkWaits == "" {
		out = setFreebieOut{State: "on", Message: linkGiven}
	}
	if kept {
		out.Message += wordsKept + open
	}
	out.Message += nobody
	return out, nil
}
