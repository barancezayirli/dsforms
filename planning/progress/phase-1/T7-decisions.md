# T7 · decisions

Lead, 2026-12-21, on the test author's questions:
- A form with a strictness of its own (say 7) shows one extra choice with that number, and keeps it when it is saved.
- "Held" on a form without held messages shows 0. A dash only means that the number couldn't be read.
- A form's name of only spaces is no name.
- "In the last N days" counts whole days in UTC, the same as the chart, on Overview, in the quarantine and in the MCP tool `get_stats`: one measure.
- The words of a failed chat test never repeat the chat address, because it works like a password.
- The inbox address of a form that is gone belongs to T9.
- A chat address that answers "moved" (301, 302, 303) counts as failed, for the test and for real messages: the message never arrives there. One that forwards the message itself (307, 308) works as before.
