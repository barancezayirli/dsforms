# 9. One set of rules for setting up a form

Status: Accepted (lead, 2026-12-29, with the plan of phase 5 that the owner approved)

## Decision
- The rules for setting up a form are one package, `internal/setup`: names and addresses, the kinds of step, what goes where in Twenty, the freebie's link and email, the words of the ready-made form, what the plan lacks, and what is a new place. The admin's pages ask it, and so will the tools of an agent. It reads and writes nothing but for the guard and the plan that it is handed.
- A place is new unless messages or visitors are known to go there already (design E8 of phase 5): an address of the agent's person or of somebody in the organization; one that a step that is on writes to or calls; exactly a page that a step that is on leads to; a waitlist; our thank-you page; the connected Twenty. A step that is off, as one that waits is, makes nothing known.
- Whatever can't be told for certain is new. Only how a scheme, a server and a domain are written, and a port that is there anyway, make no other place. Another page of a known site is new, because on a shared host it can be a stranger's.

## Why
- An agent reads what strangers wrote. A rule that only a page had would not hold for it.
- A place that is called new costs a person one click. One that is called known by mistake sends every message to a stranger.

## What follows
- A new rule for a form goes into `internal/setup`; a test fails where a page refuses something by itself.
- On the hosted service an address inside our network is refused for a page after a message, for a new form's redirect and for a freebie's link, as for a webhook.
