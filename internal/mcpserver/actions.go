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

// The tool add_action: what follows a message.

type mappedIn struct {
	Field string `json:"field" jsonschema:"the name of a field of the form"`
	Place string `json:"place" jsonschema:"name, email, company or note"`
}

type addActionIn struct {
	FormID string     `json:"form_id"`
	Kind   string     `json:"kind" jsonschema:"email, slack, discord, webhook, waitlist, page or twenty"`
	To     string     `json:"to,omitempty" jsonschema:"an email address, the address of a chat, webhook or page, or a waitlist_id; none for our own page of thanks and for twenty"`
	Tag    string     `json:"tag,omitempty" jsonschema:"run only for messages that get this tag; not for a page"`
	Fields []mappedIn `json:"fields,omitempty" jsonschema:"for twenty: which field goes where"`
}

type addActionOut struct {
	ActionID string `json:"action_id"`
	State    string `json:"state" jsonschema:"on, off, or waits for a person"`
	Open     string `json:"open,omitempty" jsonschema:"where a person turns it on, while it waits"`
	Message  string `json:"message"`
}

const (
	actionOn    = "Added. It works from now on."
	actionWaits = "Added. It goes to a new place, so it waits until a person turns it on: "
	actionThere = "It is in the list already, and stays as it is."
	stillWaits  = " It waits until a person turns it on: "
	switchedOff = " It is switched off. A person can switch it on: "
)

func (s *Server) registerAddAction(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:  "add_action",
		Title: "Add an action",
		Description: "Add what follows a message of a form. An action to a place that nothing is sent " +
			"to yet waits until a person turns it on; give them the page in the answer. " +
			"The same call again gives back the action that is there.",
		Annotations: mutating(),
	}, func(_ context.Context, req *mcp.CallToolRequest, in addActionIn) (*mcp.CallToolResult, addActionOut, error) {
		out, err := s.addAction(req, in)
		return nil, out, err
	})
}

func (s *Server) addAction(req *mcp.CallToolRequest, in addActionIn) (addActionOut, error) {
	var none addActionOut
	if err := requireSetup(req, false); err != nil {
		return none, err
	}
	if err := s.reach(req, "add_action", in.FormID); err != nil {
		return none, err
	}
	kind := store.StepKind(in.Kind)
	what := "add_action: " + logline.ID(in.FormID)
	lists, err := s.store.ListWaitlists()
	if err != nil {
		return none, broke(what, err)
	}
	var waitlists []string
	for _, one := range lists {
		waitlists = append(waitlists, one.ID)
	}
	_, connected, err := s.store.Connection(store.StepTwenty)
	if err != nil {
		return none, broke(what, err)
	}
	if kind == store.StepTwenty {
		why, lacks, err := s.opts.Setup.Rules.Lacks(plan.Twenty)
		if err != nil {
			return none, broke(what, err)
		}
		if lacks {
			return none, errors.New(why.Title + ". " + why.Text)
		}
	}
	target, tag, wrong := s.opts.Setup.Rules.Action(kind, in.To, in.Tag, waitlists, connected)
	if err := refused(wrong); err != nil {
		return none, err
	}
	step := store.Step{FormID: in.FormID, Kind: kind, Target: target, OnlyTag: tag}
	if kind == store.StepTwenty {
		if step.Fields, err = s.mapped(what, in.FormID, in.Fields); err != nil {
			return none, err
		}
	}
	if step.AddedBy, err = s.agentName(req); err != nil {
		return none, err
	}
	var people []string
	if of := s.opts.Setup.People; of != nil {
		if people, err = of(); err != nil {
			return none, broke(what, err)
		}
	}
	var left []string
	if of := s.opts.Setup.Left; of != nil {
		if left, err = of(); err != nil {
			return none, broke(what, err)
		}
	}
	made, there, err := s.store.AddAgentStep(step, func(one store.Step, every []store.Step, connected bool) store.Step {
		places := setup.Places{People: people, Left: left, Steps: every, Twenty: connected}
		if one.Waits = places.New(kind, one.Target); kind == store.StepEmail {
			one.Target = places.Spelled(one.Target)
		}
		return one
	})
	switch {
	case setup.StepRefused(kind, err) != "":
		return none, errors.New(setup.StepRefused(kind, err))
	case err != nil:
		return none, broke(what, err)
	}
	out := addActionOut{ActionID: made.ID, State: stateOf(made), Message: actionOn}
	switch {
	case made.Waits:
		out.Open = s.turnOnAt(made)
		out.Message = actionWaits + out.Open
		if there {
			out.Message = actionThere + stillWaits + out.Open
		}
	case !made.On:
		out.Message = actionThere + switchedOff + s.page(in.FormID, setup.InList)
	case there:
		out.Message = actionThere
	}
	return out, nil
}

// mapped is what a step to Twenty saves. The places are those that every Twenty has: fields of
// one's own are a person's to choose.
func (s *Server) mapped(what, form string, typed []mappedIn) (store.Mapping, error) {
	rules, err := s.store.FieldRules(form)
	if err != nil {
		return "", broke(what, err)
	}
	var latest []store.Submission
	if rules.Any {
		if latest, err = s.store.ListSubmissionsPaged(form, setup.MessagesRead, 0); err != nil {
			return "", broke(what, err)
		}
	}
	from, _ := setup.Offered(rules, latest, nil)
	places := []setup.Place{{}}
	for _, to := range setup.TwentyPlaces() {
		places = append(places, setup.Place{Name: to, To: to, Label: store.Mapped{To: to}.Called()})
	}
	rows := make([]setup.Row, 0, len(typed))
	for _, one := range typed {
		rows = append(rows, setup.Row{From: one.Field, Place: one.Place})
	}
	all, wrong := setup.Map(rows, from, places)
	if err := refused(wrong); err != nil {
		return "", err
	}
	return store.MapTo(all), nil
}
