# A brain dump

When the owner brings many ideas at once (a new product's first list, or a batch of features and big changes for an
existing app), this flow turns them into a feature list and the epics to build it. Read by `brainstorm` when a
message holds more than a few ideas, or when the owner says "here's my list".

The brainstorm rules hold throughout: the owner decides, one question at a time, each with options and a labelled
pick, nothing written without "write it". Three things are the exception, so a long dump survives across
sessions: the idea file (the owner's own words, step 1), its group status lines, and each group's research file.
Research runs for every group without being asked: it is part of this flow.

## 1. Capture

Save the dump **word for word** (without anything the public must not read: `guides/board.md`) in `planning/ideas/<YYYY-MM-DD>-<slug>.md` under `## The dump`, and commit it. Never edit
the owner's text there; everything after works on copies.

## 2. Read and group

Split the dump into ideas and give each an id in the order the owner wrote them, **numbered across the repository**:
a new dump starts after the highest `I` in `planning/ideas/`, so `from I12` is never ambiguous. Then:

- **Merge duplicates**: the later one gets `[merged into I3]`.
- **Group by theme** (what a person does, not by technical layer): `G1 · Receiving messages`, `G2 · Sharing`…
- **For an existing app, place each idea** against `planning/features.md`, the specs and the code: `new`, `change F4`
  (it changes an existing feature), or `built F2` (it already exists; say where).
- **Mark what is unclear** with `?` and the one thing that's unclear.

Show the grouped list in full, with the group order you'd take (your pick). The owner regroups, merges, splits or
drops; "write it" saves it under `## Ideas`.

```markdown
# Ideas: <slug>
Source: the owner's dump, <date>. Route: new product | existing app.
Status: in progress

## The dump
<word for word>

## Ideas

### G1 · Receiving messages — status: todo
- **I1** Send a freebie to whoever fills in the form — new
- **I4** Pick the freebie from a list of files — new
- **I7** Replace the file without touching the form — change F3
- **I9** A download link by email — [merged into I1]

### G2 · Sharing — status: todo
- **I2** A page that shows the form — new ?(one style, or can owners change it)
- **I5** Export everything as CSV — built F6 (form → Export)
- **I8** Drag-and-drop form builder — [out] (owner, <date>)   (or [out of scope])
```

A group's status moves `todo` → `researched` → `answered` → `approved`. Update it as each step ends, so a new
session resumes at the first group that isn't `approved`.

## 3. Inspirations (when the dump names none, or asks to find them)

From the product idea and the groups, list 5–10 candidate reference products: what each is, which groups it bears
on, and why it's worth studying, with your pick of which to study. The owner chooses. Record the chosen ones at the
top of the idea file (`References: Formspree, Tally`).

## 4. One group at a time

In the order agreed at step 2:

1. **Research** the group's ideas against the references: `researcher` agents, one per reference or per
   area, as many as the group needs (Research, in `SKILL.md`). Feature research asks "what does each reference do
   for these ideas, and how": grouped features with sources, not a behaviour spec yet (that is the epic's plan
   step). Save to `planning/research/<slug>-g<n>.md`.
2. **Ask** only what the research and the code couldn't settle: one question at a time, options from the research,
   your labelled pick. List what the sources settled, with the source, apart, so the owner can see it without
   answering it.
3. **Draft the group's features**: each a line for `planning/features.md`, a person's ability in plain words, with its
   references and the ideas it comes from, and your pick of `now`, `later` or `out`:
   `- **F12** Lead magnet: whoever fills in the form gets the file by email — ref: Tally · from I1, I4`
   One idea may become several features, and several ideas one feature.
4. The owner changes and approves the group. Mark it `approved`, then the next group.

## 5. The feature list

When every group is approved, show the whole list as it will be written: the new features, the changed ones (their
`F` number kept, the line updated and its `from` naming the ideas that change it), and the ones marked later (`[later] (owner, <date>)`) or out
(`[out of scope] (owner, <date>)`). On "write it", update `planning/features.md` and set the idea file's
`Status: features written`.

**Nothing from the dump is lost:** every idea is named in some feature's `from`, is `built F<n>` (already there), or
carries `[merged into I<n>]` or `[out] (owner, <date>)` in the idea file. Check it yourself before "write it".

## 6. The phases

Group the `now` features into phases, each something the owner can check when it's done, and place them in `planning/build-plan.md`: what others depend on first, then what the owner most wants. Show the order with one line on why each sits where it does, and your pick. On "write it", update the build plan's table and run `.claude/workflow/scripts/wf trace --upto features`.

Each phase is planned when its turn comes (`.claude/workflow/guides/epic.md` §0).
