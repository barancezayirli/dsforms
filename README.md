<div align="center">

# Formward

**A self-hosted form backend for static sites. One binary, one SQLite file, your data.**

[![Tests](https://github.com/barancezayirli/formward/actions/workflows/test.yml/badge.svg)](https://github.com/barancezayirli/formward/actions/workflows/test.yml)
[![Release](https://img.shields.io/github/v/release/barancezayirli/formward?color=7c6cf0)](https://github.com/barancezayirli/formward/releases)
[![Licence: AGPL v3](https://img.shields.io/badge/licence-AGPL--3.0-7c6cf0)](LICENSE)
[![Go](https://img.shields.io/github/go-mod/go-version/barancezayirli/formward)](go.mod)
[![Image](https://img.shields.io/badge/ghcr.io-formward-7c6cf0)](https://github.com/barancezayirli/formward/pkgs/container/formward)

[Quick start](#quick-start) · [Documentation](docs/) · [Website](https://barancezayirli.github.io/formward/)

</div>

![The Formward dashboard](docs/screenshots/dashboard.png)

## Why

You have a static site — Hugo, Astro, Jekyll, hand-written HTML — and a
`<form>` that needs somewhere to POST. The hosted services work, but your
submissions live on someone else's server, priced per submission, and you find
out about the pricing change with everyone else.

Formward is the boring alternative you run yourself. Point your form at it and
every submission lands in a SQLite file on a $5 VPS that you can copy, query or
delete. No per-submission fee, no vendor, no Redis, no Postgres.

## Features

- **Spam quarantine, not a bin.** Submissions are scored and held with the
  breakdown that held them, so a false positive is one click from your inbox
  instead of gone. Link markup, keywords, injection probes, repeat-IP activity
  and synthetic tokens all feed a score you can tune per form.
- **Filter rules** — block an address, domain, IP or CIDR; allowlist the
  customer the filter keeps catching. Allow always beats block.
- **After a submit** — for each form, choose what happens: an email, Slack,
  Discord, a webhook, a contact in [Twenty](docs/twenty.md), a place on a
  waitlist, or a page of your own. A failed one is tried again.
- **Tags** — label your messages, filter by label, and run an action only for
  messages with a tag ([the guide](docs/tags.md)).
- **Freebies** — give a file or a link back, on the thank-you page and by email.
- **A ready-made form** — paste one line on your site, or build your own form.
- **Waitlists** — unique signups by email, positions, confirmation emails, and
  a restart-safe broadcast when you launch.
- **Admin UI** with search, bulk actions, CSV export and a reading drawer.
- **Backups that fail safely** — download or restore a snapshot from the UI; a
  restore that fails changes nothing.
- **Honeypot, rate limiting and login lockout** built in. No CAPTCHA.
- **MCP endpoint** (optional) — point an MCP client at your instance to list
  unread messages, read one, mark it as spam, or ask what is in the database.
  Revocable bearer tokens, scoped by permission and limitable to particular
  forms, or OAuth sign-in with a consent page for clients that need it; off
  unless you turn it on.
- **Agent skills** — three ready-made jobs for your own agent, to copy or
  download: go through the spam, tag messages, build a form
  ([the guide](docs/mcp.md#agent-skills)).
- **CLI** for user management, API tokens and snapshots from inside the container.
- **~45MB image**, health check included.
- **Nothing sent about you** — Formward tells nobody that you run it. If you like,
  turn on a weekly report of a few numbers and see all of it first.

![The quarantine queue, showing why a submission was held](docs/screenshots/quarantine.png)
## Quick start

```bash
docker run -d --name formward \
  -p 8080:8080 \
  -e SECRET_KEY="$(openssl rand -base64 32)" \
  -v dsforms_data:/data \
  ghcr.io/barancezayirli/formward:latest
```

Coming from DSForms? Read **[Upgrading to Formward](docs/upgrading.md)**.

Open <http://localhost:8080>, sign in with **`admin` / `admin`**, and change the
password when it tells you to.

Prefer Compose, or want email working? See **[Deployment](docs/deployment.md)**.
Building from source is `make dev-up`, which brings up Mailpit on `:8025` so you
can see the notification emails.

### Point a form at it

Create a form in the admin, then paste the snippet it gives you:

```html
<form action="https://your-server.com/f/YOUR_FORM_ID" method="POST">
  <input type="text"   name="name"    placeholder="Your name"    required>
  <input type="email"  name="email"   placeholder="Your email"   required>
  <textarea            name="message" placeholder="Your message" required></textarea>
  <button type="submit">Send</button>
</form>
```

That is the whole integration.

Name the address `email`, as here: that is where a reply goes. If a form takes
only the fields you chose under **Fields** and none has that name, the first
field of the kind Email is the person's address.

**Ready-made form.** Do not want to write HTML? Open a form, click
**Ready-made form**, and paste the line it gives you where the form should be.
The fields come from **Fields**.

**With files, or from a script.** A form may also be sent as
`multipart/form-data`, as one with a file field or a script's `FormData` is. Its
text fields are read. A file is not kept: the message shows its name with
"(file not kept)", so that you know to ask for it. The text of a post may be
64 KB at most, file names included, and a post with its files 10 MB.

**JSON.** A script on any website can send `application/json` and reads the
answer:

```js
const answer = await fetch("https://your-server.com/f/YOUR_FORM_ID", {
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({ email: "ada@example.com", message: "Hello" }),
});
const said = await answer.json(); // {"success": true}
```

A field may be text, a number, true or false, or a list of these, which counts as
a field sent [several times](#several-values-of-one-field). Null counts as not sent. Nothing nested is taken, and
no name twice: the answer is 400 and names the field, or 413 for more than 64 KB.
The checks, limits and results are those of a form. Cookies are not sent along.

A script that sends a form, as `FormData` or `URLSearchParams`, adds the header
`Accept: application/json` so that it gets an answer it reads.

## Several values of one field

Ticked boxes of one name, or a list in JSON, are kept together in the order sent,
joined by ", ": "Design, Hosting, Support". Empty ones are left out and one that
is there twice is kept once. An address (the field `email`, or one of the kind
Email) is different: the first that is filled in is kept, and the others do
nothing. What is joined may be 64 KB at most.

## HTML form options

Add these hidden fields to change what happens:

| Field | Purpose |
|-------|---------|
| `_redirect` | Where to send the visitor after submitting — see below |
| `_honeypot` | Hidden spam trap — bots fill it, humans don't. A form's settings can give it another name, under Fields |

```html
<input type="text" name="_honeypot" style="display:none" tabindex="-1" autocomplete="off">
```

**Redirect rules.** `_redirect` comes from the browser, so it is only accepted
if it is a path on this instance, or a URL on the same origin as `BASE_URL` or
the page of the form's **Show a page** action (under **After a submit**). Anything else
falls back to that page — the submission is still stored either way.

So: point **Show a page**, under **After a submit**, at your own site and `_redirect` works for
any page on it. Without the rule, anyone could use your endpoint to bounce
visitors from your domain to theirs.

**JSON instead of a redirect** — send `Accept: application/json`:

```bash
curl -X POST https://your-server.com/f/FORM_ID \
  -H "Accept: application/json" \
  -d "name=Alice&email=alice@example.com&message=Hello"

# {"success": true}
```

**Chosen fields.** By default every field your form sends is kept. Under
**Fields** you can choose **Only the fields I choose**. Other fields are then
dropped, and a message without a required one, or with a wrong email address or
number in one, is refused. A visitor sees a page that names the fields. A program
that asks for JSON gets 422 with
`{"error": "some fields are not right", "fields": {"email": "This is needed."}}`.

**Our name.** "Made with Formward" on your visitors' pages and emails is off
until you switch it on, under **Settings**, **Branding**.

**When a message is not taken**, the visitor gets a short page that says so and
what to do; that page may stand in a frame of your website. A program that asks for JSON gets the status, with `{"error": "…"}`
for 404, 422, 429, 500 and 503, and a line of plain text for 400. A post in JSON
gets every error as `{"error": "…"}`, with 413 for one that is too long.

## Documentation

| | |
|---|---|
| **[Configuration](docs/configuration.md)** | Every environment variable, SMTP providers, spam filtering |
| **[Deployment](docs/deployment.md)** | Docker, reverse proxy, TLS, health checks |
| **[Upgrading](docs/upgrading.md)** | From DSForms to Formward, and the way back |
| **[Operations](docs/operations.md)** | Users, backups, and what happens when a restore fails |
| **[After a submit](docs/after-a-submit.md)** | What a form does with a message, and what happens when it fails |
| **[Tags](docs/tags.md)** | Labels on messages, filtering, and actions for a tag |
| **[Waitlists](docs/waitlists.md)** | Signups, positions, confirmations, broadcasts |
| **[Freebies](docs/freebies.md)** | Giving a file or a link back |
| **[Twenty](docs/twenty.md)** | Saving who writes as contacts |
| **[Development](docs/development.md)** | Building, testing, project layout |
| **[MCP](docs/mcp.md)** | Connecting an MCP client, tokens, scopes, the tools |

## Security

- Session tokens stored as SHA-256 hashes — a leaked cookie does not expose the session
- Changing a password invalidates every session on every device
- bcrypt at cost 12, 12 characters to 72 bytes, enforced in the store so it covers the UI and both CLI commands
- HMAC-SHA256 signed flash cookies; `HttpOnly`, `SameSite=Lax`, conditional `Secure`
- Per-IP rate limiting on submissions, and a 5-attempt / 15-minute login lockout
- `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy` and a CSP
- 64KB request body limit (10MB for a form or sign-up with files, which are read
  past and never stored; 1MB for MCP). A backup import has no fixed limit: the
  disk needs room for it three times over, and 100MB more free
- API tokens stored as SHA-256 hashes, shown once, scoped and individually
  revocable; deleting a user revokes theirs in the same statement
- API tokens and sessions are stripped from a snapshot on the way out *and* on
  the way in, so a restore through the admin walks no revoked token or ended
  session back in. Nothing else is removed, so a snapshot is as sensitive as the
  database it copies, and a restore returns everything else to that point
- Formward refuses to start with the MCP endpoint enabled over plain http, since
  a bearer token would cross the network in the clear on every request
- Chat-template control tokens and invisible Unicode are removed from submission
  content before an MCP client sees it, and reported to the client. The
  recognised marker families are a list, so the client is told that an empty
  report is not a clean bill of health. The stored message is never changed, and
  the admin marks what was withheld
- An API token can be limited to particular forms, and then cannot read, change
  or delete anything in the others — enforced in SQL on every query, not by
  filtering rows afterwards

Found something? Please report it privately — see **[SECURITY.md](SECURITY.md)**.

## Contributing

Issues and pull requests are welcome — start with
**[CONTRIBUTING.md](CONTRIBUTING.md)**. [`AGENTS.md`](AGENTS.md) is the working
agreement this project actually runs on, and its testing section is worth
reading before a first patch.

## Licence

**[AGPL-3.0](LICENSE).** You can run it, modify it and self-host it freely. If
you modify Formward and offer it to others as a network service, you have to
publish your changes under the same licence.

For the overwhelmingly common case — running it for yourself or your clients —
this asks nothing of you that MIT did. Releases up to and including **v0.5.2**
were published under MIT and stay available under those terms; the change
applies from the next release onward.

## Support

Built by [Baran Cezayirli](https://barancezayirli.com). If Formward saves you a
subscription, a [coffee](https://buymeacoffee.com/barancezayirli) is very
welcome — and a ⭐ helps other people find it.
