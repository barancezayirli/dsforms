# Phase 4: connecting Google Sheets and Slack

Scope: what it takes to connect Google Sheets and Slack (F36, F38, F40) on a hosted service with many organizations and
on a self-hosted install. Read and run 2026-12-25. The decisions are the owner's: this file lays out and does not pick.
No account, app or project was used or made. The only calls to Google and Slack APIs carried invented tokens.

## Source key

- [DOC] an official page of Google, Slack or OWASP; short URLs below. A date is the page's own "Last updated".
- [CODE] this repository (`internal/webhook/slack.go`, `go.mod`) and the drawn screens in `planning/design/batch-3/`.
- [RAN] a command run on 2026-12-25 (given in the row or in Part 6).
- [⚠] not verified: memory, a third party's issue or forum, or an inference.

URL prefixes: `dev:` = https://developers.google.com/ · `help:` = https://support.google.com/cloud/answer/ ·
`sl:` = https://docs.slack.dev/

---

## Part 1. Google: approvals

The design's sentence "We only see the sheets you pick" is what the `drive.file` scope does. It is non-sensitive. The
`spreadsheets` scope covers all of a person's sheets and is sensitive.

| Scope | Google's class | What Google's text says it grants | Mark |
|---|---|---|---|
| `https://www.googleapis.com/auth/drive.file` | Non-sensitive, "Recommended" | "See, edit, create, and delete only the specific Google Drive files you use with this app." | [DOC] dev:workspace/sheets/api/scopes (2026-09-03) |
| `.../auth/spreadsheets` | Sensitive | "See, edit, create, and delete all your Google Sheets spreadsheets." | [DOC] same |
| `.../auth/spreadsheets.readonly` | Sensitive | read all sheets | [DOC] same |
| `.../auth/drive`, `.../auth/drive.readonly` | Restricted | all Drive files; adds a security assessment when data is stored on or sent through servers | [DOC] same |

`create`, `values.get`, `values.append` all accept `drive.file`. [DOC] the reference page of each method.

| | `drive.file` | `spreadsheets` | Mark |
|---|---|---|---|
| Verification | brand verification only, and only to show the app's name and logo | brand verification, then sensitive-scope verification | [DOC] dev:identity/protocols/oauth2/production-readiness/brand-verification and .../sensitive-scope-verification (both 2026-11-18) |
| Time Google states | automated check "a few minutes"; a manual review "usually takes 2-3 business days" | sensitive review "can take up to 10 days", after brand is published | [DOC] same two |
| Another Google page | | "might require several months", depending on the data | [DOC] help:7454865 |
| Home page | public, not only a login page, describes the app, links the privacy policy, on a verified domain | same | [DOC] help:13464321, help:15549049 |
| Privacy policy | on the same domain, linked on the consent screen, says how Google user data is accessed, used, stored, shared | same | [DOC] same |
| Domain | every domain of home page, policy, terms and redirect URIs verified in Search Console by a project owner or editor | same | [DOC] brand-verification page |
| Demo video | not asked | unlisted YouTube video: whole grant flow in English, app name on the consent screen, client ID in the address bar, each scope in use | [DOC] sensitive-scope page |
| Written justification | not asked | per scope, with why a narrower one will not do | [DOC] same |
| Before verification, what users see | no unverified-app warning; the consent screen shows the domain, not the name and logo | "unverified app" screen before consent | [DOC] help:7454865, help:15549049 |
| Before verification, user cap | none from the unverified cap | 100 new users over the life of the project, cannot be reset | [DOC] help:15549945 |
| After a change | new name, logo, links or domains need verifying and publishing again | same; new scopes need review again | [DOC] brand-verification page, help:7454865 |

A new-user *rate* limit applies to every app, verified or not; it shows `Error 403: rate_limit_exceeded`, and a raise is
answered in 5 business days. [DOC] help:9028764.

### Publishing status and token life

