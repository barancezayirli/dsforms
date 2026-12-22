# T13 build: waitlists, people, tokens and backups

Branch `phase-1/t13-settings`. Screenshots: `planning/qa/phase-1/T13/`.

## Done

The first build (stylesheet and script split by subject, the GRD pages, a person named by the stored address)
and then the review's points L1-L4, A1-A12 and C1-C15. Shared, not per page: `styles` part, `waitlist-fields`
block, the phone list and the name weight in `static/parts.css`, `whatGoes`/`deleteTitle`/`isolate` in
`internal/handler/forms.go`.

## A new token, without JavaScript

The page is `no-store` and signing out sends `Clear-Site-Data: "cache"`. What is left: a browser that keeps
pages for "Back" all the same can show the token again while that person is still signed in, until the tab
goes on. With JavaScript the page drops it when it is left.

## Decided while building (to confirm)

- Users list: every row says "Can do everything", no "Owner" (no roles yet). The "Your account" card stays.
- Tokens: both empty states show when agents are connected by sign-in. Dates of last use stay absolute. The
  column "Until" shows the end; there is no choice of it.
- Refused and failed restores keep their sentences. The question's button keeps the pressed button's name.
- A9 has no text in the findings file: read as removing the two `Error` fields nothing set.
- With no mail server the write page says so beforehand, and the page after says why each was not sent.

## Last round (D1, N1-N8, A9, E1-E5)

- A button is one line everywhere; in the question each typed name is cut with "…", the address after it first.
- Two-column lists give each column half; the form column of the quarantine is a fifth of its row.
- `describeReach` gives a []string.
- N6 was already in place after the merge.
- Copy no design gives: "Everyone it was for was removed from the waitlist.", "everyone was removed from the
  waitlist", "It was sent, but that could not be saved." (and "It may have arrived more than once.").
- After the final look (P2-P4): the two sentences above claim only the removal; `Store.CreateBroadcast` and
  the `Reach` fields are gone.
