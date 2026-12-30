package mcpserver

import (
	"context"
	"errors"
	"fmt"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tool try_block_rule: what a block rule would have caught, before there is one.

const tryBusy = "a rule is being tried already; call again in a moment"

const (
	// triedOn is how many of the newest messages a rule is tried on, and triedNamed how many of
	// those that it would have caught are given.
	triedOn    = 1000
	triedNamed = 10
	// triedAtOnce is how many messages are read together.
	triedAtOnce = 100
)

type tryRuleIn struct {
	Type  string `json:"type" jsonschema:"email, domain or keyword"`
	Value string `json:"value"`
}

type tryRuleOut struct {
	LookedAt    int             `json:"looked_at" jsonschema:"how many of the newest accepted and held messages were tried"`
	Accepted    int             `json:"accepted" jsonschema:"how many in the inbox the rule would have held"`
	Held        int             `json:"held" jsonschema:"how many held ones it would have held too"`
	Submissions []submissionOut `json:"submissions" jsonschema:"the newest accepted ones that it would have held, ten at most"`
	Message     string          `json:"message"`
}

func (s *Server) registerTryBlockRule(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "try_block_rule",
		Title:       "Try a block rule",
		Description: "What a block rule would have caught among the newest messages. It adds no rule." + untrustedNote,
		Annotations: readOnly(),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in tryRuleIn) (*mcp.CallToolResult, tryRuleOut, error) {
		if err := requireSetup(req, true); err != nil {
			return nil, tryRuleOut{}, err
		}
		if err := requireScope(req, ScopeRead); err != nil {
			return nil, tryRuleOut{}, err
		}
		rule, wrong := setup.Tried(in.Type, in.Value)
		if err := refused(wrong); err != nil {
			return nil, tryRuleOut{}, err
		}
		// One at a time: each reads up to a thousand messages.
		if !s.trying.TryLock() {
			return nil, tryRuleOut{}, errors.New(tryBusy)
		}
		defer s.trying.Unlock()
		out, err := s.tryRule(ctx, req, rule)
		if err != nil {
			return nil, tryRuleOut{}, broke("try_block_rule", err)
		}
		return guarded(out)
	})
}

// tryRule reads the messages in pieces, so that few are held at once, and stops when the caller
// is gone, or with what it has after the time that tagging has.
func (s *Server) tryRule(ctx context.Context, req *mcp.CallToolRequest, rule screen.Rule) (out tryRuleOut, err error) {
	there, err := s.store.ListFilterRules()
	if err != nil {
		return out, err
	}
	out = tryRuleOut{Submissions: []submissionOut{}}
	rules := map[string]fields.Rules{}
	var named []store.Submission
	var after store.Place
	for until := s.now().Add(longestTagging); out.LookedAt < triedOn && s.now().Before(until); {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		page, err := s.store.LastMessages(after, min(triedAtOnce, triedOn-out.LookedAt))
		if err != nil {
			return out, err
		}
		if len(page) == 0 {
			break
		}
		for _, sub := range page {
			out.LookedAt++
			after = store.Place{At: sub.CreatedAt, ID: sub.ID}
			of, known := rules[sub.FormID]
			if !known {
				if of, err = s.store.FieldRules(sub.FormID); err != nil {
					return out, err
				}
				rules[sub.FormID] = of
			}
			sender, _ := of.Address(sub.Data)
			if !screen.Caught(rule, there, sub.Data, sender, sub.IP, sub.SpamScore, sub.HeldThreshold) {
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
	does, is := screen.ThereAlready(rule, there)
	switch {
	case screen.CountsAlready(rule):
		out.Message += " The filter counts this word by itself already, so a rule for it would change nothing."
	case is && does.Type == screen.TypeDomain && does.Value != rule.Value:
		out.Message += " The rule for the domain " + does.Value + " covers this already, so another one would change nothing."
	case is:
		out.Message += " There is a rule for this already, so another one would change nothing."
	}
	return out, nil
}
