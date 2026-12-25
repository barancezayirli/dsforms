# T8 · build stage

What each role may do stands in `internal/roles`, one table. Every route and every tool names its
action or why it needs none; a button asks the same action as its route.

## A later route or tool

- A route of the app, in `appRoutes`: `may(roles.Delete).Post("/admin/…", h.Method)`. The question is
  asked before the form is read. A route that asks nothing: `handler.Open(r, "why").Get(…)`. Outside
  `appRoutes`: `base.Asking(r, action, before)`. `handler.Routes` is what both give.
- A tool: add it to `toolActions` in `internal/mcpserver/role.go`. One that is missing there is,
  for every role, a tool that does not exist. An install refuses no tool.
- A template: `{{if .Can "delete"}}`, `$.Can` inside a `range`. Trim the added lines (`{{- if`) so that
  an install gets the same bytes: `go run planning/progress/phase-2/T2-same.go <before> <after>`.
- A new action: the table in `internal/roles`, the table of its test, and, where "changed" and "do
  that" are not the words, `refusals` in `internal/handler/admin_roles.go`.
- The words of a refusal say "owners and admins". A route that only an owner may use needs words of
  its own there, and on `templates/role_no.html`.

## Where the role comes from

- A page: `members` in `hosted.go` reads it at each request (`roles.With`). An install: `everyone` in
  `main.go`.
- An agent: `verifyMCPToken` reads the role of the token's maker at each request, into
  `TokenInfo.Extra[mcpserver.RoleKey]`.
- Who is named on a refusal: `handler.Team`, which `inOrganization` in `hosted.go` answers.

## Decisions

- What a member may not see is taken out by `store.Form.WithoutAddresses`, through `Base.shown` for
  pages and in `list_forms` for agents. `webhook_set` stays true where there is a chat.
- Approving a connected app (`OAuthHandler.Mount`) asks nothing: every role may connect its own.
- A member's empty pages say what will show there, with no button.
- The refused page marks nothing in the menu, as drawn.
- `service.Role` and `roles.Role` hold the same words; `hosted.go` turns one into the other.

## After the review

- A tool that does not exist is answered in the server's own words for every caller. A list of
  tools that a role decides says it is for its caller alone (`CacheScope` private).
- A refusal sets the organization's name apart with `isolate`, which also drops direction signs
  typed in it. Deleting under `/admin/waitlists` is refused as removing somebody.
