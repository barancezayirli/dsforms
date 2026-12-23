# T11 · build stage

Commits `2f89b74` (a panic costs its call alone), `cb15074` (whose tokens, apps by place), `b7dc42a` (approving, the pages, the plan, who marked), `8620f2c` (the box is the notice part). `T2-same.go 4bc36a6 HEAD`: 0 differences. `e2e/agents.spec.ts`: 7 of 7.

## Where it is

- Rules: who may end what is `roles.Who.MayEnd`; a scope asks `mcpserver.Scope.Asks()`; who marked a message is `store.MarksFor`.
- Front door (`hosted.go`): registering and tokens for the whole service; approving is handed to the chosen organization. What its pages ask the main database: `internal/hosted/agents.go`.
- `/mcp` without agents in the plan: `planOfAgents` (`mcp.go`), after the token is checked.
- The box of a plan without agents: `agentsBox` (`internal/handler/limits_agents.go`), drawn by the part `notice` with a title and a button. T12's limit boxes use the same.

## Decisions

- No stylesheet changed: the box takes the rules of `notice`, so an install's bytes stay. Its corners and spacing are those of a notice.
- An admin and a member are told which owner to ask, with "Ask us for more" below it too: the written tests ask a member for that button.
- Registering: 10 at once and 10 a minute from a place, and 20 apps of a place that nobody has let in are kept. An app keeps an hour.
- Choosing another organization starts the ticks anew. With JavaScript the change sends the page's form, with the app's own scripts.
- "Show its forms" grants nothing and stands in `needNoQuestion`.

## Pictures

In the session's scratchpad, `p2t11-shots.aCHg69`: the choice (with and without JavaScript), no organization, approving and the tokens without agents (owner, admin), an owner's list with another's token; 320 and 1280, light and dark.

## Left for later

- T9, at the merge: from "Name your organization" back to the app's question.

## Gate, and what is open

- `run-gates.sh`: exit 1 at the test check, which lists `question_test.go` and `e2e/support/hosted.ts` until a test author accepts them. The other steps were run by their own commands: self-test, format and lint pass.
- `test-changed`: all packages pass but two. Root went over 5 minutes at a load of 150; alone with `-race` it passes (202 s, 91.5%). `internal/underway` passes alone 6 of 6: two child test processes wrote one coverage file.
- Browser tests: 769 of 770. `accounts.spec.ts` "every page, form and sentence that only the service has" does not open the page of approving, so it sees none of the words `partsOf` names for it. It needs a test author.
