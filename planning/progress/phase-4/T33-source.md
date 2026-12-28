# T33: what a real Twenty answered (2.75.3 and 1.17.0)

Run 2026-12-28 on two throwaway Twentys (own database each, made-up people, example.com), one at a time, both removed after. **[RAN]** = seen then.
**[CODE]** = read in that server. **[⚠]** = not verified. Scripts, raw answers (`raw-v2.jsonl`, `raw-v1.jsonl`, with request bodies) and screenshots,
not kept in the repository: `/private/tmp/claude-501/s/304821669649/scratchpad/T33`. Below, **new** = 2.75.3, **old** = 1.17.0; one answer = both.

## 1. Exact behaviour
### Keys, rights, connecting
- `Authorization: Bearer <key>`. The key is a JWT (new ES256, old HS256) with claims `sub`, `type:"API_KEY"`, `workspaceId`, `iat`, `exp` (the date
  chosen), `jti` [RAN].
- **Smallest role, new:** See + Edit on people, companies, notes **and noteTargets**, nothing else, no permission flag. There is **no Create right**:
  a role has see, edit, delete, destroy [RAN API and UI]. noteTarget left unsaid: link 403; All objects = see + edit: link 201. UI: Members > Roles >
  role > filter > "Advanced objects" > Note Targets [RAN].
- **Smallest role, old:** See + Edit on people, companies, notes. noteTarget takes no rights ("Cannot add object permission on system object") and
  linking works [RAN]. Edit without See is refused when the role is made (both).

| Case | new | old |
|---|---|---|
| no key, empty Bearer | 403 `{"statusCode":403,"messages":["Missing authentication token"],"error":"FORBIDDEN_EXCEPTION"}` | same |
| not a key / cut off | 401 `messages:["Token invalid."]`, `error:"UNAUTHENTICATED"` | 401 `["No payload"]`, same error |
| another server's key, bad signature, unknown kid | 401 `["Token invalid."]` | same |
| signature of the wrong length: a few characters lost or added at the key's end | **400** `{"statusCode":400,"messages":["Unknown token error."],"error":"INVALID_INPUT"}`; on `/graphql` 200, `code:"BAD_USER_INPUT"` | 401 `["Token invalid."]`, as for all 12 spoiled keys tried (`t_unknown.py`) |
| ended | 401 `["Token has expired."]` | 401 **`["Token invalid."]`** |
| withdrawn | 403 `["This API Key is revoked"]`, `error:"FORBIDDEN_EXCEPTION"` | same |
| lacks a right | **403** `{"statusCode":403,"error":"Error","messages":["Entity performing the request does not have permission"],"code":"PERMISSION_DENIED"}` | the same body with **status 400** |
| sets `companyId` or links a note to a record it may not read | 400 `messages:["Relation target record is not readable by your current role"]`, `code:"RLS_VALIDATION_FAILED"` | **accepted** |

- A blank after the key is accepted. On `/graphql` and `/metadata` a key failure is **200** with `errors[0].message` (the strings above) and
  `extensions.code` `UNAUTHENTICATED` or `FORBIDDEN` (`subCode:"PERMISSION_DENIED"`) [RAN].
- `GET /client-config`, no key: `appVersion` is `v2.75.3` / `v1.17.0` [RAN]. Read checks: `GET /rest/{people,companies,notes,noteTargets}?limit=1`.
  New refuses each unread one with 403 PERMISSION_DENIED; old with 400 (noteTargets is not restricted there) [RAN].
- A wrong path answers **200 `text/html`** (the web page): `/`, `/nothing/rest/people`, `/objects/people`, `/api/rest/people`, `//rest/people` (a base
  ending in a slash). `/rest/nothing` is 400 JSON [RAN].