| Case | Result | Mark |
|---|---|---|
| External, "Testing" | at most 100 listed test users; a warning screen; the refresh token expires in 7 days (only name/email/profile scopes are exempt, so `drive.file` is **not**) | [DOC] help:15549945; dev:identity/protocols/oauth2 |
| External, "In production" | refresh token lasts until revoked, or one of the rows below | [DOC] dev:identity/protocols/oauth2 |
| Not used for six months | stops working | [DOC] same |
| More than 100 live refresh tokens for one Google account on one client ID | the oldest dies "without warning" (matters if one account connects many organizations) | [DOC] same |
| Person removes access, or gave time-limited access, or a Workspace admin restricts the service (`admin_policy_enforced`) | stops working | [DOC] same |
| OAuth client idle for 6 months (no token exchange, no edit) | Google may delete it; restorable for 30 days | [DOC] dev:identity/protocols/oauth2/policies |
| "Personal" audience (new) | only the account that made it; no verification, no warning, no 7-day expiry; types Web, Desktop, Android, iOS (no TV type listed) | [DOC] help:15549945, help:15544987 |

---

## Part 2. Google: the calls

All over HTTPS with `Authorization: Bearer <access token>`.

### Sign-in

| Step | Request | Answer | Mark |
|---|---|---|---|
| Send the person | `GET https://accounts.google.com/o/oauth2/v2/auth?client_id=…&redirect_uri=…&response_type=code&scope=https://www.googleapis.com/auth/drive.file&access_type=offline&prompt=consent&state=…` | redirect back with `code`, `state` | [DOC] dev:identity/protocols/oauth2/web-server |
| Exchange | `POST https://oauth2.googleapis.com/token` form `code, client_id, client_secret, redirect_uri, grant_type=authorization_code` | `{"access_token","expires_in","refresh_token","scope","token_type":"Bearer"}`; `refresh_token_expires_in` only for time-limited access | [DOC] same |
| Refresh | same URL, `client_id, client_secret, refresh_token, grant_type=refresh_token` | new `access_token`, `expires_in` | [DOC] same |
| Revoke (disconnect) | `POST https://oauth2.googleapis.com/revoke` with `token` | 200; may take time to apply | [DOC] same |

A refresh token comes only with `access_type=offline`; a second consent may not return one without `prompt=consent`.
[DOC] same. Redirect URIs: HTTPS except localhost; no raw IP except localhost; the top-level domain must be on the
public suffix list. [DOC] same, "Redirect URI validation rules".

### Picking or creating a sheet with only `drive.file`

| Way | How | Needs | Mark |
|---|---|---|---|
| Create it | `POST https://sheets.googleapis.com/v4/spreadsheets` with `{"properties":{"title":…},"sheets":[{"properties":{"title":"Messages"}}]}`; answer holds `spreadsheetId` | the token only | [DOC] spreadsheets.create (2026-06-16) |
| Picker, JavaScript | Picker loaded from `apis.google.com`; `setOAuthToken`, `setDeveloperKey`, `setAppId(<project number>)` | API key restricted to the site **and** `https://docs.google.com/*`; the access token in the browser; Google scripts on our page | [DOC] dev:workspace/drive/picker/guides/web-picker |
| Picker, redirect | the authorization URL above plus `trigger_onepick=true&prompt=consent` (optional `mimetypes=application/vnd.google-apps.spreadsheet`); returns `picked_file_ids` and `code` | no JavaScript and no API key; `drive.file` only, no other scope with it. The page is titled "desktop and mobile apps" and also names a web client | [DOC] dev:workspace/drive/picker/guides/desktop-mobile-picker (2026-11-18) |
| Paste a sheet's address | does **not** work with `drive.file` unless the file was created by or picked through this app | | [DOC] the scope's definition; [⚠] the answer (404) |

### Tabs, header row, rows

