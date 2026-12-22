# T7 · decisions

Lead, 2026-12-21, on the test author's questions:
- A form with a strictness of its own (say 7) shows one extra choice with that number, and keeps it when it is saved.
- "Held" on a form without held messages shows 0. A dash only means that the number couldn't be read.
- A form's name of only spaces is no name.
- "In the last N days" counts whole days in UTC, the same as the chart, on Overview, in the quarantine and in the MCP tool `get_stats`: one measure.
- The words of a failed chat test never repeat the chat address, because it works like a password.
- The inbox address of a form that is gone belongs to T9.
- A chat address that answers "moved": for Discord and Slack, 301, 302 and 303 count as failed, because the message never arrives there. For plain JSON only 301 does: some targets, such as a Google Apps Script, take the message and then answer 302, so 302 and 303 are followed as in 1.3.0, and the test says to check that the message arrived. 307 and 308 work as before. (Corrected after the review.)
- Percentages are rounded down; a change under one per cent shows "<1%".
- "Test webhook" tries the saved address, says so, and is only there while that is the address shown.
- A form's settings keep two columns in this phase. The seven sections of the design come with the features most of them are for.
- The first day (no form and no waitlist yet) shows only the greeting and the three steps: no zeros and no empty chart.
- The question box can have a title. Its buttons stand as in the pictures, and the focus starts on Cancel.
- After a save that didn't work, only the fields show what was typed; the heading, the address and the example code are the saved form's.
- All mistakes are shown at once, each at its field.
- Without JavaScript a delete is not asked about, as in 1.3.0.
- In the narrow side column the button that copies stands under its box, as on a phone; beside it in a wide card.