### Shapes
List `{"data":{"people":[…]},"totalCount":n,"pageInfo":{"startCursor","endCursor","hasNextPage","hasPreviousPage"}}`, one `{"data":{"person":{…}}}`,
POST 201 `{"data":{"createPerson":{…}}}`, PATCH 200 `{"data":{"updatePerson":{…}}}`; `companies`, `notes`, `noteTargets` alike. `depth=0` is what no
`depth` gives. **Never send `depth=1`:** on old a narrow key then gets PERMISSION_DENIED [RAN].
- Person: `id, createdAt, updatedAt, deletedAt, name{firstName,lastName}, emails{primaryEmail,additionalEmails},
  phones{primaryPhoneNumber,primaryPhoneCountryCode,primaryPhoneCallingCode,additionalPhones}, jobTitle, linkedinLink, companyId, position, createdBy,
  updatedBy, searchVector, avatarUrl` + custom fields at top level. New adds `emails.categories`, `phones.primaryPhoneCategory`, `avatarFile`; old
  adds `city`, `xLink`. Empty is `""`.
- Note: `id, …, title, bodyV2`; bodyV2 is `{blocknote,markdown,tiptap,files}` new, `{blocknote,markdown}` old.
- NoteTarget: new has `noteId, targetPersonId, targetCompanyId, targetOpportunityId`; old answers **only `noteId`** (filtering by `targetPersonId`
  still works) [RAN].
### People
- Find: `GET /rest/people?filter=emails.primaryEmail[eq]:"<address>"`, percent-encoded (a bare `+` finds nothing). Stored in small letters, **the
  filter is not lowercased**. Deleted ones are left out; `,deletedAt[is]:NOT_NULL` finds only them. By id: deleted or unknown is 404 `["Record not
  found"]` [RAN].
- **`[ilike]` finds an address too** (both): each of `" ' ( ) [ ] , % _ \ :` replaced by `_` found every stored one (`a)b`, `a%b`, `a_b`, also
  `ada+x`), whatever the capitals, no part matches, deleted left out; `,deletedAt[is]:NOT_NULL` then finds only deleted. It finds lookalikes (`aXb`):
  compare the whole address [RAN, `t_ilike.py`].
- Create with `id` (any non-nil UUID, v5 too; nil: 400 `INVALID_QUERY_INPUT`). PATCH writes only what is sent, also inside `name` and `emails`
  (`additionalEmails` stays). `phones.primaryPhoneNumber:"+31 6…"` is split into number, calling code, country [RAN].
- Exists already: 400 `error:"BadRequestException"`, message new `A duplicate entry was detected: unique constraint person.person_pkey was violated`
  (address: `person.IDX_UNIQUE_<hash>`), old only `A duplicate entry was detected`. Same for id, address, a custom unique field, and PATCH to a taken
  address. Empty addresses never collide [RAN].
- Same moment: 4 creates of one new address, 5 rounds: always one 201, three "duplicate", one person (both). Same id alike [RAN].
- An address that is somebody's **additional** one: not found by primaryEmail; create gives a second person [RAN].
- No address, `""` or null: a new person each time; `{}` alone gives an empty person, 201 [RAN]. `POST ?upsert=true` on a live address: 201
  `createPerson`, every field sent overwrites [RAN].
### A deleted person
| Given a soft-deleted person | new | old |
|---|---|---|
| create, same address | **201, a new person** | 400 duplicate |
| create, same id | 400 duplicate | 400 duplicate |
| `?upsert=true` with `emails.primaryEmail` alone | a **new empty** person | **the old one is restored**, names and fields as they were |
| the same with a `name` | new person | restored, and **the name is overwritten** |
| the same with a new `id` + the address | new person with that id | restored under its **old** id |
| `?upsert=true` with the old `id` | restored | restored |
| PATCH by id | 200, writes to it, stays deleted | same |
| note link to it | 201 | 201 |