| Input | Request | Result | Mark |
|---|---|---|---|
| List tabs | `GET /v4/spreadsheets/{id}?fields=properties.title,sheets.properties(sheetId,title)` | titles (change) and `sheetId` numbers (stable across renames) | [DOC] guides/concepts; [⚠] the `fields` mask string |
| Read header | `GET /v4/spreadsheets/{id}/values/'Messages'!1:1` | `{"range","majorDimension","values":[[…]]}` | [DOC] values.get |
| Name with spaces or signs | single quotes around the tab name in A1 | | [DOC] guides/concepts; [⚠] a `'` inside is doubled |
| Append by tab name | `POST /v4/spreadsheets/{id}/values/'Messages'!A1:append?valueInputOption=RAW&insertDataOption=INSERT_ROWS`, body `{"values":[["a","b"]]}` | `{"spreadsheetId","tableRange","updates":{…}}`; rows go after the "table" Sheets detects in the range, starting at its first column | [DOC] values.append |
| Append by tab id | `POST /v4/spreadsheets/{id}:batchUpdate`, `appendCells {sheetId, rows, fields}` with `userEnteredValue.stringValue` | after the last row with data; a rename does not matter; a string value is not read as a formula | [DOC] reference/rest/v4/spreadsheets/request; [⚠] the last clause |
| New field | `values.update` on the next header cell, then append | two messages at once can both add it; nothing in the API orders them | [⚠] inference |

### RAW against USER_ENTERED

| Input typed by a visitor | `RAW` | `USER_ENTERED` | Mark |
|---|---|---|---|
| `=1+2` | the text `=1+2` | a formula | [DOC] dev:workspace/sheets/api/guides/values |
| `=IMPORTXML(…)` | stored as text | a formula that runs in the owner's sheet and can send cell contents to another address | first: [DOC] same; second: [DOC] OWASP "CSV Injection" (formulas can exfiltrate); [⚠] for this function |
| `Mar 1 2016`, `$100.15` | stays text | becomes a date, a currency number | [DOC] same |
| `007`, `+44 20…` | stays text | read as a number or a formula | [⚠] |

With `RAW`, a later CSV export opened in Excel can still run a cell starting `=`, `+`, `-`, `@`, tab or CR. [DOC]
https://owasp.org/www-community/attacks/CSV_Injection; [⚠] that Sheets' export leaves it unescaped.

### Limits

| Limit | Value | Mark |
|---|---|---|
| Write requests | 300 a minute per project, **60 a minute per user per project**; reads the same | [DOC] dev:workspace/sheets/api/limits |
| Meaning | one project's 300 are shared by every organization on a hosted service; one Google account gets 60 however many forms write | [⚠] inference from the row above |
| Over it | HTTP 429; back off exponentially, maximum 32 or 64 s | [DOC] same |
| Per day | no limit within the per-minute quotas | [DOC] same |
| Payload, time | 2 MB recommended; 180 s | [DOC] same |
| Concurrency | to avoid 503, "1 request per second" per spreadsheet | [DOC] dev:workspace/sheets/api/troubleshoot-api-errors |
| Sheet size | help page says "Up to 20 million cells"; an API error seen in 2024 says 10000000 | [DOC] https://support.google.com/drive/answer/37603; [⚠] github.com/airbytehq/airbyte/issues/41977 |

### Errors

The Sheets error page gives no strings for these cases. Only the rows marked [RAN] are first-hand.

| Case | Status and words | Mark |
|---|---|---|
| Invented token on `values:append` | 401 `UNAUTHENTICATED` "Request had invalid authentication credentials. Expected OAuth 2 access token, login cookie or other valid authentication credential. See https://developers.google.com/identity/sign-in/web/devconsole-project." | [RAN] curl |
| No token | 403 `PERMISSION_DENIED` "Permission denied on the service." | [RAN] curl |
| Unknown client on the token URL | 401 `{"error":"invalid_client","error_description":"The OAuth client was not found."}` | [RAN] curl |
| Access taken back (at refresh) | `{"error":"invalid_grant","error_description":"Token has been expired or revoked."}` (also for the 7-day expiry) | [⚠] github.com/garrethdev/job-ops/issues/299, github.com/tradem/breakdown-rs/issues/1166; the code `invalid_grant` is [DOC] |
| Sheet deleted | 404 "Requested entity was not found." A sheet in the bin may still accept writes | [⚠] github.com/lemizalifts/gym-log/issues/462; memory |
| Tab renamed or removed (by name) | 400 `INVALID_ARGUMENT` "Unable to parse range: <range>" | [⚠] github.com/brekkylab/backlot/issues/1987 |
| Person's rights on the file removed | 403 "The caller does not have permission" | [⚠] memory |
| Over the limit | 429 `RESOURCE_EXHAUSTED` "Quota exceeded for quota metric 'Write requests' and limit 'Write requests per minute per user' of service 'sheets.googleapis.com' for consumer '…'." | status [DOC]; words [⚠] memory |
| Sheet full | 400 "This action would increase the number of cells in the workbook above the limit of 10000000 cells." | [⚠] airbyte issue 41977 |

