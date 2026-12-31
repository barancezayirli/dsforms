# T71: a paying organization is suspended and restored (LCH-AC11)

**Result: right.** Run on 2026-12-30 with the hosted program built from `331a3c30`, Stripe in its test mode, the
owner's agent connected in the browser, a customer's app and an API token connected before.

The program has no setting for its clock and Stripe can't reach a computer without an address. So for this run alone,
the build's clock was moved along with a test clock of Stripe, the new customer was put on that clock, and Stripe's news
was read there and posted to the program, signed. No file of the program was changed for it.

| When | What was done | What was seen |
|---|---|---|
| Jan 12 | Sign-up, form, waitlist, member, token, app; a plan is paid | one payment, for the days left of January |
| Jan 12 | Suspended by the agent | paused at Stripe within the minute, one email to the owner; a second call changes nothing and sends nothing |
| Jan 12 | Every way in is tried | forms, waitlists, thanks page, token and app are closed and nothing is stored; the owner's data page and export stay; a member may leave |
| Feb 1 | The month turns | nothing is charged, nobody gets an email |
| Feb 10 | Restored | open at once, no charge, one email |
| Feb 10 | Suspended in the middle of an email to 10 people | none goes while suspended, the link to leave works; afterwards the rest goes: 10 of 10, nobody twice |
| Mar 1, Apr 1 | The months turn | one payment each; the billing page says "not charged" for February |
| Apr 3 | Suspended again, then the owner deletes the organization | the subscription ends, nothing more is charged, its file is gone |

Held by the tests with a made-up Stripe alone, and not run here: an open payment page or a change that waits for the
bank as the suspension comes, a late payment whose 14 days stand still, a restore on the 1st of a month, a step after a
submit that waits over a suspension, and Stripe's own delivery of its news.
