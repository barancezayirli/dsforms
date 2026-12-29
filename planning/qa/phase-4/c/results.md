# Phase 4, QA round, part C: the screens beside their drawings

The built program (branch phase-4/qa-c) in Chromium, light at 1280 and 390, one more in dark. Pictures: `<state>-<theme>-<width>.webp` here,
the drawings in planning/design/batch-*/`<state>.webp` and `<state>-phone.webp`. Made-up names, stand-ins for mail, Twenty and webhooks.
Some states were set by writing rows beside the program (failed and waiting runs, Twenty's pause). The free disk is what the tests' build reads.

On every screen, and not counted as a difference: the default-password notice, the menu without "Agent skills" (phase 5), real dates and addresses.

## Per criterion

| AC | States | What I saw | Result |
|---|---|---|---|
| AC1 | form.actions.none, several, off, failing | As drawn. "Move up", "Move down" and the grip are new (spec D22); on a phone they and the switch make a second row. Slack shows host and last four signs, no channel (D25, epic T34). No tags (AC1). | PASS |
| AC3 | form.action.pick, email, webhook, discord, slack, page, errors, worked, failed, twenty, waitlist | No sheet (D3, AC2); at 1440 the kinds stand 4 and 3, at 1280 in threes. No "Run it for" (design: tags come in phase 5). A new step has no "Remove". Slack takes a pasted address with the steps (D2). Waitlist has no test (epic T34). "Not saved yet" after a test (epic T34). | PASS, but errors |
| AC3 | form.action.errors | The hint "We send each message there as JSON." stays above the error; the drawing puts the error in its place. form-action-errors-light-1280.webp and form.action.errors.webp. | FAIL (small) |
| AC11 | message (batch-1) | Panel, order, "Try again" and dark as drawn. No channel (D25), no tags (phase 5). The email line says "Email sent", the drawing "Email sent to you": message-drawer-light-1280.webp and batch-1/message-light.png. | FAIL (small) |
| AC15 | connect.twenty.off, on, lost | As drawn. Where the key is made has today's words (AC15, epic T36). "Disconnect" on the lost page (progress T36-build-part2). | PASS |
| AC15 | connect.twenty.fields | Card as drawn; the bar at the top says the form's name where the drawing says "Twenty": connect-twenty-fields-light-1280.webp and connect.twenty.fields.webp. | FAIL (small) |
| AC23 | form.fields.any, list, errors | As drawn, with "Move up/down" (D22) and tabs that wrap on a phone (progress T38-build). The trap field's hint has a second sentence that is not drawn, "Never use the name of a field that your form has."; I found no line for it: form-fields-any-light-1280.webp and form.fields.any.webp. | FAIL (small) |
| AC27 | form.embed.light, dark, copied | The preview is cut off at 1280 and 1440 wide: its frame is 560 px and the form with the name on is 608 px, so "Made with Formward" is not seen without scrolling inside it: form-embed-light-1280.webp and form.embed.light.webp. At 390 it fits. "Copy the code" stands under the code, drawn beside it. "Copied" works. | FAIL |
| AC29 | public.form empty, errors, sending, thanks, closed, dark, nobrand, failed | As drawn. An error has a sign before it. "failed" has the drawn words with no connection; where the service fails it says "Something went wrong" (public-form-failed-light-1280.webp). | PASS |
| AC32 | form.freebie none, file, link, big, nomail, plan | "Text" of the email is two lines high (88 px, its words need 132): most of the letter is hidden, drawn are all six lines. form-freebie-file-light-1280.webp and form.freebie.file.webp; the same in link, big, nomail, plan. The link's "Name on the page" (D26) and "Remove" are not drawn; plan says "Ask us for more" without payments (organizations D6). | FAIL |
| AC34 | email.freebie file, link, nobrand, with plain text, dark | As drawn. On an install the form's name stands at the top and in the foot (D28, D21); "Made with Formward" last (progress T44-build). | PASS |
| AC38 | form.recipients none, filled, failed | As drawn; "Send again" sent one more email to that person alone. The "Sent" under the failed line in the picture is left over from how I made it fail. | PASS |
| AC40 | settings.branding on, off, hosted, plan | No "Usage data" tab (progress T44-build), no "Your own domain" (D4). Hosted without payments says "With this in your plan you can show only your own name." and "Ask us for more"; drawn "Upgrade to show only your own name." and "See plans" (organizations D6, payments D17). The sentence is the same with payments. | FAIL (words, small) |
| AC42 | public.unsubscribe confirm, done, invalid | As drawn. No Formward mark on an install that did not switch the name on (D15), no "from Boxworks" (D21), the invalid words of D18. | PASS |
| AC42 | waitlist.people with people who left | As drawn, without "This week" (progress T40-tests). | PASS |
| AC42 | waitlist.write empty, errors, confirm, plan | Numbers as drawn. "Text" is two lines high, drawn about ten: waitlist-write-empty-light-1280.webp and waitlist.write.empty.webp (the same field as in AC32). The question's button says "Send to 51 people", drawn "Send" (planning guides/ui.md: buttons name the action). "It goes on, also after a restart." and "Back" are from before this phase. | FAIL |

## Every page of the phase

131 states of an install and 18 of the hosted service (e2e/support/pages.ts and service-pages.ts), each at 320, 390, 768 and 1280, light and
dark at 390 and 1280, with long names: no sideways scroll, nothing cut off, no console error but the meant 404s, axe clean, contrast,
44 px targets and the keyboard walk clean. 200 people who got a freebie (100 to a page) and 200 signups (25 to a page), names of 60 letters:
no sideways scroll, no console error. These checks do not see a field or a frame that scrolls inside itself, which is how the two above passed.
Not done: without JavaScript and reduced motion (not asked here), and the plan states of AC40 with a bigger plan on sale.

## Nobody drew these (`undrawn-<n>-<name>-<width>.png`)

| n | Which looks odd, and why |
|---|---|
| 9 twenty-put-off | "On its way to Twenty" and nothing else: not why it waits, nor until when. |
| 4 waitlist-gone-step, 3 waitlist-gone-list | The list says "This waitlist is gone" with the switch on and no "failing" sign, so it is easy to miss. |
| 13 address-said-no-list | The list shows nothing about the address that said no; only the step's own page does. |
| 6 back-on-the-list | A heading and the list's name, no sentence; bare beside "You have left the list". |
| 11 delete-freebie-message-question | No title, unlike "Remove the freebie?" and "Delete ...?". |
| 1, 2, 5, 7, 8, 10, 12, 14 to 18 | Nothing odd seen. |

## What became of it (the lead, the same day)

Mended, and their pictures taken anew: the preview shows the whole form (AC27), "Copy the code" stands beside the code, the box for a text is as high as drawn and grows (AC32, AC42;
the confirmation's too), a waitlist that is gone and an address that said no are marked as failing in the list, and a run that Twenty asked to wait says so. New: a field of the kind Email that is
not named "email" says that it isn't the address to reply to. Every page is asked now whether a text box or a frame hides part of what is in it.

Different on purpose, so these pass:

- AC3, errors: a hint stays above its error, as in every field since phase 1. It still says what is wanted.
- AC11: "Email sent" without "to you". The address is often a colleague's.
- AC15: the bar over each page of a form's step has the form's name.
- AC23: "Never use the name of a field that your form has." Such a trap would drop real messages.
- AC40: the one sentence that every "not in your plan" has, which is also true where nothing can be bought.
- "You are back on the list" and the question before a message is deleted: as the same parts elsewhere.

With that all 12 criteria pass.
