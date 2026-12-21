# UI

How screens are designed, built and checked. Read by `brainstorm`, `write-spec`, `write-task`, the `screen-builder`, the `ui-checker` and the gap analysis.

## Where the design is

- **What is live today:** `static/app.css` (tokens and component classes), the templates, and `docs/design/specs/2026-09-09-nocturne-admin-redesign-design.md`.
- **The Formward redesign:** `planning/design/`, once it is made. It then holds the screens, tokens and a list of every state, numbered `<place>.<screen>.<n>`, such as `forms.list.1`. From then on it is the truth and this section points to it.
- **A state a phase needs and no design draws** is drafted in the plan step from the live design system, shown to the owner, approved, and added there. Copy Claude wrote is `(default)` until approved.

## From design to tests

- **Each state the phase builds is a spec criterion**, named by its number.
- **Each task names its states** (`Handoff:`). The brief carries them.
- **A template test per state**, with data full enough to take every branch, and a browser test for each flow across states.

## Building against it

- **Search the templates for a part before adding one.** One shape, one partial.
- **Every screen has every state**: empty, loading, error, refused, over a limit, light and dark where the design has both.
- **Tokens and classes are the design's.** No `<style>` block and no literal colour in a template.
- **Copy is the design's, word for word.** Buttons name the action.
- **Every action works without JavaScript.**
- **Hosted-only screens** (sign-up, organizations, members, plans, billing, limits) never show in a self-hosted install, nor does a link to one.
- **Accessibility:** WCAG 2.2 AA. Every action by keyboard, visible focus, status never by colour alone, 44 px targets at phone width.
- **Icons** from the sprite; fonts and scripts vendored, never from another host.

## Checking it

- `ui-checker` after each task that builds or changes a screen, against its states, at the brief's widths and themes.
- The phase's gap analysis compares every state the phase touched with its design.
- Screenshots go in `planning/qa/phase-N/`, never with a real person's data in them.
