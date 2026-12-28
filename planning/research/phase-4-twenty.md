# Phase 4: how Twenty v2.75.0 saves a person

Scope: F36, F37, F40 (save the person in Twenty). Dated 2026-12-25. The decisions are the owner's: where Twenty
differs from our plan, this file says so and does not pick.

Nothing was run against a real Twenty workspace and no Twenty server was started. What ran: unauthenticated and
fake-key requests to `api.twenty.com` (it reported `appVersion` v2.75.2), and pure functions lifted from the source.
Every successful write and every answer that needs a valid key is read from code, not observed.

**Tried on 2026-12-28** against 2.75.3 and 1.17.0: `planning/progress/phase-4/T33-source.md`. Its part 4 lists what is wrong below
(rights, blanks round an address, the answers of 1.17, quoting in filters, text sent as markdown). Where the two differ, that note holds.

## Source key
- [DOC] `github.com/twentyhq/twenty`, tag `twenty/v2.75.0` (commit b116290f56), `packages/twenty-docs/`
- [CODE] same tag, `packages/twenty-server/src/` (paths below are under it unless they say otherwise); older tags
  read file by file for Part 6
- [RAN] a scratch script that loads functions from the clone and runs them on made-up data, and `curl` against
  `api.twenty.com` with no key or a made-up one. The script is not kept; the inputs and results are below
- [⚠] not verified

## Part 1: signing in

One API key per connection is the path that exists for a script or a server. OAuth for third-party apps also exists.

| Input | Result | Why | Mark |
|---|---|---|---|
| Who makes a key | a member whose role has the **Developers** permission; Admin has it, default Member does not | `developers/extend/api.mdx` | [DOC] |
| Where | Settings -> **Developers** -> API -> Create API key: name, role (required), expiration date (required). Shown once | same; `api-key/dtos/create-api-key.input.ts` | [DOC] [CODE] |
| Lifetime | ends at the chosen date. The key is a JWT whose `exp` is that date. The server itself sets no maximum (`100y` if none given internally) | `api-key.service.ts` `generateApiKeyToken` | [CODE] |
| Regenerate / delete | the old key stops at once | `api.mdx` | [DOC] |
| Header | `Authorization: Bearer <key>` | `api.mdx` | [DOC] |
| Role | the key can do what its role allows, nothing more; only roles "Assignable to API Keys" | `api.mdx` | [DOC] |
| Narrow role on Twenty's cloud | custom roles depend on the workspace's Twenty subscription tier; otherwise Admin and Member are the built-in roles. Self-hosted has custom roles | `permissions.mdx` "Create a Role" | [DOC] |
| OAuth discovery | `GET /.well-known/oauth-authorization-server` lists authorize, token, register, revoke; scopes `api`, `profile`; `client_id_metadata_document_supported: true` | live answer | [RAN] |
| OAuth client registration | `POST /oauth/register` (RFC 7591), public client with PKCE, per server, limited to 10 per hour per caller | `oauth-registration.controller.ts`, `oauth.mdx` | [CODE] [DOC] |
| OAuth tokens | access token `expires_in` 1800 s plus refresh token; `client_credentials` needs a hand-made app registration installed in exactly one workspace | `oauth.mdx` | [DOC] |
| OAuth on older self-hosted | the registration controller is absent at v1.17.0, present at v1.21.0 | tags | [CODE] |

### Smallest rights

Object permissions are **See** (read), **Create** (separate since 2.57), **Edit** (update), Delete, Destroy.
An object with no override follows the role's "All objects" setting, system objects included
(`permissions/role/utils/compute-role-records-permissions.util.ts`) [CODE].

| Object | Needed to | Rights | Mark |
|---|---|---|---|
| people | find, create, update, upsert | See, Create, Edit | [CODE], set not tried [⚠] |
| companies | find, create, link | See, Create (Edit only to change one) | [⚠] |
| notes | create the note | See, Create | [⚠] |
| noteTargets (a system object) | link the note | See, Create | [⚠] |
| metadata read (list fields) | `GET /rest/metadata/...` | no permission flag required (`requiredPermissionFlags: []`) | [CODE] |
| metadata write, settings flags | never needed | | [DOC] |

