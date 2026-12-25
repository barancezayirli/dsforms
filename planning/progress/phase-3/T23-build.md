# T23 · build stage

## What is where

- `internal/handler/limits_box.go`: "See plans", "Ask us for more" and "can change the plan", each once. `Asking.Way` is the button, `Asking.Box` the box, `Asking.ForAgent` the sentence for an agent.
- `internal/hosted/asking.go` `plansFor`: whether a plan on sale helps, from `Main.WithEachPlan`. Asked only where Stripe is set up.
- `internal/hosted/organizations.go`: the box of a second free organization, which names the free one (`Main.FreeOneOwned`).
- `internal/mcpserver`: `Options.HiddenMore` follows why a text is kept back; `mcp.go` does the same for a plan without agents.

## After the strict review

For forms and people a plan helps where it has room for one more than there are; for messages and emails where its number is higher. The free organization is named wherever its box leads to the plans.

## Open

- From the limit box of an owner who pays already there is no plan to choose until T24.
- `internal/handler` is at 89.1% by its own tests (89.4% before), `internal/hosted` at 74.6% (74.9%): what T23 adds there is proven by the root tests.

## Red on phase-3/T22-lists too

`TestWhatTwoPagesShareIsWrittenOnce` and `TestEveryPageIsMadeFromTheSharedParts` (the part `plan-has`), `TestWhatAPageHasNamedGoesWithItsDay`, `TestAfterAnHourItIsStillFound`, `TestItIsAskedForMoreAndMoreSeldom`, `TestWhatIsWrittenLaterIsOfItsOwnWay`, and part 3 of the two write sweeps of `internal/service/failing_test.go`.

`Test change: internal/service/failing_test.go asks FreeOneOwned and WithEachPlan.`