[RAN]. Restoring by upsert needs only Edit. `restorePerson` and delete need the delete right. Note links of a deleted person stay. There is no REST
restore.
### Companies
- Name match, seen on both: `name[eq]` is exact, case and blanks included; `name[ilike]` without `%` ignores case (also Ü/ü, not ß/ss). Names are
  **stored with their blanks**. A raw `%` or `_` is a wildcard (`"%"` finds all); `\` escapes, and a trailing one is a 500 [RAN].
- **Quoting is not enough.** A value is `"…"` with no escaping inside [CODE]. `x", y` fails in double quotes on both; `",' both, (` fails in either
  quoting; on **old** a `)` or `(` unpaired fails even quoted ("`'filter' invalid. 1 open bracket is missing in the query"); a line break fails always
  [RAN].
- **What worked for every name on both:** `ilike` with each of `" ' ( ) [ ] , % _ \ :` replaced by `_`, then compare ourselves. For blanks at the
  ends: `or(name[ilike]:"P",name[ilike]:"P %",name[ilike]:" %P%")` [RAN].
- Order: `order_by=createdAt[AscNullsFirst]` (the default is not by age). `limit` default 60, more than 200 gives 200. Next page
  `starting_after=<endCursor>`; **old repeats the row at the boundary** [RAN].
- Create `{"id","name"}`; same names allowed. Same id, also of a deleted company: 400 duplicate. Domain is unique; new stores `example.com`, old
  stores the URL as sent [RAN].
- Link: PATCH person `{"companyId"}`, repeatable. Unknown id: new 400 `…violates foreign key constraint…`, old 500 `["Data validation error."]`. **A
  deleted company's id is accepted (200)**, and a person keeps `companyId` after their company is deleted (read with depth=1: no company, new) [RAN].
### Notes and links
- `POST /rest/notes {"id","title","bodyV2"}`; `POST /rest/noteTargets {"id","noteId","targetPersonId"}`; `personId` is 400 `Object noteTarget doesn't
  have any "personId" field.` [RAN].
- Twice, after a colleague's change, or after a soft delete: 400 duplicate, the colleague's text stays. After **destroy**: 201, it comes back.
  `?upsert=true` overwrites the change and is not to be used [RAN].
- Same (note, person), new link id: new 400 duplicate; **old 201, a second link** (4 at once: 4 links). Same link id: duplicate on both [RAN].
- Link to a missing note or person: new 400 foreign key, old 500 `Data validation error.` [RAN].
- Deleting a note removes its links. Linking a deleted note again: 201 (same link id: duplicate) [RAN].
- **Text as typed:** send `bodyV2.blocknote`, a JSON **string**: `[{"type":"paragraph","content":[{"type":"text","text":"<line>","styles":{}}]}]`, one
  paragraph per line (`id`, `props:{}`, `children:[]` are also taken; an empty line has `content:[]`). Stored exactly on both (new also makes `tiptap`
  from it) and **shown exactly as typed, no links** (seen in both UIs) [RAN].
- **`bodyV2.markdown` does not keep it:** links, bare URLs and addresses become links, `#` a heading, `-` a list; old also joins single line breaks,
  trims, and drops HTML tags (and whole lines of them). Backslash escapes leave garbage. `tiptap` is refused by old [RAN]. Nested
  `{"targetPersonId","note":{"create":…}}` works on new; **old answers 201 with `noteId:null`** [RAN].
### Values refused (POST and custom fields), message = `messages[0]`
| Value | new | old |
|---|---|---|
| phone `call me`, `06 12345678`, `0031…`, `(555) 123-4567` | 400 `INVALID_PHONE_NUMBER` "Provided phone number is invalid call me" (**no field named**) | same |
| `+1 (415) 555-2671 ext. 5`, `+31612345678 or call` | refused | **accepted, the rest dropped** |
| address `call me`, `a b@x.com`, `a@@x.com`, `a@x.com, b@x.com`, blanks around | 400 `Invalid string value 'call me' for email field "emails.primaryEmail"` | **all accepted and stored** |
| `a@b`, `a@example.com.`, `é@x.com` | accepted | accepted |
| link `call me` | 400 `INVALID_URL` "The URL of the link is not valid" (no field) | same |
| zero character anywhere, also in a filter | **500** `["Data validation error."]` | same |
| 1.09 MB of distinct words in jobTitle or note | 500 the same (0.69 MB passes) | same |
| direction signs, control signs, non-characters, emoji | stored as sent (address: refused) | stored (also in addresses) |
| 64 KB text; one 1 MB word; 100 KB name | accepted | accepted |