An upsert looks the person up including soft-deleted rows and may update, so a role without Edit fails on the
second message from the same person [CODE].

## Part 2: requests and answers

Base address: cloud `https://api.twenty.com/`, self-hosted `https://{their-domain}/` [DOC `api.mdx`].
Core records: `/rest/...` and `/graphql`. Schema: `/rest/metadata/...` and `/metadata` [DOC].
Headers: `Authorization: Bearer <key>`, `Content-Type: application/json` [DOC].

REST statuses: POST 201; GET, PATCH 200 (`rest-api-core.controller.ts`) [CODE].

| Task | Request | Answer | Mark |
|---|---|---|---|
| Check the key | `GET /rest/people?limit=1` (also proves See on people) | 200 `{"data":{"people":[...]},"totalCount":n,"pageInfo":{...}}` | [CODE] |
| Check the key, rights aside | `GET /rest/metadata/objects?limit=1` | 200; says nothing about record rights | [CODE] |
| Find by email | `GET /rest/people?filter=emails.primaryEmail[eq]:"ada%2Bx@example.com"` | same list shape; soft-deleted left out | [CODE] |
| Find including deleted | add `,deletedAt[is]:NOT_NULL` to see only deleted ones: a `deletedAt` condition widens the query to deleted rows | | [CODE] [RAN parse only] |
| Create | `POST /rest/people` `{"name":{"firstName":"Ada","lastName":"Lovelace"},"emails":{"primaryEmail":"ada@example.com"}}` | 201 `{"data":{"createPerson":{...}}}` | [CODE] |
| Create with our own id | add `"id":"<uuid>"` (any valid non-nil, non-max UUID) | 201; the same id again is a duplicate error | [CODE] |
| Update | `PATCH /rest/people/{id}` | 200 `{"data":{"updatePerson":{...}}}` | [CODE] |
| Upsert | `POST /rest/people?upsert=true` (or `/rest/batch/people?upsert=true`, max 200). Only the exact string `true` counts | 201 `createPerson` / `createPeople`, for an update too | [CODE] [DOC] |
| Company by domain | `GET /rest/companies?filter=domainName.primaryLinkUrl[eq]:"example.com"` | list shape | [CODE], stored form [⚠] for old rows |
| Company by name | `GET /rest/companies?filter=name[ilike]:"Acme"` (name is not unique: 0, 1 or many) | list shape | [CODE] [⚠ ilike without % equals a case-blind match] |
| Create company | `POST /rest/companies` `{"name":"Acme","domainName":{"primaryLinkUrl":"example.com"}}` | 201 `{"data":{"createCompany":{...}}}` | [CODE] |
| Link company | `"companyId":"<id>"` on create, upsert or update; or `"company":{"connect":{"where":{"domainName":{"primaryLinkUrl":"example.com"}}}}` (fails if none; unique fields only); or `"company":{"create":{"name":"Acme"}}` (same transaction; 2.45 seen, not in 2.0) | | [DOC] [CODE] |
| Note | `POST /rest/notes` `{"title":"...","bodyV2":{"markdown":"..."}}` | 201 `{"data":{"createNote":{...}}}` | [CODE] |
| Link note to person | `POST /rest/noteTargets` `{"noteId":"<id>","targetPersonId":"<id>"}` | 201 `{"data":{"createNoteTarget":{...}}}` | [CODE] |
| Note and link in one call | `POST /rest/noteTargets` `{"targetPersonId":"<id>","note":{"create":{"title":"...","bodyV2":{"markdown":"..."}}}}` | one transaction | [DOC shape on taskTarget] [⚠ for notes] |
| GraphQL equivalents | `createPerson(data:, upsert: true)`, `updatePerson(id:, data:)`, `people(filter:{emails:{primaryEmail:{eq:"..."}}}){edges{node{id}}}`, `createNote`, `createNoteTarget` | errors come with HTTP 200 in `errors[]` | [DOC] [CODE] [RAN for auth errors] |

