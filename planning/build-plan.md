# Build plan

The phases of Formward, in order. Each is planned when its turn comes, approved once by the owner, built, and merged into `release/formward` (`AGENTS.md` §2). Nothing reaches `main` until every phase is done.

What each feature is: [`features.md`](features.md). What it looks like: [`design/`](design/brief.md).

| Phase | What you can do when it is done | Needs | Features | Done |
|---|---|---|---|---|
| 0 Built today | Everything dsforms does now | – | F1–F26 | ✓ |
| 1 Groundwork | Use Formward under its new name and look; an existing install upgrades in place | – | F27, F61 | ✓ |
| 2 Organizations and plans (hosted) | Sign up, work in an organization with other people, and see what your plan gives you | 1 | F28–F33 | ✓ |
| 3 Payments (hosted) | Pay, change plan, cancel, take your data with you | 2 | F34, F35, F62 | |
| 4 After-submit actions | Send each message on, give a freebie, paste a ready-made form | 1; its hosted parts also need 2 | F36–F43, F45, F56, F57 | |
| 5 Easy switching and agent skills | Come from Formspree with one change; let your agent sort, clean and set up forms | 4 | F46–F50, F58 | |
| 6 Ready to launch (mostly hosted) | Find Formward, understand it, and trust it; the owner can run the service | 2, 3, 5 | F51–F54 | |

Why this order: the new name and look come first so that nothing is drawn twice. Organizations change who owns every form, so they come before anything is added to a form. The website comes last because it shows the finished product.

**Phase 1 also does,** so that every later phase is faster and safer:

- the tests on GitHub finish much sooner than the 17 minutes they take now
- tests in a real browser, for the screens
- the packages under 90% test coverage reach it, the number a release needs
- a test that upgrades a real dsforms install and checks that nothing is lost
- the two problems listed in the [design brief](design/brief.md#to-fix-when-it-is-built)

**After launch:** the lifetime deal, other languages, switching from other form services, your own domain for forms, Google Sheets, and connecting Slack with one click. They get a phase when their turn comes.