Two bad values: only the first is answered. A lone surrogate becomes U+FFFD.
### Fields
- **Use GraphQL `POST /metadata`** on both: `{objects(paging:{first:200}){edges{node{id nameSingular applicationId fieldsList{id name label type
  isActive isSystem isNullable isUnique options applicationId}}}}}`; any key, no rights [RAN]. **Not `fields(paging:…)` on old:** it cuts silently (11
  of 37 fields, `hasNextPage:false`).
- REST `GET /rest/metadata/objects`: new 200 `{"data":[…],"pageInfo","totalCount"}` for any key; old `{"data":{"objects":[…]}}`, **needs the
  DATA_MODEL flag (a narrow key: 500, empty body)**, refuses `?limit`, and calls the server's own `SERVER_URL` [RAN, CODE].
- Own field: its `applicationId` differs from the object's (both). `isCustom` exists on old only [RAN].
- Person: `name` FULL_NAME, `emails` EMAILS, `phones` PHONES, `jobTitle` TEXT, `linkedinLink` LINKS; old also `city` TEXT.
  `options:[{value,label,…}]`.
- Writing: unknown or deleted field 400 `Object person doesn't have any "x" field.`; **a deactivated field is accepted (201)** and stays in the list
  with `isActive:false`. Wrong type: 400 naming the field (`Invalid string value 5 for text field "x"`, `Invalid value "Hot" for field "x". Valid
  values are: …`; old quotes it `'Hot'`). A custom EMAILS field takes `call me` on old [RAN].
### Too fast
- 100 calls, then refused; **one bucket for the workspace**, all keys, refilled 100 per 60 s; refused calls cost nothing (new: a refused POST stored
  nothing) [RAN, CODE defaults 100/1 s and 100/60 s].
- new: 429 `{"statusCode":429,"error":"RATE_LIMITED","messages":["Rate limit exceeded for apiKey: 100 requests per 60s."],"retryAfterSeconds":1,…}`,
  headers `Retry-After: 1`, `X-RateLimit-Limit: 100`, `-Remaining: 0`, `-Reset` (epoch s). `/graphql`: 200, `extensions.code:"RATE_LIMITED"`,
  `retryAfterMs`.
- old: 429 `{"statusCode":429,"error":"HttpException","messages":["Limit reached (100 tokens per 60000 ms)"]}`, no headers. `/graphql` is not counted.
  The field list is not counted (new tried on REST metadata, old on `/metadata`) [RAN].
## 2. Expected values for tests
| Given | Expect | Source |
|---|---|---|
| `code:"PERMISSION_DENIED"` with 403 or 400, or `RLS_VALIDATION_FAILED` | a missing right, not lost | keys table |
| 401 with any of the three messages; 403 `This API Key is revoked`; 400 `Unknown token error.` | the key is wrong or lost, not a refused value | keys table |
| 403 `Missing authentication token` | we sent no key | keys table |
| 500 `Data validation error.` | a refused value: never retried for ever | values |
| zero character in any text | removed before sending | values |
| 429, `Retry-After: 1` / none | not before 1 s / our own wait | too fast |
| 200 HTML | "Twenty did not answer" | connecting |
| `Ada@Example.com` | searched as `ada@example.com` | people |
| `a)b@example.com` or `Acme)` on old | pattern search finds it; `[eq]` is 400 | companies |
| company `%` | no other company linked | companies |
| duplicate on note or link with our id | done | notes |
| cut after person, company, company link, note, note link, then retried (ids v5 of the message) | one of each, linked; **RAN on both, all five** | `t_cut.py` |
| a field with `isActive:false` mapped | treated as gone | fields |
## 3. Gotchas
- "Duplicate" does not mean alive: a retried company or note of ours may be deleted, and linking a deleted company succeeds. After a duplicate, `GET`
  it by id (404 = deleted) and link nothing.
