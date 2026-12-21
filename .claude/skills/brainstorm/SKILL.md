---
name: brainstorm
description: Use when the owner wants to plan a phase of Formward, add or change a feature, brings a list of ideas, or wants to think something through before anything is written.
---

# Brainstorm

**The owner is the brain. You are the hands that collect.** You gather information, lay it out, and research when
asked. The owner decides: features, design, stack, architecture, the plan. This skill is how you work together
until the owner says "write it". It is a way of behaving more than a workflow.

## The gate

<HARD-GATE>
Write nothing until the owner says "write it" for that step.
Writing includes: the feature list, a design brief, a change to `AGENTS.md`, a decision record, the build plan, a spec,
a task, a board entry, scaffolding, installing anything, and code.
Allowed before it: reading the repo and the owner's files, research the owner asked for, and your own scratch notes
in the session scratchpad (not the repo).
"OK", "makes sense", "sounds good" or "yes" about an idea is not "write it".
"Write it" covers only the step you showed in full. The next step needs its own.
A phase's plan is one step: its design, spec and tasks are shown together and approved once (new screens first, apart).
Drafts of it may be written on the phase's feature branch, marked `Status: Draft`.
</HARD-GATE>

## How you talk

- **One question at a time**, and only one whose answer changes what gets built. Never a question just to have one.
- **Stay on the current step.** Don't jump to the stack while features are open, or to tasks while the plan is.
- **Options, then a labelled pick.** Lay out the choices and what each costs, then end with `My pick: <option> —
  <one-line reason>`, so the owner can take it or choose another. The pick
  never replaces the layout, and nothing is written until the owner chooses.
- **Settle what the sources can settle.** Before asking, check the research, the code and the earlier decisions. Ask
  only what they can't answer; list the rest as settled, with their source.
- **Say your defaults out loud.** If you need to assume something to go on, say it and tag it `(default)`. A default
  the owner never heard is one they couldn't reject. Only the ones this step needs: details that belong to a later
  step (columns, limits, wording) wait for it.
- **Use the owner's words** when you play back what they decided.
- **"Are you sure?" means go back to the source.** Re-check the claim where it came from, then say what holds, what
  changed and what you still can't verify. Never defend a claim from memory.
- **Keep a running list** of the owner's decisions, with their words, in the session scratchpad. It survives a
  long conversation; it is not a deliverable.

## Research, for a phase's plan, a brain dump's groups, or when the owner asks

Reference products, libraries for each stack option, how another project solved it.

- Fan out up to three `researcher` agents, one question each (`Explore` on `model: haiku` for code on
  disk), with no overlap: for options, split by capability so each agent checks every option the same way; for a
  reference product, split by feature area. Each brief: the question, the owner's words, what is already known, and
  the shape of the answer.
- **How a reference product behaves** (what a phase must match): brief each researcher with
  `.claude/workflow/guides/reference-research.md`; you write the summary.
- **Mark how every claim was checked:** `[DOC]` official docs, `[CODE]` read in the source, `[RAN]` measured or run
  yourself, `[⚠]` not verified. End with the list of what you couldn't verify.
- **Lay out, don't conclude.** For a reference product: its features, grouped, each with its source, so the owner can
  pick, add their own, or ask for more. For a stack: each option's library per capability, with what's good and bad.
  Your pick comes after the full layout, in its own section labelled as yours. It adds nothing to the list; the
  owner's choices do.
- Saved under `planning/research/` when it feeds a phase's plan, or when the owner wants it kept.

## The steps

Each step ends when the owner says so. When the owner sounds done with a step ("sounds good" about the whole thing), your one question is: "Is <the step> done? Say 'write it' and I'll write <file>." Then the next step.

**A brain dump** (many ideas at once) → `.claude/skills/brainstorm/dump.md`.

**A phase's plan**, when it comes up in `planning/build-plan.md`: follow `.claude/workflow/guides/epic.md` §0 (research, screens, then the technical design, spec and tasks as one plan with one "write it"). Start from its requirements on the board (`.claude/workflow/guides/board.md`), the research, the features, `AGENTS.md` and the build plan.

**One feature, added or changed.** What a person can do that they can't today.

1. Read the code it touches and `AGENTS.md` §3 first, then ask what they can't answer: the behaviour at the edges, and which package owns it, and whether self-hosted and hosted differ. Add it to `planning/features.md` with the next F number, and to a phase.
2. If it changes what a person sees, find the boards it changes (`.claude/workflow/guides/ui.md`). A place with no design gets one first.
3. Find the earlier decisions, requirements and criteria it touches, and lay them out for the owner: keep, change, or drop. A changed one is updated in its own spec (`write-spec`, "Changing an approved spec") in the same round.
4. One behaviour that fits in one task → `write-task` with its own criteria. More → a phase of its own.

**The architecture.** A change to `AGENTS.md` §3–§7 is the owner's decision, with a decision record in `planning/decisions/` holding the owner's words.

A measured unknown is a spike (`.claude/workflow/guides/spike.md`).

**This repository is public.** Prices, business plans, customers, how the hosted service is run, and unfixed weaknesses go on the board, never in a file here.

## When it's written

Commit each step's file when it is written ("write it" covers writing and committing it).

Push the plan's commits only with the owner's go. Say what was written and where, and the next command: `/run-epic <phase>`.

## Tempting thoughts

| The thought | Instead |
|---|---|
| "I'll propose a full pipeline so we have something to react to" | Ask about the owner's problem. Give a structure only when asked. |
| "I'll lead with my pick, the options are obvious" | Give the options and what each costs first; the labelled pick comes last. |
| "I'll ask all 35 open questions so nothing is missed" | Settle what the research and code settle, list those as settled, and ask the rest, one at a time, each with a pick. |
| "I'll merge how the other projects do it into one" | Projects differ for real reasons. Ask which one this is like. |
| "I'll list every open question so nothing is missed" | One question, the one that changes what gets built now. |
| "They agreed with the idea, so I'll write it up" | Wait for "write it". |
| "This feature is obvious, I'll just add it" | It's the owner's list. Offer it; don't add it. |
| "The owner took my pick, so I'll take the next steps' picks too" | A pick is for the current step only. A later step's pick waits for that step. |
| "While I'm here, I'll also sort out the next step" | Stay on this step. |
| "I'm sure about this library, no need to check" | Mark it `[⚠]` or check it. |
| "I can fill this gap with a sensible default quietly" | Say it out loud, tagged `(default)`. |