Note targets: the fields are `noteId` plus one of `targetPersonId`, `targetCompanyId`, `targetOpportunityId`.
`(note, targetPerson)` is unique among non-deleted rows since 2.38 [CODE].

`bodyV2.markdown` is converted to Twenty's rich text. A visitor's text put there is read as markdown (links,
headings) [CODE `record-transformer/utils/transform-rich-text.util.ts`].

### Upsert: what it matches and what it does

It matches on `id` and on every unique index of the object. On a standard person that is `id` and
`emails.primaryEmail`; on a company `id` and `domainName.primaryLinkUrl` (not the name). A workspace that made a
custom field unique adds it [CODE `get-conflicting-fields.util.ts`].

| ID | Given | Result | Mark |
|---|---|---|---|
| U1 | a live person with this primary email | updated | [RAN] |
| U2 | only a soft-deleted person with it (2.59+) | a **new** person is created | [RAN] [CODE] |
| U3 | only a soft-deleted person with it (before 2.59) | that one is matched; the update sets `deletedAt: null`, so it is **restored** | [RAN with the old flag] [CODE] |
| U4 | the email is only among another person's additional emails | a new person | [RAN] |
| U5 | no email in the data | always a new person | [RAN] |
| U6 | `primaryEmail: null` | a new person | [RAN] |
| U7 | `id` of one person, email of another | error "Multiple records found with the same unique field values for id (id: Z); emails (emails.primaryEmail: ada@example.com). Cannot determine which record to update." (400) | [RAN] [CODE] |
| U8 | existing name "Ada King", data says "Ada Lovelace" | overwritten: every field sent is written | [CODE] |
| U9 | a field not sent | left as it is | [CODE], composite sub-fields below [⚠] |
| U10 | `emails` sent with only `primaryEmail` | additional emails kept | [CODE] [⚠ not run against a database] |
| U11 | `emails` sent without `primaryEmail` | the transformer writes `primaryEmail: null` | [CODE] |
| U12 | email `Ada.Lovelace@Example.COM` | stored and matched as `ada.lovelace@example.com` | [RAN] |
| U13 | email `" ada@example.com "` | spaces are **kept** by this transform: trim before sending | [RAN] (a later validation may refuse it [⚠]) |
| U14 | `createdBy` on an update | dropped, the original stays | [CODE] |

There is no "fill only what is empty" option: that takes find, compare, PATCH [CODE].

### Company domain and filter strings

| Input | Result | Mark |
|---|---|---|
| `Acme.com`, `https://www.Acme.com/contact?x=1`, `www.acme.com.`, `ada@acme.com`, `http://acme.com:8080` | stored as `acme.com` | [RAN] normalizeDomain |
| `shop.acme.com` | `shop.acme.com` | [RAN] |
| `münchen.de` | `xn--mnchen-3ya.de` | [RAN] |
| `Acme Inc` | `acme inc` (a name is accepted as a "domain") | [RAN] |
| filter `name[eq]:Acme, Inc` | 400 `'filter' invalid for ' Inc'. eg: price[gte]:10` | [RAN] |
| filter `name[eq]:"Acme, Inc"` or `"Acme (EU)"` | works | [RAN] |
| filter `name[eq]:Acme)` | 400 `'filter' invalid. 1 open bracket is missing in the query` | [RAN] |
| filter `name[eq]:"a\"b"` | value keeps the backslashes: `a\"b` | [RAN] |
| unencoded `+` in the query string | arrives as a space: encode the filter | [RAN] |

## Part 3: fields

Standard person fields a form could fill [CODE `compute-person-standard-flat-field-metadata.util.ts`,
`twenty-shared/src/types/composite-types/`]:

