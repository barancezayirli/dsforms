# T23 · tests stage

The commit with `Tests: T23`. Red: `tdd.sh red -- go test <package> -run '^Name$'`, one at a time. Green from the start, as guards of what holds now: `TestEveryPlaceThatNamesALimitSaysWhatToDo` and `TestWhoeverLearnsOfALimitIsKnown` (each names a place that is added without the one part: tried with an email, a tool and a template), `TestWithoutStripeALimitIsWhatItWas`, `TestAnInstallKnowsNoPlans`. Gone over against a rough mend in a copy: green but for what needs the page of the plans, the field `text_hidden` and the switch without Stripe, which the mend didn't have.

| Item | Tests |
|---|---|
| AC40, R23: each limit on each page, as owner, admin and member, with a bigger plan sold, with the biggest one, and without Stripe | `TestEveryLimitLeadsToThePlans` over `limitPlaces` in `hosted_see_plans_test.go` |
| AC40: the words and the one button of each box; 1, 2, 3 and 5 owners, none known; no address of ours; hostile names | `internal/handler/limits_plans_test.go` |
| AC40, R3: the biggest plan, one that isn't sold any more, a plan with more of something else, an exception | `TestAPlanIsOfferedOnlyWhereItHelps` |
| AC40, R16: a change in Stripe counts at the next look, and no page asks Stripe | `TestWhatIsSoldCountsAtTheNextLook` |
| AC40, AC11: the button leads to a page that is there, with a plan that has more | `TestThePlansAreReachedFromALimit`, `e2e/pay.spec.ts` (320 px, the keyboard) |
| AC40: a second free organization: the first is theirs, handed on, left; whoever is in none; nothing else on sale | `TestASecondFreeOrganizationLeadsToThePlansOfTheFirst` |
| AC40, AC5: the four emails about a limit | `TestTheEmailsOfALimitLeadToThePlans` |
| AC40: a link of before, after the plan has changed or isn't sold, signed out, and as a member | `TestAnEmailThatWasSentBeforeStillLeadsToThePlans` |
| AC40, AC5: what an agent is told, and no address in it | `TestAnAgentIsToldWhoCanChangeThePlan` |
| AC5, AC42, R4: no word and no query more without Stripe; an install | `TestWithoutStripeALimitIsWhatItWas`, `TestAnInstallKnowsNoPlans` |
| R23: a place that is added later; the words stand in one place | `hosted_see_plans_guard_test.go` |
| How each state looks | `e2e/support/service-pages.ts` |

## For the builder

- One stub: `handler.More` has `Plans`, where the plans are and of what a plan on sale has more. Its zero value is today's behaviour. `moreOf` fills it, only with Stripe set up: an install, and a service whose Stripe was taken away, has rows of plans that were sold and is not to read them.
- "See plans", "Ask us for more" and "can change the plan" are each written in one place of `internal/handler`. `MoreBox`, `askForMore` and `templates/plan.html` have their own today.
- `Room` says which limit it is of. The boxes of emails, of agents and of what waits or is hidden have to say theirs.
- An agent: `text_hidden` and the 403 keep their words, and the sentence follows after a blank. The role is in the token (`mcpserver.RoleKey`); an owner's agent reads the words "See plans", and nobody's an address.
- A place that names a limit goes into `limitPlaces`, with the function that says it in `from`. One that rightly leads nowhere goes into `namesNoWay` or `learnsOfALimit` with the reason. A function that is renamed is renamed there.
- `askedBefore` has the queries of each page as they were. Fewer is fine.

## What T25 adds

With emails as an extra, the way to more emails is the extra, also where no plan has more: then `Plans` gets a second way for emails alone, with its own words and address, beside `Plans.Emails`. Until then an extra on sale counts as no help. The guard and `limitPlaces` stay; the expected words of the places with `emails` 0 or 1 and of the two emails about emails change.

## My choices

- Whether a plan helps is asked for each limit by itself: one with more forms is no answer to a full list of people. What an exception says holds beside every plan, so it is "Ask us for more" there.
- Anybody else reads "…, the owner, can change the plan." where a plan helps, as `plan.usage.admin` has it, and "Ask …, the owner, for more." where none does.
- Two or three owners are joined by "and"; more than three are counted, as today.
- The question before an email goes out ("or sooner with more emails") leads nowhere, as it can hold no link. The page of the email that waits has the box.
- Whoever is invited to an organization with no free place is still sent to who invited them, and reads nothing of its owners or plan.

## After the strict review

- For forms and people a plan helps where it has room for one more than there are, invites that wait among them: three rows of `TestAPlanIsOfferedOnlyWhereItHelps`. For messages and emails a higher number is enough, however much is used: `TestAHigherNumberHelpsHoweverMuchIsUsed`, green from the start.
- "You have a free organization already: Mine." wherever the box leads to the plans. With no plan on sale either sentence is right, and one that isn't theirs any more is never named. Without Stripe the sentence stays as it was.