The statuses 401, 403, 404, 400 and 429 can be told apart by code; the words should not be relied on. [⚠]

### Retry

`values.append` takes `valueInputOption`, `insertDataOption`, `includeValuesInResponse` and two render options. It has no
request id or idempotency key. [DOC] values.append reference. So a retry after a lost answer (timeout, 500, 503) can
write the row twice. [⚠] inference. What exists to check first: read back a column holding the message's id, or developer
metadata (dev:workspace/sheets/api/guides/metadata) [DOC]; neither makes the append and the check one step. [⚠]

---

## Part 3. Google on a self-hosted install

"No public address" = nothing on the internet can reach the install. Google never calls the install for a sheet append;
only the sign-in needs the person's *browser* to come back to it.

| Choice | Works with no public address | Verification | Token life | Picking a sheet | Mark |
|---|---|---|---|---|---|
| A. Own OAuth client, web type, install on `https://<name under a public suffix>` (may resolve only inside the network) | yes if it has such a name and a certificate; not on a bare IP, `http://`, `.local` | none for `drive.file` (domain shown instead of name) | 7 days in Testing; long in production or Personal | Picker (redirect or JavaScript) or create | redirect rules [DOC]; inside-only name [⚠] |
| B. Own OAuth client, Desktop type, redirect `http://127.0.0.1:port` | only if the browser runs on the install's machine (or a tunnel to it). Copying the code from the address bar is not a documented flow; Google ended its copy-paste (OOB) flow | as A | as A | redirect Picker or create | [DOC] dev:identity/protocols/oauth2/native-app; [⚠] the tunnel |
| C. Own OAuth client, "TVs and Limited Input devices" (device flow) | **yes, any install** | as A | as A, not Personal | create only: `drive.file` is allowed for this flow, `spreadsheets` is not; no Picker redirect | [DOC] dev:identity/protocols/oauth2/limited-input-device; [⚠] no Picker |
| D. Service account, sheet shared with its email | **yes** | none (no consent screen) | key does not expire by itself; access tokens 1 hour | paste the address; needs scope `spreadsheets` | [DOC] dev:identity/protocols/oauth2/service-account; [⚠] that sharing does not satisfy `drive.file` |
| E. Apps Script web app pasted into the sheet; the owner pastes its `/exec` address | **yes** (outgoing only) | the owner authorizes their own script | until removed | the script's own sheet | [DOC] dev:apps-script/guides/web; [⚠] the rest |
| F. A relay run by the project, using the project's own OAuth client, handing the grant to the install | maybe | the project's brand verification; tokens or a secret pass through a third party | | | [⚠] a design, not a Google feature; not checked against Google's policies |

Device flow details: `POST https://oauth2.googleapis.com/device/code` (`client_id`, `scope`) gives `device_code`,
`user_code`, `verification_url` (`https://www.google.com/device`), `interval`; then poll the token URL with
`client_id, client_secret, device_code, grant_type=urn:ietf:params:oauth:grant-type:device_code`. Errors:
`authorization_pending`, `slow_down`, `access_denied`. [DOC] the device page.

### Steps for the person

