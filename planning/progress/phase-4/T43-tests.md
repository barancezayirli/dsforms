# T43 · the test stage

Branch `phase-4/t43-plan`, from `feature/phase-4` at 62af025f. All 15 cases have a test. The tests of `agents` ask for every feature now; what is new stands in `*features_test.go` beside them.

## Where they are
- `internal/plan`: one question, an exception through its last day in UTC, an install, a switch added later.
- `internal/pay`: each combination, a product from before (`NotSet`), wrong values, an extra.
- `internal/service`: command, exception and Stripe each keep every combination; lost and gained at once; not readable is an error; a database of phase 2 and of phase 3. `planned(…, has)` and the made-up list have every feature or none, so all of `standing_test.go` asks for them: the 1st of the month, a month that isn't paid, an end.
- `internal/cli`: `plan check`, `plan list`, `plan set`, `org exception`, `org list`, the usage.
- `internal/handler`: the part, for owner, admin and member; `limits_plans_test.go` has it among all other boxes.
- `internal/hosted`: the plan's page, what was agreed, which plan on sale helps.
- Root `hosted_features_test.go`: page, cards and page before a change say the same; held until the day the smaller plan begins; no message waits. The guide: `hosted_stripe_test.go`.

All were seen green against a throwaway build, and 17 wrong ones tried on it: 16 caught. The last changes nothing: every change of a plan names all columns, so the rule that notes whom to look at fires anyway.

## Stubs (`panic("todo")`)
`plan.InForce.Has`, `plan.NoLimits.Has`, `pay.NotSet`, `handler.Base.NotInPlan` (`limits_features.go`). The fields stand in `plan.Plan`, `plan.Change`, `pay.Plan` and `handler.Plans`, and nothing reads them yet. `plan.AllFeatures` has the four.

## Defaults
- (default) `Feature` is spelled as Stripe's setting and the column: `own_name`. In a command it is `own-name`, in an error of `internal/plan` "own name".
- (default) A missing setting is told by `plan check` on its normal output, with a good end. A missing `agents` stays a mistake.
- (default) `NotInPlan` gives box, in, error. Error without a box: can't say. A member gets "no" without a box and is not told of plans. Agents keep their own box, which a member sees, as today.
- (default) Lists have the columns TWENTY, FREEBIE, OWN-NAME after AGENTS.

## What trips in the build
- `TestTheSettingsThatAreKnownAreThoseThatAreRead`, `TestTheGuideNamesEverySettingOfAPlan`, `TestEmailsAreOneNumber`, `TestNoneOfSomethingIsNotIncluded` (ticks), `TestEachLimitLeadsAnOwnerToThePlans` (count): widened already, but for the guide, which reads `pay.Settings`.
- `TestEveryPlaceThatNamesALimitSaysWhatToDo`: put the function with the words of the part on `inTheirPlace`, with `TestEachLimitLeadsAnOwnerToThePlans`.
- `TestWhoeverLearnsOfALimitIsKnown` finds calls of `NotInPlan` and `Has(plan.X)` too: T36, T41 and T44 name theirs in `limitPlaces`.
- `internal/cli/hosted.go:75` turns "held days" into "held-days"; "own name" needs the same.
- `e2e/support/hostedfolder/main.go:137` makes new plans without the three, which is refused then; with it `plenty` and `columns` in `e2e/support/hosted.ts:39`. Not run here.
- The made-up shops (`ofStart`, `ofSmall`, `ofBig`, `till_test.go`, `sells`, `newShop`, `e2e/support/stripe.ts`) stay products from before. They need no change.
- Red until the build because a new plan by command needs the three: every test with `smallPlan` or `bigPlan` in `internal/cli`, `offices_test.go`, `hosted_commands_test.go`, `hosted_start_test.go`.
- Green today for another reason (an unknown setting is refused): `TestAWrongSettingIsNamed`, `TestWhereOneOfTheThreeIsWrongNothingIsTaken`. A wrong build turns them red.

## Nobody drew
Drawn is `settings.branding.plan` alone: its title and picture are held. "Upgrade to …" in it is not: today's boxes never say it. The rest is not decided here; tests look for "Twenty", "freebie" and "name", and "not in your plan".
- The part for Twenty and for the freebie. `form.freebie.plan` is about email.
- What an admin and what a member see of each, and the page where the plan can't be read.
- How the three are called on the plan's page and the cards, in what was agreed, and in what stops.
- The part where no plan on sale has it: "Ask us for more", as with every limit.

## Not here
Runs that are left out or wait (E12, E13) come with T36, T41 and T42, the name with T44. Here only the answer is tested.