| Field | Type | Shape |
|---|---|---|
| `name` | FULL_NAME | `{"firstName","lastName"}`, no single full-name property |
| `emails` | EMAILS | `{"primaryEmail","additionalEmails":[...],"categories":{}}` |
| `phones` | PHONES | `{"primaryPhoneNumber","primaryPhoneCountryCode","primaryPhoneCallingCode","primaryPhoneCategory","additionalPhones":[...]}` |
| `linkedinLink` | LINKS | `{"primaryLinkLabel","primaryLinkUrl","secondaryLinks":[...]}` |
| `jobTitle` | TEXT | string |
| `company` | relation | `companyId` |

A workspace may have switched any of them off or added its own. (`city` is not in this version's standard list.)

Listing fields: `GET /rest/metadata/objects` returns objects with their `fields`; pick `nameSingular == "person"`.
Or GraphQL on `/metadata`. Paginated with `limit`, `starting_after` [CODE].

| Point | Value | Mark |
|---|---|---|
| Two answer shapes | `{"data":{"objects":[...]},...}` (legacy) or `{"data":[...],...}` behind the workspace flag `IS_REST_METADATA_API_NEW_FORMAT_DIRECT`. A client must read both | [CODE] |
| Field properties | `id`, `name`, `label`, `type`, `options`, `settings`, `isActive`, `isSystem`, `isNullable`, `isUnique`, `objectMetadataId`, `applicationId` | [CODE] `field-metadata.dto.ts` |
| Telling custom fields apart | `isCustom` is in the DTO at v1.17 and v2.0, **gone** at v2.45 and later; `isSystem` and `isActive` stay | [CODE] |
| Custom field value | sent under its `name` at the top level of the person | [DOC] |
| SELECT value | must be one of the options' `value` (UPPER_SNAKE_CASE), not the label | [DOC] |

## Part 4: errors

REST body: `{"statusCode":n,"error":"...","messages":["..."],"code":"..."}` (`code` only on some)
[CODE `http-exception-handler.service.ts`]. Match on status and the start of `messages[0]`; record errors are
localised in `userFriendlyMessage` on GraphQL.

| Case | Status | Body | Mark |
|---|---|---|---|
| no key | 403 | `{"statusCode":403,"messages":["Missing authentication token"],"error":"FORBIDDEN_EXCEPTION"}` | [RAN] |
| not a key, or signed by another server | 401 | `{"statusCode":401,"messages":["Token invalid."],"error":"UNAUTHENTICATED"}` | [RAN] |
| expired (past its date) | 401 | `"Token has expired."`, `UNAUTHENTICATED` | [CODE] |
| deleted / revoked | **403** | `"This API Key is revoked"`, `FORBIDDEN_EXCEPTION` | [CODE] |
| GraphQL, no or bad key | **200** | `errors[0].extensions.code = "UNAUTHENTICATED"`; bad key message "Token invalid." | [RAN] |
| role lacks the right | 403 | `"code":"PERMISSION_DENIED"`, message starts `Entity performing the request does not have permission` (may continue `: records of "person" are not writable through the API` or `: no permission to write field "x" on "person"`) | [CODE] |
| unique email taken (create or update) | 400 | `"error":"BadRequestException"`, `A duplicate entry was detected: unique constraint person.IDX_UNIQUE_<hash> was violated` (without the constraint part when unknown; older versions say only `A duplicate entry was detected`) | [CODE] |
| soft-deleted person with the same email | none on 2.59+ (a second person is made); before 2.59 the duplicate error on create | Part 2 U2, U3 | [CODE] |
| unknown field | 400 | `Object person doesn't have any "foo" field.` | [CODE] |
| unknown object in the path | 400 | `object 'person' not found. Did you mean 'people'?` | [CODE] |
| `connect` finds no company | 400 | a `CONNECT_RECORD_NOT_FOUND` error; text built at run time | [CODE] [⚠ text] |
| bad UUID in the path | 400 | `'x' is not a valid UUID` | [CODE] |
| too many requests (2.45+ seen) | 429 | `{"statusCode":429,"error":"RATE_LIMITED","messages":["Rate limit exceeded for apiKey: 100 requests per 60s."],"retryAfterSeconds":n,...}`; headers `Retry-After`, `X-RateLimit-Limit`, `-Remaining`, `-Reset` | [CODE] |
| too many requests (1.17 to 2.20) | 429 | `Limit reached (100 tokens per 60000 ms)`, no `Retry-After` | [CODE] |
| too many, GraphQL | 200 | error code `RATE_LIMITED` (new) or a bad-user-input code (old) | [CODE] |
| body too large | 413 expected | server limit `100MB` (`text/plain` 1024kb); a proxy in front may be lower | [CODE] limit; [⚠] status and body |
| Twenty down | no answer, or a proxy's 502/503/504 that is not JSON | | [⚠] |

Limits: 100 per second and 100 per minute **per workspace**, shared by all its API keys, both on the cloud and by
default self-hosted (`API_RATE_LIMITING_SHORT_*`, `_LONG_*`) [DOC] [CODE]. Each record call counts once; an upsert
counts once. Saving one person with company and note takes about 2 to 5 calls.

## Part 5: a retry

| Point | Result | Mark |
|---|---|---|
| Idempotency key | none found for the record API (no `Idempotency-Key` handling in the REST path) | [CODE] search |
| Person, answer lost | `?upsert=true` with the email converges on one person | [CODE] |
| Person, no email | upsert cannot match: a second person. A fixed `id` of our own stops it (second POST is a duplicate error; with upsert it updates) | [CODE] |
| Fixed id, person deleted meanwhile | upsert by `id` matches the deleted row and restores it, on every version | [CODE] |
| Note, answer lost | a plain retry makes a second note. With a fixed `id` the retry is a duplicate error (400), or with upsert an update | [CODE] |
| Note link | unique `(note, targetPerson)` since 2.38: the retry is a duplicate error. Before 2.38 a second link can appear | [CODE] |
| Company by name | not unique: a retry or two submits at once can make two companies; a fixed `id` covers a retry of one message only | [CODE] |
| Two submits of one new email at once | upsert reads, then inserts, so one can get the duplicate error; retrying it updates | [⚠] race not reproduced |

A uuid derived from our message id (for example version 5) passes Twenty's id check [CODE `isValidUuid`].

## Part 6: self-hosted versions

| Change | Versions | Effect | Mark |
|---|---|---|---|
| note target field | `personId` up to v1.16.0 (2026-01-24); `targetPersonId` from v1.17.0 (2026-02-18) | other request body | [CODE] |
| REST `upsert` parameter | not found at v1.0.0; present from v1.17.0 | | [CODE] |
| nested `create` of a related record | 2.45 and later; not at 2.20 | older: two calls | [CODE] |
| company `domainName` normalised as a domain | from 2.45 (not at 2.20) | older stores a URL, so an exact domain filter can miss | [CODE] |
| API settings page name | "APIs & Webhooks" (1.17 to 2.10), "MCP & APIs" (2.20 to 2.45), "Developers" (2.60 and the docs at 2.75) | our help line | [CODE] [DOC] |
| Create right separate from Edit | 2.57 | role set-up | [CODE] |
| unique indexes skip soft-deleted rows | 2.59 (2026-11-16) | U2 against U3 | [CODE] |
| `isCustom` on field metadata | gone by 2.45 | listing custom fields | [CODE] |
| rate-limit answer and headers | new form by 2.45 | Part 4 | [CODE] |
| note body | `bodyV2` from 1.0; `markdown` accepted throughout | same request | [CODE] |

Version of a server: `GET /client-config` needs no key and has `appVersion` (cloud: `v2.75.2`) [RAN]. A
self-hosted server takes it from `APP_VERSION`, so it can be empty [⚠].

## Expected values for tests

| ID | Given | Expect | Source | Test name |
|---|---|---|---|---|
| E1 | save with a made-up key, fake server answering 401 `UNAUTHENTICATED` | connection lost | P4 | twenty_401_loses_connection |
| E2 | 403 `This API Key is revoked` | connection lost | P4 | twenty_revoked_is_403_and_loses_connection |
| E3 | 403 `PERMISSION_DENIED` | a rights failure, not a lost key | P4 | twenty_missing_right_is_not_lost_key |
| E4 | 429 with `Retry-After: 30` | retried no sooner than 30 s | P4 | twenty_429_waits_retry_after |
| E5 | 429 without the header | retried later on our own schedule | P4 | twenty_429_without_header_backs_off |
| E6 | 400 `A duplicate entry was detected...` on a note with our id | counted as already saved | P5 | twenty_duplicate_note_id_is_success |
| E7 | a network timeout after the person was sent, then a retry | the same request with `upsert=true`; one person | P5 | twenty_lost_answer_one_person |
| E8 | email `Ada.Lovelace@Example.COM` | the search uses the lower-case form | P2 U12 | twenty_email_lowercased |
| E9 | email `ada+x@example.com` in a filter | sent percent-encoded and quoted | P2 | twenty_filter_is_encoded |
| E10 | company `Acme, Inc` | quoted in the filter | P2 | twenty_company_name_quoted |
| E11 | metadata answer in either shape | the same field list | P3 | twenty_reads_both_metadata_shapes |
| E12 | no email field mapped or it is empty | behaviour as the owner decides; never an upsert that assumes a match | P2 U5 | twenty_without_email |

## Differs from our plan

- D1 The connect screen says "In Twenty: Settings, then APIs and webhooks." vs current Twenty, where it is
  Settings -> Developers (older servers use two other names). Raises: which wording?
- D2 The screen asks for address and key only. A key always has an expiry date and a role. Raises: do we say which
  role to pick, and warn before or only after the key expires (the date is readable inside the key, a JWT: reading
  it is [⚠] untried)?
- D3 "Each person who writes becomes a contact, and is updated the next time." A plain upsert overwrites a name a
  colleague corrected in Twenty. Raises: overwrite, or fill only what is empty?
- D4 The same sentence: a person deleted in Twenty is made again (2.59+) or restored (older) when they write.
  Raises: is that wanted?
- D5 "What goes where" has one **Name**; Twenty has first and last. Raises: the split rule (first word / rest, last
  word / rest, or all in first), and what one word does.
- D6 **Company** is one form field, a name. Twenty's only unique company key is the domain. Raises: match by name
  (case-blind, first of several?), by the email's domain (free-mail domains then group strangers), or both?
- D7 **Note**: one new note per message, or one per person? Title? Should the visitor's markdown be neutralised?
- D8 The screen lists Name, Email, Company, Note. Custom and other standard fields (job title, phone) can be listed
  through the metadata API, with types (SELECT, NUMBER, DATE) that free form text may not fit. Raises: offer only
  the four, or also which types?
- D9 A form with no email, or one the visitor left empty, cannot be matched. Raises: save anyway (a new contact
  each time) or skip the step and say so in the history?

## Bearing on open questions

- "Connection lost": Twenty separates a bad or expired key (401), a revoked one (403 with its own message) and
  missing rights (403 `PERMISSION_DENIED`). One banner or two.
- Oldest version to support: 2.59 has the soft-delete behaviour of U2; 1.17 is the oldest with `targetPersonId`
  and upsert.

## A question outside this one

The address is typed by an organization, so on a shared server it can point at internal hosts. That needs its own
rule for every outgoing action (webhook too).

## Not verified

- Every answer that needs a valid key (201 bodies, duplicate, permission, unknown field, 429). Would settle: one
  run against a throwaway Twenty (containers or a test workspace with made-up data) on a machine that can carry it.
- The smallest role: make exactly that role and run the five calls.
- Body-too-large status and body; what a proxy or the cloud edge answers when Twenty is down.
- Partial composite updates (`name` with only `firstName`, `emails` with only `primaryEmail`) against a database.
- Nested note create through `noteTargets`; the text of a failed `connect`.
- The race of two upserts for one new email.
- Whether an existing workspace upgraded from an old version has the indexes and settings a new one has (the upgrade
  commands say so; none was run).
- Behaviour between the tags sampled in Part 6: "from 2.45" means present at 2.45 and absent at 2.20.