| Choice | Steps | Mark |
|---|---|---|
| A, B | 1 make a Google Cloud project; 2 enable Sheets API (and Picker API); 3 set app name and support email, audience External; 4 **publish to production** (else reconnect weekly); 5 make a client, add the exact redirect address (Authorized domains first); 6 paste ID and secret into Formward; 7 press Connect, allow, pick. JavaScript Picker also: an API key and the project number | [DOC] pages above; help:15549049 |
| A, Personal mode | Google's Personal onboarding page makes project and client in one form; then paste, connect. Only that Google account can connect | [DOC] help:15544987 |
| C | as A with the TV client type; then open google.com/device on any device and type the code | [DOC] |
| D | 1 project; 2 enable Sheets API; 3 create a service account; 4 Keys, add a JSON key, download; 5 upload it to Formward; 6 in the sheet, Share with the account's `…@….iam.gserviceaccount.com` address as Editor; 7 paste the sheet's address | [DOC] service-account page |
| E | open the sheet, Extensions > Apps Script, paste our script, Deploy as web app, access "Anyone", authorize, copy the address into Formward | [⚠] menu names; [DOC] deploy |

Catch for D: Google Cloud organizations created on or after 2024-05-03 forbid new service-account keys by default.
[DOC] https://docs.cloud.google.com/iam/docs/keys-create-delete. A service account cannot reliably *create* a sheet of its
own (no Drive storage). [⚠] third-party reports only, e.g. fivetran.com docs.

---

## Part 4. Slack

### Two kinds of app

| | A. `incoming-webhook` through OAuth | B. bot token with `chat:write` | Mark |
|---|---|---|---|
| Who picks the channel | the person, on Slack's screen | a list in Formward: `conversations.list` | [DOC] sl:messaging/sending-messages-using-incoming-webhooks; method page |
| Channels per connection | one; a second channel is a second trip through Slack | any | [DOC] same |
| Scopes | `incoming-webhook` | `chat:write`; `channels:read` for the list; `groups:read` for private; `chat:write.public` to post in public channels without being invited | [DOC] sl:reference/methods/chat.postMessage, conversations.list |
| Private channel | the person must be in it | the app must be invited; else `not_in_channel` | [DOC] same |
| Send | `POST <webhook url>` `{"text","blocks"}` → 200 `ok` | `POST https://slack.com/api/chat.postMessage` `{"channel","text","blocks"}` → `{"ok":true,"channel","ts"}` | [DOC] |
| Override channel, name, icon | no | name/icon need `chat:write.customize` | [DOC] |

OAuth: `https://slack.com/oauth/v2/authorize?client_id=…&scope=…&redirect_uri=…&state=…`, then `oauth.v2.access` with
`code, client_id, client_secret`. The code lives 10 minutes (`code_expired`). The redirect must be HTTPS. For A the
answer holds `incoming_webhook {channel, channel_id, configuration_url, url}`; for B `access_token` (`xoxb-…`),
`team {id,name}`, `bot_user_id`, `scope`. [DOC] sl:authentication/installing-with-oauth, sl:reference/methods/oauth.v2.access.

### Who must approve

| Question | Answer | Mark |
|---|---|---|
| Can another workspace install an app that is not in the Marketplace? | technically yes, at once: Manage Distribution > Activate Public Distribution ("unlisted"), HTTPS on all URLs | [DOC] sl:app-management/distribution |
| Is that allowed for a product? | API Terms (effective 2025-10-10): "You may not Commercially Distribute an Application that integrates with the Slack APIs unless you are authorized to do so under a separate agreement". Commercially distribute = "users could pay fees for your product, service, or features—whether it's a direct charge to access the App, a 'freemium' model where some features are gated, or a free App that connects to a paid product or service." "For most Applications" the agreement means Marketplace listing; a partner agreement is the other way | [DOC] https://slack.com/terms-of-service/api |
| Does it reach an app or manifest the customer creates? | the terms apply "regardless of whether you publish an off-the-shelf Application or you provide customers with a custom Application or Application template that connects to other products, services, or features"; not when everything was made for a single third party | [DOC] same |
| While waiting | "you may charge for it and offer paid plans before it's approved, including while you work toward the minimum installation requirement" | [DOC] sl:slack-marketplace/slack-marketplace-app-guidelines-and-requirements |
| Before submitting | the review guide: "installed on 10 or more active workspaces" (used in the past 28 days), else blocked. The guidelines: unsuitable if "installed on less than 10 active workspaces and have less than 20 monthly active users" | [DOC] review guide and guidelines (the two sentences differ on 10 AND/OR 20) |
| Time | preliminary review "up to 10 business days"; functional review "up to 10 weeks" for new apps (6 for changes); a resubmission in the first part goes to the back of the queue; no expediting | [DOC] sl:slack-marketplace/slack-marketplace-review-guide |
| What must exist | public landing page for the app, install path, privacy policy, support page without sign-up (answers within 2 business days), test account on our service, demo video of install to uninstall, reason per scope | [DOC] both pages |
| What users may still meet | some workspaces need an admin's approval, or allow only Marketplace apps | [DOC] distribution page |
| Limits for unlisted apps | the stated cuts are to `conversations.history`/`.replies` only (we need neither) | [DOC] sl:apis/web-api/rate-limits, changelog 2025-05-29 |

