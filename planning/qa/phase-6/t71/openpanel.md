# T71: from a visit to a paid plan, in a real OpenPanel (LCH-AC6)

**Result: right, where the sign-up is on the day of the visit.** Run on 2026-12-30 with OpenPanel 2.3.0, the hosted
program built from `edeea592`, a made-up Stripe and visitors in Chromium and WebKit, each with an address of their own.

| What happened | What OpenPanel has |
|---|---|
| 13 pages opened by 8 people | 13, by 9: the ninth is an account that signed up the day after its visit |
| One visitor signs up, makes a form, gets a message, takes a plan, a bigger one, and ends it | one way through all of it, also with days between the steps after the sign-up |
| A sign-up on the day after the visit, or after a restart of the service | a visitor of its own: no cookie joins the two |
| "Don't count my visits", `DNT`, `Sec-GPC`, robots | nothing |
| Names, addresses of people, messages, ids of accounts, whole internet addresses | none, in all of its databases and logs; a visitor is a number |
| Reports of installs | there with their four facts; no visitor, session or profile more |
| OpenPanel slow, silent, broken or away | pages, sign-ups and messages took as long as before; what was lost is lost, and the log says so |

How to read the funnel and the other numbers, and how to remove one account's visits, is in `docs/hosted.md`, each step
tried there. Not run: Firefox, real days, the end of the 720 hours.
