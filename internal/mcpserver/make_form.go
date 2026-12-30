package mcpserver

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tools create_form and change_form: a form's name, fields, filter and the words of its
// ready-made form.

type fieldIn struct {
	Name     string `json:"name"`
	Kind     string `json:"kind,omitempty" jsonschema:"text where none is given"`
	Required bool   `json:"required,omitempty"`
}

func asFields(typed []fieldIn) (all []fields.Field) {
	if typed == nil {
		return nil
	}
	all = []fields.Field{}
	for _, one := range typed {
		kind := fields.Kind(one.Kind)
		if kind == "" {
			kind = fields.Text
		}
		all = append(all, fields.Field{Name: one.Name, Kind: kind, Required: one.Required})
	}
	return all
}

type createFormIn struct {
	Name            string    `json:"name" jsonschema:"what the form is called; no address, link or phone number"`
	Fields          []fieldIn `json:"fields,omitempty" jsonschema:"all the fields the form takes, in their order; others are dropped"`
	OnlyTheseFields *bool     `json:"only_these_fields,omitempty" jsonschema:"leave out with fields; true: no other field is accepted"`
	Title           *string   `json:"title,omitempty" jsonschema:"above the ready-made form; no address, link or phone number"`
	Button          *string   `json:"button,omitempty"`
	Thanks          *string   `json:"thanks,omitempty" jsonschema:"what a visitor of the ready-made form reads after sending; no address, link or phone number"`
	Colours         *string   `json:"colours,omitempty" jsonschema:"light, dark or visitor"`
	SpamThreshold   *int      `json:"spam_threshold,omitempty" jsonschema:"1 to 20, lower holds more; 0 for the usual one"`
}

type createFormOut struct {
	FormID  string `json:"form_id"`
	Message string `json:"message"`
}

type changeFormIn struct {
	FormID          string    `json:"form_id"`
	Name            *string   `json:"name,omitempty"`
	Fields          []fieldIn `json:"fields,omitempty" jsonschema:"the whole list, in its order"`
	OnlyTheseFields *bool     `json:"only_these_fields,omitempty"`
	Title           *string   `json:"title,omitempty"`
	Button          *string   `json:"button,omitempty"`
	Thanks          *string   `json:"thanks,omitempty"`
	Colours         *string   `json:"colours,omitempty" jsonschema:"light, dark or visitor"`
	SpamThreshold   *int      `json:"spam_threshold,omitempty"`
	Trap            *string   `json:"trap,omitempty" jsonschema:"the name of the field that people don't see"`
	TakeBack        string    `json:"take_back,omitempty" jsonschema:"the action_id of an action of yours that still waits, to remove it"`
}

type messageOut struct {
	Message string `json:"message"`
}

// TokenIDKey is where the verifier puts the calling token's id, in auth.TokenInfo.Extra.
const TokenIDKey = "formward.token_id"

// makingFor is how long create_form gives back the form that it made for a token under a name,
// for a call whose answer was lost.
const makingFor = 10 * time.Minute

// kindsSaid are the kinds that a field can have, for the text of a tool.
func kindsSaid() string {
	all := make([]string, len(fields.Kinds))
	for i, kind := range fields.Kinds {
		all[i] = string(kind)
	}
	return " The kinds of a field: " + strings.Join(all, ", ") + "."
}

const (
	formMade    = "The form is there and takes messages. Add what follows a message with add_action."
	formThere   = "This form was made a moment ago by the same call. It is as it is."
	formChanged = "Saved."
	othersGo    = " Other fields are dropped."
	formDiffers = "This form was made a moment ago under this name, and it is not as in this call. " +
		"Somebody may have changed it since. Read it with get_form before you change anything."
)

func (s *Server) registerCreateForm(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:  "create_form",
		Title: "Create a form",
		Description: "Make a form, then add its actions with add_action. " +
			"With fields the form takes these alone. " +
			"The same call within ten minutes gives back the same form." + kindsSaid(),
		Annotations: Mutating(),
	}, func(_ context.Context, req *mcp.CallToolRequest, in createFormIn) (*mcp.CallToolResult, createFormOut, error) {
		out, err := s.createForm(req, in)
		return nil, out, err
	})
}

func (s *Server) createForm(req *mcp.CallToolRequest, in createFormIn) (createFormOut, error) {
	if err := requireSetup(req, true); err != nil {
		return createFormOut{}, err
	}
	shape, wrong := s.opts.Setup.Rules.Agent(setup.NewShape(), false, setup.Asked{Name: &in.Name, Fields: asFields(in.Fields),
		OnlyChosen: in.OnlyTheseFields, Title: in.Title, Button: in.Button, Thanks: in.Thanks, Colours: in.Colours, Threshold: in.SpamThreshold})
	if err := refused(wrong); err != nil {
		return createFormOut{}, err
	}
	token := tokenID(req)
	if token == "" {
		// A token without an id, which the program has none of, is told by its name.
		who, err := s.agentName(req)
		if err != nil {
			return createFormOut{}, err
		}
		token = who
	}
	s.making.Lock()
	defer s.making.Unlock()
	now := s.now()
	there, err := s.store.MadeBy(token, shape.Form.Name, now.Add(-makingFor))
	if err != nil {
		return createFormOut{}, broke("create_form", err)
	}
	if there != "" {
		same, err := s.isShaped(there, shape)
		if err != nil {
			return createFormOut{}, err
		}
		if !same {
			return createFormOut{FormID: there, Message: formDiffers}, nil
		}
		return createFormOut{FormID: there, Message: formThere}, nil
	}
	f := shape.Form
	f.ID = uuid.NewString()
	write := func() error { return s.store.MakeForm(f, shape.Rules, token, now) }
	if make := s.opts.Setup.Make; make != nil {
		err = make(false, f.ID, write)
	} else {
		err = write()
	}
	var full *plan.FullError
	if errors.As(err, &full) {
		return createFormOut{}, s.formsUsedUp(req, full.Room)
	}
	if err != nil {
		return createFormOut{}, broke("create_form", err)
	}
	out := createFormOut{FormID: f.ID, Message: formMade}
	if len(in.Fields) > 0 && !shape.Rules.Any {
		out.Message += othersGo
	}
	return out, nil
}

