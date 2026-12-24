# T12 · build stage

Steps a to e are built, and the fix round after the strict review.

## Where it is

- The one box: `internal/handler/limits_box.go` (`Asking.Reached`, `Waits`, `Hidden`, `Released`, `Mail`, `Whom`). Every limit goes through it.
- The plan's page: `internal/hosted/plan.go` fills `handler.PlanData` (`limits_page.go`); `templates/plan.html`; `Main.Agreed`, `Forms`, `People`.
- Pages ask for the box with `handler.PlanAsked` (`Base.Plan`), made in `internal/hosted/asking.go`.
- What "Not spam" left to wait is carried as numbers in the notice; `Base.Shell` makes the box of them (`limits_released.go`), so it is the next page that has it, whichever that is. The quarantine page draws it under its head, the others where a notice stands.
- What waits is asked on the service alone (`Base.whatWaits`): a page of an install asks what it asked before.

## Words of whoever runs the server

A page of an install keeps its words; the service says its own (`.Hosted`; for the page of a failure `asOnTheService`, `pages.go`).
A tool has one text for both. Changed on an install, and listed in `T2-same.go` (`reworded`), so that only these may differ:

| Before | After |
|---|---|
| held by a self-hosted Formward instance. | held in Formward. |
| removed where this server recognises them | removed where they are recognised |
| omitted unless this instance is configured to share it | omitted unless addresses are shared here |
| either this instance does not share addresses | either addresses are not shared here |
| either it was an address this instance does not share | either it was an address and addresses are not shared here |
| this form inherits the instance-wide threshold | this form has no threshold of its own and the default holds |
| because this instance does not share them | because addresses are not shared here |
| Database statistics | Statistics |
| Overall counts for this Formward instance: | Overall counts: |
| which the operator can still see in the admin | which can still be seen in the admin |
| List the operator's allow and block rules | List the allow and block rules |

`T2-same.go 4bc36a6 HEAD`: 0 differences.

## What came in, and the design's §2

- Two new columns, `forms.came_in` and `waitlists.came_in`, written in the write of `ReleaseWaiting` (`internal/store/came_in.go`). Always empty on an install.
  Each keeps how many came in, when the last did, up to where each person (by user id) was told, and how many had come in after each release, so that nothing from before somebody joined counts for them.
- The missed emails are said to be on their way for 24 hours after the last came in.
- A page tells a person only when they look at it (`limits_came_in.go`), as the last thing it asks. It stays news for a month.
