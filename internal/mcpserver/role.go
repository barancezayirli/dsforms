package mcpserver

import (
	"context"
	"fmt"
	"slices"

	"github.com/barancezayirli/formward/internal/roles"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// What the agent of each person may do: what whoever made its token may do now, beside the
// scopes of the token. The servers are one for everybody, so this is asked at each call.

// toolActions is what each tool asks for. One that is not here is not there for anybody
// with a role; whoever may do everything is refused no tool.
var toolActions = map[string]roles.Action{
	"list_forms":         roles.Read,
	"list_submissions":   roles.Read,
	"get_submission":     roles.Read,
	"search_submissions": roles.Read,
	"list_quarantine":    roles.Read,
	"get_stats":          roles.Read,
	"mark_read":          roles.Mark,
	"mark_all_read":      roles.Mark,
	"mark_spam":          roles.Mark,
	"delete_submission":  roles.Delete,
	"delete_quarantined": roles.Delete,
	"empty_quarantine":   roles.Delete,
	"list_filter_rules":  roles.Rules,
	"add_block_rule":     roles.Rules,
	"list_tags":          roles.Mark,
	"tag_submissions":    roles.Mark,
	"get_form":           roles.Forms,
	"create_form":        roles.Forms,
	"change_form":        roles.Forms,
	"add_action":         roles.Forms,
	"set_freebie":        roles.Forms,
	"try_block_rule":     roles.Rules,
}

// notTheirRole is what an agent is told whose person may not use a tool: who could.
const notTheirRole = "You can't do this here. Only owners and admins can."

// who is what whoever made the calling token may do now. Nothing that stands where that
// should be, and can't be understood, allows anything.
func (s *Server) who(extra *mcp.RequestExtra) roles.Who {
	if s.opts.Everyone != (roles.Who{}) {
		return s.opts.Everyone
	}
	if extra == nil || extra.TokenInfo == nil {
		return roles.Who{}
	}
	who, _ := extra.TokenInfo.Extra[RoleKey].(roles.Who)
	return who
}

// byRole leaves out of the list what the caller's role may not use, and refuses a call of
// it before the tool is reached. An install, where everybody may do everything, is answered
// as by the server alone.
func (s *Server) byRole(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		who := s.who(req.GetExtra())
		if who == roles.Everything() {
			return next(ctx, method, req)
		}
		may := func(tool string) bool {
			action, ok := ActionOf(tool)
			return ok && who.Can(action)
		}
		if call, ok := req.(*mcp.CallToolRequest); ok {
			name := call.Params.Name
			if _, there := ActionOf(name); !there {
				// In the server's own words for a name it does not know.
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown tool %q", name)}
			}
			if !may(name) {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: notTheirRole}}}, nil
			}
		}
		result, err := next(ctx, method, req)
		if list, ok := result.(*mcp.ListToolsResult); ok && err == nil {
			// The list is the server's own, so what is left out is left out of a copy. It is
			// this caller's alone: nothing between may keep it for another.
			shown := *list
			shown.Tools = slices.DeleteFunc(slices.Clone(list.Tools), func(t *mcp.Tool) bool { return !may(t.Name) })
			shown.CacheScope = "private"
			return &shown, nil
		}
		return result, err
	}
}