### Tokens, limits, errors

| Topic | Fact | Mark |
|---|---|---|
| Token life | without rotation "the access token never expires"; with it, 12 hours plus a single-use refresh token; rotation cannot be turned off | [DOC] sl:authentication/using-token-rotation |
| PKCE | if enabled, refresh tokens expire in 30 days; desktop/localhost redirects cannot request bot scopes | [DOC] sl:authentication/using-pkce |
| Uninstall | apps with only bot/`incoming-webhook` scopes are generally not removed when the installer leaves | [DOC] distribution page |
| Rate, posting | about 1 message a second per channel, bursts allowed; "several hundred messages per minute" per workspace | [DOC] chat.postMessage, rate-limits |
| Rate, listing channels | Tier 2, 20+ a minute | [DOC] conversations.list |
| Over it | HTTP 429 with `Retry-After: <seconds>`, webhooks too; applies per method, per workspace | [DOC] rate-limits |
| Retry | `chat.postMessage` documents no idempotency key; a retry after a lost answer can post twice | [DOC] the argument list (none); [⚠] consequence |

Web API errors come as `{"ok":false,"error":"…"}`, HTTP 200. [RAN] fake token → `{"ok":false,"error":"invalid_auth"}`; no
token → `not_authed`.

| `error` | Slack's words | Mark |
|---|---|---|
| `channel_not_found` | "Value passed for channel was invalid." | [DOC] chat.postMessage |
| `not_in_channel` | "Cannot post user messages to a channel they are not in." | [DOC] |
| `is_archived` | "Channel has been archived." | [DOC] |
| `token_revoked` | "Authentication token is for a deleted user or workspace or the app has been removed when using a user token." | [DOC]; [⚠] which of `token_revoked`, `account_inactive`, `invalid_auth` a bot token gets after uninstall |
| `account_inactive` | "Authentication token is for a deleted user or workspace when using a bot token." | [DOC] |
| `token_expired` | "Authentication token has expired" | [DOC] |
| `ratelimited` | "…Refer to the Retry-After header for when to retry the request." | [DOC] |
| `rate_limited` | "Application has posted too many messages…" | [DOC] |
| `restricted_action`, `no_permission`, `msg_blocks_too_long` | workspace setting; app lacks access; blocks too long | [DOC] |

