# Configuration

All configuration is environment variables. In Docker Compose they go in `.env`.

Only two are genuinely required: `SECRET_KEY`, and `SMTP_FROM`/`SMTP_HOST` if
you want email notifications. Formward starts and accepts submissions without
SMTP — it just has nowhere to send the notification.

| Variable | Required | Default | Description |
|----------|----------|---------|-------------|
| `SECRET_KEY` | **Yes** | — | Random string for signing flash cookies. Generate with `openssl rand -base64 32`. The process refuses to start without it rather than inventing a default, because a shared default would let anyone forge a cookie on any instance. |
| `SMTP_HOST` | For email | — | SMTP server hostname |
| `SMTP_PORT` | No | `587` | SMTP port, of a server that starts in the open and turns to TLS (587 or 25). 465, which is TLS from the start, is not supported. |
| `SMTP_USER` | No | — | SMTP username (empty for auth-free servers like Mailpit) |
| `SMTP_PASS` | No | — | SMTP password |
| `SMTP_FROM` | For email | — | From address, e.g. `Formward <noreply@example.com>`. With several addresses the first is used. Without one, the text is the sender's name and `SMTP_USER` the address; see [SMTP providers](#smtp-providers). |
| `LISTEN_ADDR` | No | `:8080` | HTTP listen address |
| `BASE_URL` | No | — | Public URL. One `/` right after the host is left out; a path stays as typed. Sets the `Secure` cookie flag, builds links in emails, and acts as one of the origins `_redirect` may point at. |
| `DB_PATH` | No | `/data/formward.db` | SQLite database path. Unset, an install that has `/data/dsforms.db` from before the rename keeps using it. With both files there, the app does not start until this names one. |
| `SPAM_THRESHOLD` | No | `6` | Score at or above which a submission is held for review. Clamped to 1–20; `0` or unset means the default. Each form can override it in its settings. |
| `DIGEST_TO` | No | — | Address for the daily quarantine digest. Empty disables it. |
| `RATE_BURST` | No | `5` | Max form submissions per IP in a burst |
| `RATE_PER_MINUTE` | No | `6` | Sustained submission rate per IP per minute |
| `BACKUP_LOCAL_DIR` | No | — | Directory for CLI backup snapshots |
| `BROADCAST_THROTTLE_MS` | No | `200` | Pause in ms between individual waitlist broadcast sends |
| `BROADCAST_MAX_ATTEMPTS` | No | `4` | Tries before a broadcast recipient is marked failed. An email that is not taken for now waits 1 minute, then 10, then 30 before each further try |
| `MCP_ENABLED` | No | `false` | Serve the MCP endpoint at `/mcp`. Refuses to start unless `BASE_URL` is `https://`. See [MCP](mcp.md). |
| `MCP_ALLOW_INSECURE` | No | `false` | Allow `MCP_ENABLED` with a non-https `BASE_URL`, for localhost or a trusted private network. Warns on every boot. |
| `MCP_OAUTH` | No | `false` | Let MCP clients sign in with OAuth and be approved on a consent page, alongside API tokens. Requires `MCP_ENABLED`. |
| `MCP_TOKEN_TTL_DAYS` | No | `0` | Lifetime of API tokens created in the admin. `0` means they never expire. |
| `MCP_INCLUDE_IPS` | No | `false` | Return submitters' IP addresses to MCP clients. |
| `OPENPANEL_URL` | No | — | Where an OpenPanel server is that the service tells of visits and use, `https://` and a host. Of the hosted mode alone (`docs/hosted.md`); an install reads none of the three. |
| `OPENPANEL_CLIENT_ID` | No | — | The id of a client of that server that may write. All three or none. Of the hosted mode alone (`docs/hosted.md`); an install reads none of the three. |
| `OPENPANEL_CLIENT_SECRET` | No | — | That client's secret. Of the hosted mode alone (`docs/hosted.md`); an install reads none of the three. |
| `SERVICE_OWNER` | No | — | Hosted service only. The email of the one account that may let an agent run the service. Empty means nobody. See the guide of the hosted service. |

## SMTP providers

`.env.example` ships ready-to-use blocks for:

- **Mailpit** — development, included in `docker-compose.dev.yml`, no auth
- **Gmail** — free, needs an App Password rather than your account password
- **Resend** — free tier, 3k emails/month
- **Brevo** — free tier, 300 emails/day

Any SMTP server works; these are just the ones with a tested example.

