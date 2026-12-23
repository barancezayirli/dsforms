package mcpserver

import (
	"context"
	"slices"

	"github.com/barancezayirli/formward/internal/roles"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// What the agent of each person may do: what whoever made its token may do now, beside the
// scopes of the token. The servers are one for everybody, so this is asked at each call.

// toolActions is what each tool asks for. One that is not here is refused to everybody but
// whoever may do everything.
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
// it before the tool is reached.
func (s *Server) byRole(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		may := func(tool string) bool {
			action, _ := ActionOf(tool)
			return s.who(req.GetExtra()).Can(action)
		}
		if call, ok := req.(*mcp.CallToolRequest); ok && !may(call.Params.Name) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: notTheirRole}}}, nil
		}
		result, err := next(ctx, method, req)
		if list, ok := result.(*mcp.ListToolsResult); ok && err == nil {
			// The list is the server's own, so what is left out is left out of a copy.
			shown := *list
			shown.Tools = slices.DeleteFunc(slices.Clone(list.Tools), func(t *mcp.Tool) bool { return !may(t.Name) })
			return &shown, nil
		}
		return result, err
	}
}
