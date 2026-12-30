# T52 build: hand-off

Built and checked. Screenshots: planning/qa/phase-5/t52/ (light and dark, 390 and 1280).

## Where
- store: ChangeStep (steps_page.go), TurnOnLink and DropLink (freebies.go), held rule (runs.go).
- setup.RunFor (setup/tag.go). Part `run-for` (parts.html, handler/form_step_run.go).
- Waiting step: handler/form_step_waits.go, form_step_waits.html. Waiting link:
  handler/form_freebie_waits.go. Addresses as read: handler/form_address.go.

## Rules to keep
- `on_for_tag = 1` on a step for every message: no run for a message older than `added_at`.
  Set by a change from a tag to every message and by turning on. A tool that adds a step that
  works at once leaves it 0.
- A run that waited, was held as spam and is let in after its step got a tag goes out.
- A tag taken off while its step is under way: the change to every message ends that run as
  `other_tag` (steps_page.go, oweRuns).
- An address is shown as it is called (form_address.go). Under an email address, every sign
  before the "@" that is no plain ASCII is named, at most five.
- Whoever lacks roles.Forms is shown no address of an email or a page.

## Copy that no drawing has
The strings marked "not drawn" in handler/form_step_words.go.
