package mcpserver

import (
	"context"
	"errors"
	"log"
	"strings"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tool add_action: what follows a message.

type mappedIn struct {
	Field string `json:"field" jsonschema:"the name of a field of the form"`
	Place string `json:"place"`
}

type addActionIn struct {
	FormID string     `json:"form_id"`
	Kind   string     `json:"kind"`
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

// actionKindsSaid are the kinds of an action and the places of a field, for the text of the tool.
func actionKindsSaid() string {
	all := make([]string, len(store.StepKinds))
	for i, kind := range store.StepKinds {
		all[i] = string(kind)
	}
	return " The kinds: " + strings.Join(all, ", ") + ". For twenty a field goes to " + strings.Join(setup.TwentyPlaces(), ", ") + "."
}

func (s *Server) registerAddAction(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:  "add_action",
		Title: "Add an action",
		Description: "Add what follows a message of a form. To a new place it waits until a person " +
			"turns it on: give them the page. The same action again gives back the one there." + actionKindsSaid(),
		Annotations: Mutating(),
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
	if _, err := s.formNamed(req, "add_action", in.FormID); err != nil {
		return none, err
	}
	kind := store.StepKind(in.Kind)
	if kind == store.StepWaitlist && !tokenForms(req).All() {
		return none, errors.New(noWaitlists + s.page(in.FormID, setup.InList))
	}
	if err := refused(setup.Unread(kind, in.To, len(in.Fields) > 0)); err != nil {
		return none, err
	}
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
			return none, errors.New(why.Said())
		}
	}
	target, tag, wrong := s.opts.Setup.Rules.Action(kind, in.To, in.Tag, waitlists, connected)
	if err := refused(wrong); err != nil {
		return none, err
	}
	step := store.Step{FormID: in.FormID, Kind: kind, Target: target, OnlyTag: tag, AddedToken: tokenID(req)}
	if kind == store.StepTwenty {
		if step.Fields, err = s.mapped(req, what, in.FormID, in.Fields); err != nil {
			return none, err
		}
	}
	if step.AddedBy, err = s.agentName(req); err != nil {
		return none, err
	}
	nobody := ""
	if kind == store.StepWaitlist {
		if nobody, err = s.nobodyReached(what, in.FormID, setup.NoneOnWaitlist); err != nil {
			return none, err
		}
	}
	made, there, err := s.addStep(step)
	switch {
	case setup.StepRefused(kind, err) != "":
		return none, errors.New(setup.StepRefused(kind, err))
	case err != nil:
		return none, broke(what, err)
	}
	out := addActionOut{ActionID: made.ID, State: stateOf(made), Message: actionOn}
	switch {
	case made.Waits:
		out.Open = setup.TurnOnPage(s.opts.Setup.Root, made.FormID, made.ID)
		out.Message = actionWaits + out.Open
		if there {
			out.Message = actionThere + stillWaits + out.Open
		}
	case !made.On:
		out.Message = actionThere + switchedOff + s.page(in.FormID, setup.InList)
	case there:
		out.Message = actionThere
	}
	out.Message += nobody
	return out, nil
}

// nobodyReached is what is said of a waitlist or a freebie on a form that has no field for an
// address, "" where it has one: so, and who can add the field. To a form that has or had messages
// an agent can't.
func (s *Server) nobodyReached(what, form, so string) (string, error) {
	rules, err := s.store.FieldRules(form)
	if err != nil {
		return "", broke(what, err)
	}
	if !setup.NoAddressField(rules) {
		return "", nil
	}
	has, err := s.store.HasMessages(form)
	if err != nil {
		return "", broke(what, err)
	}
	if has {
		return " " + so + " " + setup.PersonAddsAddress + s.page(form, setup.InFields), nil
	}
	return " " + so + " " + setup.AddAddress, nil
}

// addStep stores a step of an agent. Whether it waits is judged by the steps inside the write
// and by who is in it. An email address that is known only as a member's is stored as waiting,
// who is in it is read again, and only then is the step switched on: somebody can leave between
// the two, and whatever goes wrong leaves it waiting.
func (s *Server) addStep(step store.Step) (made store.Step, there bool, err error) {
	s.making.Lock() // so that the same call at the same time is told of the step as it ends up
	defer s.making.Unlock()
	before, err := s.placesNow()
	if err != nil {
		return made, false, err
	}
	asMember := false
	made, there, err = s.store.AddAgentStep(step, setup.SameAction, func(one store.Step, every []store.Step, connected bool) store.Step {
		byStep := setup.Places{Left: before.Left, Steps: every, Twenty: connected}
		places := byStep
		places.People = before.People
		one.Waits = places.New(one.Kind, one.Target)
		if one.Kind == store.StepEmail {
			asMember = !one.Waits && byStep.New(one.Kind, one.Target)
			one.Target, one.Waits = places.Spelled(one.Target), one.Waits || asMember
		}
		return one
	})
	if err != nil || there || !asMember {
		return made, there, err
	}
	now, err := s.placesNow()
	if err != nil {
		return made, false, nil // it is there, and waits for a person
	}
	on, err := s.store.SwitchOnAgentStep(made.FormID, made.ID, func(every []store.Step, connected bool) bool {
		now.Steps, now.Twenty = every, connected
		return !now.New(made.Kind, made.Target)
	})
	if err != nil {
		log.Printf("mcp: add_action: switching on %s: %v", logline.ID(made.ID), err)
	}
	if on {
		made.Waits, made.On = false, true
	}
	return made, false, nil
}

// placesNow are the addresses of those who are in it and of those who are out. Who left is
// read first: whoever leaves meanwhile is then in neither.
func (s *Server) placesNow() (places setup.Places, err error) {
	if of := s.opts.Setup.Left; of != nil {
		if places.Left, err = of(); err != nil {
			return places, err
		}
	}
	if of := s.opts.Setup.People; of != nil {
		places.People, err = of()
	}
	return places, err
}

// mapped is what a step to Twenty saves. The places are those that every Twenty has: fields of
// one's own are a person's to choose.
func (s *Server) mapped(req *mcp.CallToolRequest, what, form string, typed []mappedIn) (store.Mapping, error) {
	rules, err := s.store.FieldRules(form)
	if err != nil {
		return "", broke(what, err)
	}
	var latest []store.Submission
	// The names of the fields that visitors sent are out of their messages.
	if rules.Any && requireScope(req, ScopeRead) == nil {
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
