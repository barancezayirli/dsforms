package mcpserver

import (
	"errors"
	"log"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tools that set up a form. internal/setup judges what they are asked, as it does what a page
// is sent, and the store writes it. One subject is in one file beside this one.

// Setup is what the tools that set up a form go by. The zero one is an install's, where nothing
// is refused for a plan or for where it lies, and nobody's address is known.
type Setup struct {
	Rules setup.Rules
	// Root is the address of the site with that of the organization: what stands before "/admin".
	Root string
	// People are the email addresses of everybody who is in the organization, or on the install,
	// now. nil knows nobody.
	People func() ([]string, error)
	// Left are the addresses of those who are out of the organization and may still be written
	// to, nil on an install.
	Left func() ([]string, error)
	// Make has write make a form with this id, once it has its place (handler.Limits.Make). nil
	// calls write.
	Make func(waitlist bool, id string, write func() error) error
	// Organization is what the organization is called, nil on an install.
	Organization func() (string, error)
}

const (
	// notDone is all that an agent is told of a failure of ours.
	notDone = "This could not be done, and nothing was changed. Call again."
	// forAllForms is why a token for some forms makes none.
	forAllForms = "this token is limited to particular forms, so it can't make a form or try a rule"
	// noWaitlists is all that a token for some forms is told of a waitlist: they are of no form.
	noWaitlists = "this token is limited to particular forms, so it can't add to a waitlist. A person can do it here: "
)

// broke logs what went wrong of ours, and gives what the agent is told of it: that nothing was
// changed, that the database is busy where it is, and never an error in its own words. what names
// a tool and ids, never what was typed.
func broke(what string, err error) error {
	log.Printf("mcp: %s: %v", what, err)
	if dbconn.Busy(err) {
		return errors.New("Nothing was changed. " + dbconn.BusyText)
	}
	return errors.New(notDone)
}

// refused is what stops a call, as the agent is told it, or nil.
func refused(wrong []setup.Mistake) error {
	if len(wrong) == 0 {
		return nil
	}
	return setup.Refused(wrong)
}

// page is the address of a section of a form's settings, or of what stands below it.
func (s *Server) page(form, section string) string {
	return s.opts.Setup.Root + "/admin/forms/" + form + "/" + section
}

// tokenID is what the calling token is known by: an app keeps it while its tokens change.
func tokenID(req *mcp.CallToolRequest) string {
	if req == nil || req.Extra == nil || req.Extra.TokenInfo == nil {
		return ""
	}
	id, _ := req.Extra.TokenInfo.Extra[TokenIDKey].(string)
	return id
}

// agentName is who is named beside what the calling token sets up: the token, and whose agent it
// is. Without that person nothing is set up: it could not be told whose it was.
func (s *Server) agentName(req *mcp.CallToolRequest) (string, error) {
	if req == nil || req.Extra == nil || req.Extra.TokenInfo == nil {
		return "", errors.New(notDone)
	}
	info := req.Extra.TokenInfo
	user, err := s.store.GetUserByID(info.UserID)
	if err != nil {
		return "", broke("whose agent "+logline.ID(info.UserID)+" is", err)
	}
	name, _ := info.Extra[TokenNameKey].(string)
	if name == "" {
		return sender.Head("An agent of "+user.Username, maxAgentName), nil
	}
	return sender.Head(name+", an agent of "+user.Username, maxAgentName), nil
}

// maxAgentName bounds that, as maxActorLen does what is noted of a mark.
const maxAgentName = 200

// read says that the token reads messages too: without that, nothing of one is answered.
func (s *Server) registerSetupTools(srv *mcp.Server, formBound, read bool) {
	s.registerGetForm(srv)
	s.registerChangeForm(srv)
	s.registerAddAction(srv)
	s.registerSetFreebie(srv)
	if !formBound {
		s.registerCreateForm(srv)
		if read {
			s.registerTryBlockRule(srv)
		}
	}
}

// requireSetup is requireScope for these, and for one that reaches beyond a form, that the token
// does too.
func requireSetup(req *mcp.CallToolRequest, everyForm bool) error {
	if err := requireScope(req, ScopeSetup); err != nil {
		return err
	}
	if everyForm && !tokenForms(req).All() {
		return errors.New(forAllForms)
	}
	return nil
}
