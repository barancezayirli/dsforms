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

type askOut struct {
	What  string `json:"what"`
	ID    string `json:"id"`
	Page  string `json:"page" jsonschema:"the address on which the person you work for says yes or no"`
	Until string `json:"open_until"`
}

func (s *Server) askTools(srv *mcp.Server) {
	add(srv, askToDelete, "Ask for the deletion of an organization or of an account. Nothing is deleted by this: it "+
		"prepares the question and gives the address of its page. Give that address to the person you work for, who says "+
		"yes there with their password, or no. The question is open for a day. The account of an only owner can't be "+
		"asked for before their organizations.", mcpserver.Mutating(),
		func(ctx context.Context, in askIn) (askOut, error) {
			use := callOf(ctx)
			q, err := s.main.AskDeletion(in.What, in.ID, in.Reason, use.by)
			use.logged = wrote(err)
			var only *service.OnlyOwnerError
			if errors.As(err, &only) {
				err = goesFirst(only)
			}
			if errors.Is(err, service.ErrNotFound) {
				err = refusal("there is no such organization or account")
			}
			if err != nil {
				return askOut{}, err
			}
			return askOut{What: q.What, ID: q.About, Page: s.pages + q.ID, Until: q.Until.Format(time.RFC3339)}, nil
		})
}
