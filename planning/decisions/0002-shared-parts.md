# 2. Every screen is built from one small set of shared parts

Status: Accepted (owner, 2026-12-21)
The owner's words: "make sure the design has shared components, not million small ones", "modularity also must".

## Why
The templates held 440 inline styles, 125 cards and 98 buttons written by hand. A change to the look had to be made in every page, and pages drifted apart.

## Decision
The parts are the list in `planning/designs/phase-1-groundwork.md` §3a. Parts that take only values are template parts in `templates/parts.html`; parts that hold other content are one CSS class each. A page brings no fixed inline style, no colour of its own and no class that the stylesheet lacks, and a test holds that.

## What follows
- A screen that seems to need a new part uses an existing one, or the design changes first. No page's task adds one on its own.
- `AGENTS.md` §6 no longer allows inline `style=` for one-off layout, only for a value the server works out.
