# T9 decisions (lead)

- Search shows the newest first, in the app and in the MCP tool `search_submissions` alike.
- After a delete the person stays on the page they were on, with the same number of rows; the last page when that one is gone.
- When a message was opened, its row, the page's numbers and the menu's number are what a reload would show.
- A total that can't be read is a dash; the messages are still listed.
- First and last name in separate fields are not joined: the email names the sender then.
- "Reply" uses the field called "email", in any capitals, when it holds a valid address.
- In addresses, `page` is always a page of a list, and `from` is the page of the list a message was opened from.
- On a phone a row has no delete button of its own, as in the design: delete by ticking, or from the open message.
- The message is the field "message", else "body", else "content", in any capitals. The others are ordinary fields.
- A list shows at most 100 characters of a sender's name and 200 of a message; the open message shows everything.
- A preview leaves out only what is already shown as the sender's name and email.
- A search counts its first 50 different words.
- Gone on purpose, since the design has none: the "read" tag, bold words in the search line, icons on "Get the snippet" and "Check quarantine".
- When none of the naming fields was filled in and another value stands as the sender, the preview keeps that field with its name.
- A quoted address keeps its quotes in the Reply link. The email under a name is cut at 100 characters in lists.
