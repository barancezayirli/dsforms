# After a submit

A message comes in. What should happen then? You choose this for each form.
Open the form and click **After a submit**.

Each thing that happens is called an action. **Add an action** shows these kinds:

| Kind | What it does |
|------|--------------|
| **Send an email** | to you or a colleague |
| **Save in Twenty** | saves the person as a contact, see [Twenty](twenty.md) |
| **Post to Slack** | in a channel |
| **Post to Discord** | in a channel |
| **Add to a waitlist** | one of your [waitlists](waitlists.md) |
| **Send to a webhook** | as JSON, to any address |
| **Show a page** | where the visitor lands |

**Send an email** needs a mail server; see
[Configuration](configuration.md). Giving a file or a link to the visitor is
set up on its own page: see [Freebies](freebies.md).

## Order, and switching one off

The actions run from top to bottom. If one fails, the next ones still run. The
arrows move an action up or down.

Each action has a switch. A message that comes in while an action is off does
not run it, also not later. To take an action away for good, open it and click
**Remove**.

**Show a page** is not something that is done with a message. It only says where
your visitor lands: on our thank-you page, or on a page of your own.

## Run it for a tag

An action can run for every message, or only for messages with a [tag](tags.md).
Open the action, choose **Only messages with a tag** under **Run it for**, and
type the tag, such as "sales lead". **Show a page** has no such choice: the
visitor lands there before there is a tag.

- It runs when the tag is added to a message, by you or by your agent.
- It runs once for a message, also when the tag is taken off and added again.
- It does not run for a message that came in before the action was set up,
  turned on or given this tag.
- Taking the tag off undoes nothing that was sent. What still waits to be sent
  because of the tag is not sent.

## Actions that an agent adds

Your own agent can add actions, see [MCP](mcp.md#setting-up-a-form). One that
sends to a place that nothing is sent to yet does nothing until you turn it on.
The list shows it as **waits for you**.

Click **Look at it** to see where it goes, what is sent, which agent added it
and when. Then click **Turn it on** or **Remove**. Messages that came in while
it waited are not sent afterwards.

## Send a test

Open a saved action and click **Send a test**. A new email, Slack, Discord or
webhook action can be tested before you save it. The page then says whether the
test arrived. A waitlist and a page have no test.

## What a message's page says

Open a message in your inbox. Under **What happened next** there is one line for
each action: what was done, what is still on its way, and what was not done,
with the reason.

## When something fails

An action that fails is tried again by itself: after 1 minute, then after
10 minutes, 1 hour and 6 hours. That is five tries in all. The last one is about
7 hours after the first, and then it stops.

Some answers are final, so there is no second try. For example: the mail server
refuses the email, or a webhook address answers that it does not exist or that
you may not use it.

On a line that was not done, **Try again** tries it once more. The button is
there while the action is on and the message is in the inbox.

## Held messages

A message held in the quarantine runs nothing. When you click **Not spam**, it
goes to the inbox and its actions run.

## When the program was stopped

What was still waiting is done after the next start. An email or a notice that
the stop cut off is sent again, so it may arrive twice.

After you [restore a backup](operations.md#backups), what was waiting in that
backup is not done. The message's page says so.
