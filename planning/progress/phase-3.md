# Phase 3 — record
- 2026-12-24 15:09 plan approved (owner)
- 2026-12-24 19:50 feature/phase-2 as it ends (49c82673) merged in; its last full gate is still running, so nothing of this is pushed to feature/phase-3 before that is green (lead)
- 2026-12-24 19:50 T19 claimed by phase-3/T19; its tests are being written. T18 waits for a test key of Stripe
- 2026-12-24 20:36 the owner gave a test key of Stripe; T18 begins with what the design counts on
- 2026-12-24 20:45 tried with test clocks and a browser: planning/research/phase-3-stripe.md. All as drawn; two edges were missing in the design and are in it now (E33 a bank that wants a confirmation, E34 a noted change and a cancel don't go together), the second try on day 7 is ours and not a setting in Stripe (lead)
- 2026-12-24 21:00 T19 tests aac95c61; build started. A plan with 0 emails sends no link to an outside address, one that has used all does; what an exception gives is called "agreed" (lead)
- 2026-12-24 21:50 T18 tests 96a641aa (33 red); the recorded answers looked through: no id, key or detail of the account. The four questions are settled in the design: E11, E26, E30, E34 (lead); build started
- 2026-12-24 21:56 T19 built 85bb7177; review started. Its gate waits for the end of phase 2's last check
- 2026-12-24 22:00 T18 built 80b0de34; review started. The lead ran the client against the real Stripe in test mode, 24 calls: all as they should be, asked twice is done once; one fault, the payment on the 1st is at 10 and the minute of the sign-up, for the fix round
