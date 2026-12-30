package mcpserver

import (
	"context"
	"fmt"

	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tool try_block_rule: what a block rule would have caught, before there is one.

const (
	// triedOn is how many of the newest messages a rule is tried on, and triedNamed how many of
	// those that it would have caught are given.
	triedOn    = 1000
	triedNamed = 10
)

type tryRuleIn struct {
	Type  string `json:"type" jsonschema:"email, domain or keyword"`
	Value string `json:"value"`
}

type tryRuleOut struct {
	LookedAt    int             `json:"looked_at" jsonschema:"how many of the newest accepted and held messages were tried"`
	Accepted    int             `json:"accepted" jsonschema:"how many in the inbox the rule would have held"`
	Held        int             `json:"held" jsonschema:"how many held ones it matches"`
	Submissions []submissionOut `json:"submissions" jsonschema:"the newest accepted ones that it would have held, ten at most"`
	Message     string          `json:"message"`
}

func (s *Server) registerTryBlockRule(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:  "try_block_rule",
		Title: "Try a block rule",
		Description: "Count what a block rule would have caught among the newest messages, and name some accepted ones. " +
			"It changes nothing." + untrustedNote,
		Annotations: readOnly(),
	}, func(_ context.Context, req *mcp.CallToolRequest, in tryRuleIn) (*mcp.CallToolResult, tryRuleOut, error) {
		if err := requireSetup(req, true); err != nil {
			return nil, tryRuleOut{}, err
		}
		rule, wrong := setup.Tried(in.Type, in.Value)
		if err := refused(wrong); err != nil {
			return nil, tryRuleOut{}, err
		}
		out, err := s.tryRule(req, rule)
		if err != nil {
			return nil, tryRuleOut{}, broke("try_block_rule", err)
		}
		return guarded(out)
	})
}

func (s *Server) tryRule(req *mcp.CallToolRequest, rule screen.Rule) (out tryRuleOut, err error) {
	last, err := s.store.LastMessages(triedOn)
	if err != nil {
		return out, err
	}
	out = tryRuleOut{LookedAt: len(last), Submissions: []submissionOut{}}
	var named []store.Submission
	for _, sub := range last {
		if !screen.Caught(rule, sub.Data, sub.SpamScore, sub.HeldThreshold) {
			continue
		}
		if sub.IsHeld {
			out.Held++
			continue
		}
		out.Accepted++
		if len(named) < triedNamed {
			named = append(named, sub)
		}
	}
	if len(named) > 0 {
		names, err := s.formNames(tokenForms(req))
		if err != nil {
			return out, err
		}
		read, err := s.around(named...)
		if err != nil {
			return out, err
		}
		for _, sub := range named {
			out.Submissions = append(out.Submissions, s.toSubmission(sub, names[sub.FormID], read))
		}
	}
	out.Message = fmt.Sprintf("Tried on the last %d accepted and held messages. No rule was added. "+
		"A field that holds several values is tried whole and piece by piece, so the numbers may be slightly too high.", out.LookedAt)
	return out, nil
}