// isShaped says whether a form is as this shape of it, in all that create_form can set.
func (s *Server) isShaped(id string, shape setup.Shape) (bool, error) {
	f, err := s.store.GetForm(id)
	if err != nil {
		return false, broke("create_form", err)
	}
	rules, err := s.store.FieldRules(id)
	if err != nil {
		return false, broke("create_form", err)
	}
	want := shape.Form
	return f.ReadyTitle == want.ReadyTitle && f.ReadyButton == want.ReadyButton && f.ReadyThanks == want.ReadyThanks &&
		f.ReadyColours == want.ReadyColours && f.SpamThreshold == want.SpamThreshold &&
		rules.Any == shape.Rules.Any && slices.Equal(rules.List, shape.Rules.List), nil
}

// formsUsedUp is the refusal of one more form, in the words of the page.
func (s *Server) formsUsedUp(req *mcp.CallToolRequest, room plan.Room) error {
	whose := ""
	if of := s.opts.Setup.Organization; of != nil && !s.who(req.Extra).Can(roles.ChangePlan) {
		name, err := of()
		if err != nil {
			return broke("create_form: the organization", err)
		}
		whose = name
	}
	return errors.New(setup.FormsUsedUp(room, whose).Said())
}

func (s *Server) registerChangeForm(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:  "change_form",
		Title: "Change a form",
		Description: "Change a form, or take back your action that waits. Give only what changes. " +
			"Fields given to a form that never had messages are all it takes. " +
			"A form that has or had messages only gains fields that refuse nothing, none where it takes any field, " +
			"and texts and colours that nobody chose." + kindsSaid(),
		Annotations: Mutating(),
	}, func(_ context.Context, req *mcp.CallToolRequest, in changeFormIn) (*mcp.CallToolResult, messageOut, error) {
		out, err := s.changeForm(req, in)
		return nil, out, err
	})
}

func (s *Server) changeForm(req *mcp.CallToolRequest, in changeFormIn) (messageOut, error) {
	if err := requireSetup(req, false); err != nil {
		return messageOut{}, err
	}
	if _, err := s.formNamed(req, "change_form", in.FormID); err != nil {
		return messageOut{}, err
	}
	asked := setup.Asked{Name: in.Name, Fields: asFields(in.Fields), OnlyChosen: in.OnlyTheseFields, Title: in.Title,
		Button: in.Button, Thanks: in.Thanks, Colours: in.Colours, Threshold: in.SpamThreshold, Trap: in.Trap}
	if asked.Nothing() && in.TakeBack == "" {
		return messageOut{}, errors.New(setup.NothingToChange)
	}
	drops := false
	change := store.Change{TakeBack: in.TakeBack, May: func(step store.Step) error { return refused(setup.MayTakeBack(step, tokenID(req))) }}
	if !asked.Nothing() {
		change.Shape = func(now store.FormNow) (store.Form, fields.Rules, bool, error) {
			was := setup.Shape{Form: now.Form, Rules: now.Rules}
			is, wrong := s.opts.Setup.Rules.Agent(was, now.HasMessages, asked)
			fieldsToo := is.Form.Trap != was.Form.Trap || is.Rules.Any != was.Rules.Any || !slices.Equal(is.Rules.List, was.Rules.List)
			drops = len(asked.Fields) > 0 && !is.Rules.Any
			return is.Form, is.Rules, fieldsToo, refused(wrong)
		}
	}
	err := s.store.ChangeForm(in.FormID, change)

	var wrong setup.Refused
	var mistakes fields.Mistakes
	switch {
	case err == nil && drops:
		return messageOut{formChanged + othersGo}, nil
	case err == nil:
		return messageOut{formChanged}, nil
	case errors.As(err, &wrong):
		return messageOut{}, s.changeRefused(in.FormID, wrong)
	case errors.As(err, &mistakes):
		return messageOut{}, s.changeRefused(in.FormID, setup.TrapRefused(mistakes))
	case errors.Is(err, store.ErrNotFound) && in.TakeBack != "":
		return messageOut{}, errors.New("this form has no action with that action_id")
	default:
		return messageOut{}, broke("change_form: "+logline.ID(in.FormID), err)
	}
}

// changeRefused is why a form stays as it is, with the pages where a person changes what an agent
// can't.
func (s *Server) changeRefused(form string, wrong setup.Refused) error {
	var open []string
	for _, one := range wrong {
		switch one.Field {
		case setup.InBasics, setup.InFields, setup.InSpam, setup.InReady, setup.InList:
			if at := s.page(form, one.Field); !slices.Contains(open, at) {
				open = append(open, at)
			}
		}
	}
	if len(open) == 0 {
		return wrong
	}
	said := wrong.Error() + " Nothing was changed. A person can do it here:"
	for _, at := range open {
		said += " " + at
	}
	return errors.New(said)
}