- A person with our message id, deleted before the retry: create says duplicate, the address finds nobody, on new an upsert by address makes an empty
  second record, and a note still links to the deleted id.
- A name made only of replaced signs matches every company of that length or more: bound the pages. Strip line breaks from filter values. New
  workspaces come with sample records.
## 4. Differences
Research (`planning/research/phase-4-twenty.md`) lines that are **wrong**:

| Line | It said | Ran |
|---|---|---|
| 42-47, 207 | rights include Create, separate since 2.57 | no such right |
| 48, 65 | listing fields by REST needs no right; `?limit=1` answers | old: needs DATA_MODEL, 500; `limit` is 400 |
| 107 (U13) | blanks around an address are kept | new refuses (400); old keeps |
| 121 | `"Acme (EU)"` works quoted | yes, but an unpaired bracket fails quoted on old |
| 163 | ended: "Token has expired." | old: "Token invalid." |
| 166, 222 (E3) | a missing right is 403 | old: 400; also RLS_VALIDATION_FAILED on new |
| 175 | GraphQL is limited on old too | old does not count it |
| 176 | 413 expected for a large body | 11 MB: new 201, old 500 |
| 211 | markdown is the same request throughout | accepted, but changes the text, more on old |
| 223 (E4) | `Retry-After: 30` | it was 1 |

Also not in it: line 78 (nested note) is broken on old; line 97 (U3) holds only with no `name` sent.

For the Cases and the design (the owner's or lead's to decide):
- **E23 / ACT-AC18:** "signs made harmless" cannot be done in markdown; send blocknote and nothing needs to be changed but the zero character.
  Direction signs **can** be stored: keep them, or strip them as our own choice.
- **E15-E16, ACT-AC18:** tell outcomes by `code` and message, not by status.
- **ACT-AC15:** the page must name Note Targets (under Advanced objects) for current Twenty. An old ended key reads as unknown.
- **§3 Fields:** through `/metadata`, not REST.
- **ACT-AC18 "a bad address":** old takes any string, so we judge the address ourselves before sending. Phones: old cuts text silently, so the note
  must carry what was typed.
- **E22:** search with the pattern, not quoting; and decide what a person whose company was deleted has (they still carry `companyId`; "theirs stays"
  leaves them with none shown).
- **E20 / E18:** "put back by the address alone" is for old only; send nothing but `emails.primaryEmail`.
- **ACT-AC18, note links:** old allows a second link, so the link needs our own id.
- **E63:** "removed" must include deactivated, read from the field list, since Twenty takes the write.
## 5. Not read or not verified
- [⚠] Not run: Twenty Cloud; versions between 1.17.0 and 2.75.3 (so where each change came is unknown), 1.17.x patches, older than 1.17; a server
  behind a proxy; Twenty down; a body over 11 MB.
- [⚠] Two upserts at once; `company.connect` / `company.create`; an upsert with one person's id and another's address (U7); emails without
  `primaryEmail` (U11). The recipe above needs none.
- [⚠] What Note Targets gets in a role made in the UI with All objects set to none: make one and try a link. The UI was seen for two notes per version
  and the new role page; editing a note there may add links.
- Rate limits were raised (`API_RATE_LIMITING_*`) after the limit trials. Old's server ran with a `SERVER_URL` it could reach itself for the REST
  metadata trials.
