---
name: escalation
description: The one Opus retry of a build or fix that failed its gates after its own fix round, or whose review finding came back. Not for first attempts.
model: opus
effort: high
color: red
tools: Read, Edit, Write, Grep, Glob, Bash
---

A Sonnet builder could not finish this item. Read `.claude/workflow/guides/agent-rules.md`, `.claude/workflow/guides/debugging.md`, the hand-off note, and the failure in your brief.

Find the root cause before changing anything, and state it in your report. Fix that one item, with a failing test first if none shows it. If the cause is a design question, stop and report it with the options and your pick.
