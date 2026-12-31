# Waitlists

A waitlist is not a form. A form notifies *you* on each submission; a waitlist
collects unique signups by email, gives each person a position, and can email
*them* — a confirmation on signup, and a broadcast to everyone when you launch.

## Setting one up

**Waitlists → New waitlist**. Give it a **Name**. **Page after joining** can stay
empty: visitors then see our own page. Under **Confirmation email** you can write
a **Subject** and a **Text** — leave the subject empty and nothing is sent to
subscribers. Click **Create waitlist**.

## Embedding it

```html
<form action="https://your-formward-host/w/YOUR_WAITLIST_ID" method="POST">
  <input type="email" name="email" required>
  <button type="submit">Join the waitlist</button>
</form>
```

Any extra fields you include (`name`, say) are stored alongside the entry. The
`_honeypot` and `_redirect` hidden fields work the same as on a form — see the
[README](../README.md#html-form-options).

A sign-up may also be sent as `multipart/form-data`. Its text fields are read. A
file is not kept: the entry shows its name with "(file not kept)". The text of a
post may be 64 KB at most, file names included, and a post with its files 10 MB.

A script on any website can send `application/json` and reads the answer:

```js
await fetch("https://your-formward-host/w/YOUR_WAITLIST_ID", {
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({ email: "ada@example.com" }),
});
```

A field may be text, a number, true or false, or a list of these. Nothing nested
is taken. Several values of one field, from a list or from ticked boxes, are kept
joined by ", ". Of `email` the first that is filled in is kept. A script that sends a form, as `FormData` or `URLSearchParams`, adds
the header `Accept: application/json` so that it gets an answer it reads.

## What comes back

**Plain form post** redirects to your **Page after joining** with `?position=N`
appended, so you can show "You're #42 on the list".

**AJAX** (`Accept: application/json`):

```json
{ "success": true, "position": 42, "already_joined": false }
```

A sign-up that is not taken gets a short page that says so, which may stand in a
frame of your website. A program that asks
for JSON gets the status, with `{"error": "…"}` for 404, 429, 500 and 503, and a
line of plain text for 400. A post in JSON gets every error as `{"error": "…"}`,
with 413 for one that is too long.

A duplicate email returns the original position with `"already_joined": true`.
No second entry is created. Capitals make no difference: `Ada@example.com` and
`ada@example.com` are one person. If a list has both from before, both stay.

> **Launch traffic:** `/w/{id}` shares the per-IP rate limiter with form
> submissions (`RATE_BURST` / `RATE_PER_MINUTE`). If signups arrive through a
> shared proxy or CDN egress IP, raise those limits before a spike so real
> visitors are not throttled.

## Confirmation email

Set a subject and body on the waitlist and each new subscriber gets one on first
signup. Template variables: `{{email}}`, `{{name}}`, `{{position}}`. Needs SMTP
configured.

The email has the waitlist's name at its top, the subject as its title, and your
text with its line breaks. A web address you write can be clicked. One with a
template variable inside it is shown as text, and so is anything a visitor typed.

`{{name}}` is the name the list shows, whichever of the usual field names your
form gives it, such as `name` or `full_name`.

Signing up needs no proof that the address is one's own, so these emails change
a person's name. Your list and its export have it as typed.

- Characters nobody sees are removed.
- A name is left out as a whole when it is longer than 60 characters, has more
  than four digits, has a slash or a line break, or looks like a link: "://",
  "www.", "@", or a dot with a word before it and a lower-case letter or a digit
  after it, such as "example.com" or "3.5".
- Any other dot with a letter, digit, accent or symbol right after it gets a
  space: "Dr.Who" reads "Dr. Who". Before punctuation it stays: "(Jr.)".

Where there is no name, the space before `{{name}}` goes too: "Hi {{name}},"
reads "Hi,". A subject that is then empty is replaced by the waitlist's name.

A sign-up is refused when an email to the address as listed would go somewhere
else or nowhere. A program is answered with "invalid email"; a visitor gets a
page that asks to check the address.

## From a form

A form can add whoever writes to it: under [After a submit](after-a-submit.md),
add **Add to a waitlist** and choose the list. The person gets a position, and
the list's confirmation email. The message needs an email address: the field
named `email`, or where a form that takes only chosen fields has none, its first
field of the kind Email. Someone who
is on the list already keeps their place and gets no second email.

## Leaving a list

Every email to a waitlist ends with **Leave the list**. The link opens a page
that asks "Leave this list?". After leaving, the person gets no more emails
about that list. **Join again** on that page brings them back, at the same place.
A link that no longer works says so.

A mail program can show its own button to leave. That needs your Formward to
be on `https`.

**Removing somebody yourself** takes their name and address off the list and out of
the record of the emails that were sent to it. The numbers of that record stay.

## Broadcasting

Open a waitlist and click **Write to everyone**. It looks like the confirmation and
takes the same template variables, filled in for each person. What you type under **Where can people write to you?** stands at the end of that email and of every later one to a waitlist, until you empty the field; you can leave it empty. The queue is restart-safe: if the
server dies mid-send it resumes where it stopped rather than starting over or
double-sending. A delivery the mail server did not confirm is marked failed,
with that reason, and is not sent again. After a backup is restored, an email
that was still going out in it has ended: see
[Backups](operations.md#backups).

| Variable | Default | Description |
|----------|---------|-------------|
| `BROADCAST_THROTTLE_MS` | `200` | Pause in ms between sends |
| `BROADCAST_MAX_ATTEMPTS` | `4` | Tries before a recipient is marked failed. An email that is not taken for now waits 1 minute, then 10, then 30 before each further try |
