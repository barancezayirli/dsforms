package mcpserver

import (
	"context"
	"log"
	"runtime/debug"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// brokeInside is what an agent is told of a call that broke.
const brokeInside = "Something went wrong."

// keepsItsPanic answers a tool that panics as an error of that call. The library runs each
// request beside the one that came in, where nothing else catches a panic, and it would end
// the program. The log names the tool and where it broke, never what was thrown, which can
// hold what a stranger wrote.
func keepsItsPanic(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (result mcp.Result, err error) {
		defer func() {
			if recover() == nil {
				return
			}
			what := method
			if call, ok := req.(*mcp.CallToolRequest); ok {
				what = call.Params.Name
			}
			log.Printf("mcp: panic in %q\n%s", what, debug.Stack())
			result, err = &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: brokeInside}}}, nil
		}()
		return next(ctx, method, req)
	}
}
