# T12 · build stage

Steps a to d are built. Step e (what came in) waits for T13, which changes the same write.

## Where it is

- The one box: `internal/handler/limits_box.go` (`Asking.Reached`, `Waits`, `Hidden`, `Released`, `Mail`, `Whom`). Every limit goes through it.
- The plan's page: `internal/hosted/plan.go` fills `handler.PlanData` (`limits_page.go`); `templates/plan.html`; `Main.Agreed`, `Forms`, `People`.
- Pages ask for the box with `handler.PlanAsked` (`Base.Plan`), made in `internal/hosted/asking.go`.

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

## For step e, and the design's §2

- What came in, and who was told: a column on `forms` and one on `waitlists`, written in the write that lets in (`ReleaseWaiting`). Always empty on an install.
  Their names are written here when the step is built.