| Webhook answer (plain text body) | Status | Mark |
|---|---|---|
| `invalid_payload`, `user_not_found` | 400 | [DOC] sl:changelog/2016-05-17-changes-to-errors-for-incoming-webhooks |
| `action_prohibited` | 403 | [DOC] |
| `channel_not_found` | 404 | [DOC] |
| `channel_is_archived` | 410 | [DOC] (not the Web API's `is_archived`) |
| `no_service`, `no_active_hooks`, `invalid_token` | disabled, removed or invalid | [DOC] webhook page; [⚠] status |
| invented address | 404 `no_team` | [RAN] curl |

Formatting: keep `text` to 4,000 characters; cut off above 40,000 with `message_truncated` [DOC] chat.postMessage.
Blocks: 50; section text 3,000; 10 fields of 2,000; header 150; escape `&`, `<`, `>`; `* _ ~` cannot be escaped [CODE]
`internal/webhook/slack.go`, which already applies them.

---

## Part 5. Slack on a self-hosted install

The app belongs to the owner's own workspace ("internal"): no review, normal rate limits [DOC] distribution page. Whether
the API Terms' template clause (Part 4) reaches it is a reading of the terms, not settled here.

| Choice | Public address | Channel list in Formward | Mark |
|---|---|---|---|
| 1. Paste an incoming webhook (exists today in the form) | not needed | no | [CODE] slack.go; [DOC] webhook page |
| 2. App from our manifest, paste the webhook it gives | not needed | no | [DOC] sl:app-manifests |
| 3. App from our manifest, paste the bot token (`xoxb-…`) shown after installing to own workspace | not needed (no redirect) | yes | [DOC] distribution, "Undistributed apps" |
| 4. Own app with OAuth redirect into the install | HTTPS address the browser can reach | yes | [DOC] OAuth page |

Manifest link: `https://api.slack.com/apps?new_app=1&manifest_yaml=<URL-encoded>` (or `manifest_json=`). [DOC]
sl:app-manifests.

| Choice | Steps | Mark |
|---|---|---|
| 1 | Create New App > name, workspace > Incoming Webhooks on > Add New Webhook to Workspace > pick channel, Authorize > copy URL > paste | [DOC] webhook page |
| 2 | open our link > pick workspace > Next > Create > Install, pick channel > copy webhook URL > paste | [DOC] manifest page; [⚠] the button labels after Create |
| 3 | open our link > pick workspace > Create > Install to Workspace > copy Bot User OAuth Token > paste; invite the app to private channels | [DOC]; [⚠] labels |
| 4 | as 3, plus add the redirect URL, paste client ID and secret, press Connect | [DOC] |

---

## Part 6. Go libraries

[RAN] `mods.sh <import>`: `mktemp -d`, `go mod init`, a `main.go` with one blank import, `go mod tidy`,
`go list -m all`, `go mod graph`, `go build`. go1.27.4 darwin/arm64. Sizes are of that empty program.

| Import | Version | Modules that supply packages | `go list -m all` / graph lines | non-std packages | binary |
|---|---|---|---|---|---|
| `net/http` (standard) | | 0 | 1 / 2 | 0 (+ probe) | 5.11 MB |
| `golang.org/x/oauth2` | v0.38.0 | 1 | 3 / 5 | 2 (+ probe) | 5.31 MB |
| `golang.org/x/oauth2/jwt` (service account) | v0.38.0 | 1 | 3 / 5 | 4 (+ probe) | 5.31 MB |
| `golang.org/x/oauth2/google` | v0.38.0 | 2 (+ `compute/metadata`) | 3 / 6 | 11 (+ probe) | 5.58 MB |
| `google.golang.org/api/sheets/v4` | v0.319.0 | **26** (grpc, protobuf, OpenTelemetry, …) | 63 / 279 | 224 (+ probe) | 19.25 MB |
| `github.com/slack-go/slack` | v0.36.0 | 2 (+ `gorilla/websocket`) | 6 / 9 | 6 (+ probe) | 5.83 MB |

This repository already has `golang.org/x/oauth2 v0.35.0` as an indirect dependency (through the MCP SDK) and Go 1.25.4.
[CODE] `go.mod`; [RAN] `go mod why -m golang.org/x/oauth2`. The newest oauth2 and api releases declare Go 1.26. [RAN]
`go list -m -json …@latest`.

| Library | Official? | Covers | Activity (2026-12-25) | Good | Bad | Mark |
|---|---|---|---|---|---|---|
| `google.golang.org/api` | yes, Google | all Google REST APIs, generated | v0.319.0 on 12-14; pushed 12-24; 27 open issues | typed, official | "in maintenance mode"; large tree | [RAN] `gh api`; [DOC] its README |
| `golang.org/x/oauth2` | yes, Go team | OAuth2 flows, token refresh, device flow, JWT | v0.38.0 on 11-06; 65 open issues | small, already present | | [RAN]; [⚠] device flow support |
| `slack-go/slack` | **no**, community; the `slackapi` organization has no Go SDK | Web API, events, socket mode | v0.36.0 on 11-14; pushed 12-25; 16 open issues | broad, active | pre-1.0; more than two calls' worth | [RAN] `gh api` |
| plain `net/http` | | the calls here are few (token, create, get, values get/update/append; authorize, access, postMessage, list) | | no new module | refresh, 429 and error mapping are ours; service-account signing needs RS256 (`crypto/rsa`) | [⚠] judgement of effort |

---

## Expected values for tests

| ID | Given | Expect | Source |
|---|---|---|---|
| E1 | the Google sign-in address | scope is exactly `.../auth/drive.file`, `access_type=offline`, `prompt=consent`, a `state` | Part 2 |
| E2 | a field `=IMPORTXML("x","y")` | sent so the cell holds that text (`RAW` or `stringValue`) | Part 2 |
| E3 | token answer `invalid_grant` | the connection is marked lost; the message waits and can be sent again | Part 2, errors |
| E4 | 429 from Sheets | retried later with growing waits | Part 2, limits |
| E5 | Slack 429 with `Retry-After: 30` | no call of that method for that workspace for 30 s | Part 4 |
| E6 | webhook 410 `channel_is_archived` or API `is_archived` | a failure that is not retried by itself | Part 4 (the retry rule is ours) |
| E7 | a lost answer on append or post | a retry may duplicate | Parts 2, 4 |
| E8 | OAuth return older than 10 minutes (Slack) | `code_expired`, start again | Part 4 |

## Differs from our plan

- D1. `connect.slack.on` and `form.action.slack` show a channel list inside Formward. An incoming-webhook connection has
  the channel picked on Slack's screen, one per connection. The drawn list needs a bot token. Raises: which kind of app?
- D2. `connect.sheet.off` says "Google asks you to allow it, then you pick a sheet". A service account, a device-flow
  client or a pasted script has a different sequence. Raises: may a self-hosted install show different screens and words?
- D3. The drawn flow is one click. On a self-hosted install every choice asks the owner to make something at Google or
  Slack first. Raises: what does a self-hosted install show before it has been set up?
- D4. The drawn list of channels implies a hosted Slack app installed by other workspaces. Slack's terms tie that to a
  Marketplace listing or a partner agreement for products with paid features, and listing needs 10 active workspaces and
  weeks of review. Raises: what ships for Slack on the hosted service before approval?
- D5. "A new field gets a new column at the end" and retry (F40) assume ordered, once-only writes. Neither API gives
  that. Raises: is a rare duplicate row or message acceptable, or is a message id column wanted?

## Bearing on open questions

- "We only see the sheets you pick": true with `drive.file`; not true with `spreadsheets` or with a service account that
  asks for it (the account sees what was shared with it, the scope's words are wider). [DOC]/[⚠]
- "For a private channel, invite Formward to it first": matches a bot token. [DOC]

## Not verified

- The exact Sheets error words (revoked, deleted, renamed, over limit, full, no permission): a test project with a real
  sheet settles all of them.
- Whether a sheet in the bin still takes rows; whether the cell limit is 10 or 20 million: same test.
- Redirect Picker with a **web** client on a hosted service: the page is written for desktop and mobile. A test project.
- JavaScript Picker with a device-flow token; a service account under `drive.file`; its inability to create sheets: same.
- A redirect to an HTTPS name that resolves only inside a network, and whether the console accepts it without domain
  verification: a test client.
- Which error a Slack bot token gets after uninstall: a test workspace.
- Whether Slack's terms reach a self-hosted owner's own app made from the project's manifest, and an open-source install
  that pays nobody: a written answer from Slack, or a lawyer.
- Whether the Marketplace would accept an app that only posts form messages: the guidelines list reasons for refusal but
  do not decide it; a submission does.
- Apps Script web app behaviour (redirect on POST, quotas, warnings): a test sheet.

## A further question seen

Google Workspace administrators can block third-party apps, and Slack workspaces can require admin approval; what the
screens say in those two cases is not drawn.
