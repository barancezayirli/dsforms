# The pages in Firefox

At 75ddb9c, 2026-12-22. All browser tests but those about commands, the workflow and the cached "Back", in the Firefox of Playwright 1.66.1 in a Linux container. Firefox does not start on the computer this is built on ("Could not find profile folder"; the cause is not known).

- 685 tests: 554 passed at once. After the copy of the tests knew how Firefox names a request that was dropped by moving on, 72 more passed.
- **One difference in the app:** a marked row of a list has square corners. In Chromium they are round, as drawn. Mended in the round `phase-1/fix-last`.
- **Differences of the browser, left as they are:**
  - A control that is partly in view is not scrolled further when it gets the focus. Measured on eight pages at 320, 390 and 1280: at least a part of each is always in view, 18 px in the worst case.
  - A box that can be scrolled takes the focus itself, so there is one more stop for the Tab key, in the menu at the side and in a question. A test pressed Enter there and expected the button; the button itself works.
- **Not checked in Firefox:** that "Copy" puts the text on the clipboard (a test may not read it there), and the emails (the container had no Go).