`SMTP_FROM` is a name and an address, `Acme, Inc. <hello@example.com>`. The name
may hold anything, also a comma or an "@", and needs no quotes. The address in
"<...>" is the sender. Without "<...>" it is the first word that is an address,
and the words before it are the name. Quotes left around the whole value, as in
some `.env` and YAML files, are ignored, for `DIGEST_TO` too.

If `SMTP_FROM` holds no address and `SMTP_USER` is not one either (such as
`apikey`), the text stands as it is and the server is told `SMTP_USER`. Without
`SMTP_USER`, a single word is taken as it is, and anything else is refused with a
reason in the log.

With `SMTP_USER` and `SMTP_PASS` set, an email goes out only after the server
accepted the login. A server that takes no login, or a line to another computer
that is not encrypted, is an error with its reason in the log. Without them,
nothing is logged in.

A mail server has 30 seconds to connect and for each step, and 5 minutes to
confirm an email. An email that was handed over and not confirmed may have
arrived, so it is not sent again.

## Emails

Every email has a styled version, light or dark as the reader's mail program is,
and a plain text version with the same words. Nothing in it is loaded from
outside, and what a visitor typed is shown as text.

The email about a new message is titled with the sender's name, or with the
form's name when there is no name or no message. It shows up to ten fields and
the first 1,000 characters of the message, a button that opens the message, and a
link to the form's settings. A long name is cut in the title and kept whole
among the fields.

## "Made with Formward"

On an install it is off. Under **Settings** in the menu, its switch puts "Made
with Formward" on the thank-you page, on the ready-made form and at the end of the
emails to your visitors. Emails to you and to your own people stay as they are.

## Usage data

Off. An install sends nothing to anybody about itself unless somebody turns it on
under **Settings**, **Usage data**, and there is no setting of the environment
for it. While it is off, no connection is made and no name is looked up.

Anybody who signs in to the install can turn it on, and off again: an install has
no roles. The log says which account did, by its id.

Turned on, it sends this once a week to the hosted service, the first time within
an hour, and the page shows the last one that left, byte for byte:

```json
{
  "version": "4.0.0",
  "forms": 4,
  "messages": 214,
  "features": ["waitlists", "agents"]
}
```

`version` is the program's, or `dev` for a build of your own. `messages` are those
that are not held as spam. `features` are those in use, of `waitlists`,
`freebies`, `fields`, `tags`, `rules`, `chats`, `webhooks`, `twenty`, `email`,
`digest` and `agents`. Nothing that is in a message, no name, no address of a
person and not the address of your server is in it. The service sees the internet
address it comes from, as with every request, and doesn't keep it.

One that isn't taken is tried again within a day, and the log says why. Where no
connection came about, the page says that it couldn't be sent, and otherwise that
nobody knows whether it arrived. It goes through the proxy that `HTTP_PROXY`,
`HTTPS_PROXY` and `NO_PROXY` name. Turned off, it stops at once. A copy that a
backup makes has it off, also one that you put in place by hand.

## Spam filtering

Submissions are scored, not silently dropped. Anything at or above the threshold
is **held in quarantine** with the breakdown that put it there, so a false
positive is recoverable rather than lost.

Signals include link markup, spam keywords, SQL-injection probes, a URL in a
name field, repeat activity from one IP, and synthetic-looking tokens. Most are
weighted below the threshold on purpose, so a single signal rarely holds a
message on its own — it takes a pile-up.

**Filter rules** (Admin → Filter rules) are the explicit overrides:

- **Blocklist** — email, domain, IP or CIDR. Matches are held on arrival whatever they score.
- **Custom keywords** — added to the built-in list, weighted below the threshold so one hit never holds alone.
- **Allowlist** — an address here is never held, whatever it scores. Allow always beats block.

Set `DIGEST_TO` to get an email at 8:00 every day when something is waiting
([time zone](operations.md#the-daily-summary)). It says
how many messages are waiting and lists the 50 newest, each with its sender,
form, reasons and score. The text of a held message is never in it.

## Ready-made form

Every form has a ready-made form that one line puts into a page of any website. Copy the line
from **Ready-made form** in the form's settings and paste it where the form should be:

```html
<script src="https://forms.example.com/embed.js" data-form="FORM_ID" async></script>
```

It shows a frame of your Formward with the form's fields. It asks no cookie and sets none.

If your site sends a `Content-Security-Policy` header, it has to allow the script and the frame.
With `https://forms.example.com` as the address of your Formward, add it to both:

```
script-src 'self' https://forms.example.com; frame-src 'self' https://forms.example.com
```

A site that forbids the frame shows nothing where the line stands.
