package ownermcp

// The tool that asks for a deletion (LCH-R12). It deletes nothing: a person answers on a page of their own.

import (
	"context"
	"errors"
	"time"

	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const askToDelete = "ask_to_delete"

type askIn struct {
	What   string `json:"what" jsonschema:"\"organization\" or \"account\""`
	ID     string `json:"id" jsonschema:"the id of the organization or of the account"`
	Reason string `json:"reason" jsonschema:"why, in plain words: the customer is sent it by email, so no link, address or domain"`
}

// whoAnswers, whatStands and whoseYes say who says yes, and what is left to the person: agents took the page
// for the customer's.
const (
	whoAnswers = "Give that address to the person you are talking with: they alone can open it, and say yes there with their own password, or no. The customer can't, and is not asked."
	whatStands = "The account of an only owner is refused: say which organizations stand in the way, and ask to delete one only if the person says that it goes too."
	whoseYes   = "Only you can say yes: open this page and type your own password, the one you run the service with. The customer can't open it and is not asked."
)

type askOut struct {
	What  string `json:"what"`
	ID    string `json:"id"`
	Page  string `json:"page" jsonschema:"the address on which the person you work for says yes or no"`
	Until string `json:"open_until"`
	Tell  string `json:"tell_them" jsonschema:"say this to them beside the address"`
}

// askTools adds the tool that asks. looks says that the agent may also look, and so be told names.
func (s *Server) askTools(srv *mcp.Server, looks bool) {
	add(srv, askToDelete, "Ask for the deletion of an organization or of an account. Nothing is deleted by this: it "+
		"prepares the question and gives the address of its page. "+whoAnswers+" The question is open for a day. "+
		whatStands+inShort, mcpserver.Mutating(),
		func(ctx context.Context, in askIn) (askOut, error) {
			use := callOf(ctx)
			q, err := s.main.AskDeletion(in.What, in.ID, in.Reason, use.by)
			use.logged = wrote(err)
			var only *service.OnlyOwnerError
			if errors.As(err, &only) {
				err = goesFirst(only, looks)
			}
			if errors.Is(err, service.ErrNotFound) {
				err = refusal("there is no such organization or account")
			}
			if err != nil {
				return askOut{}, err
			}
			return askOut{What: q.What, ID: q.About, Page: s.pages + q.ID, Until: q.Until.Format(time.RFC3339), Tell: whoseYes}, nil
		})
}
