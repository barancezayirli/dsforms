# T11 · build stage

Commits `2f89b74`, `cb15074`, `b7dc42a`, `8620f2c`; the fix round `9c2ba1d` (what a place is) and `5e4676e`. `T2-same.go 4bc36a6 HEAD`: 0 differences.

## Where it is

- Rules: who may end what is `roles.Who.MayEnd`; a scope asks `mcpserver.Scope.Asks()`; whose a mark is goes by `store.MarksFor`, from `Base.reasons` for the pages and `Server.reasons` for the tools.
- Front door (`hosted.go`): registering and tokens for the whole service; approving is handed to the chosen organization. What its pages ask the main database: `internal/hosted/agents.go`.
- `/mcp` without agents in the plan: `planOfAgents` (`mcp.go`), after the token is checked.
- The box of a plan without agents: `agentsBox` (`internal/handler/limits_agents.go`), drawn by the part `notice` with a title and a button. T12's limit boxes use the same.

- What is kept: `internal/access/shared_apps.go` (place, all together, each person's looking in `oauth_looks`, apps of a person); tokens of a person in `CreateAPIToken`.
- A place: `ratelimit.Place`, by `handler.CountedAs` on requests that the front door marks.

## Decisions

- No stylesheet changed: the box takes the rules of `notice`; the choice and its button stand apart by `field-picks`.
- A full person is told in the same box. An exchange that would be one too many is `invalid_grant`, and leaves the code unused.
- The pages' reader takes the page's own store, which embeds `reasoned`, so no handler test needed a new field.
- Registering: 10 at once and 10 a minute from a place, 20 waiting apps of a place, 10,000 in all.
- Room among all goes from the place with the most; among equals what nobody looks at, then the oldest.

## Pictures

`/private/tmp/claude-501/s/304821669649/scratchpad/p2t11-shots2.001RWn` (this round: the choice with and without JavaScript, no organization, the box by role, 50 apps, 100 tokens; 320 and 1280, light and dark). The first round is in `p2t11-shots.aCHg69` beside it.

## For later tasks

- T9, at the merge: from "Name your organization" back to the app's question, to the end; its box is `agentsBox`'s.
