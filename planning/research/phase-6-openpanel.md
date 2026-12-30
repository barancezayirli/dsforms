# OpenPanel 2.3.0, tried for real (LCH-R6)

Marks: [RAN] measured here, [DOC] official docs, [CODE] read in the source at tag `v2.3.0` (commit `cd24bb83`), [⚠] not verified.

## 0. What ran

- The release's `self-hosting/docker-compose.template.yml`, written out by hand (its `setup` installs software; not run): API, worker, dashboard 2.3.0, ClickHouse 25.10.2.65, Postgres 14, Redis 7.2.5, Caddy 2. Images pinned by digest: api `sha256:cee4855c…`, worker `sha256:b22e247f…`, dashboard `sha256:b773cf86…`. [RAN]
- arm64, Docker, on a busy machine (other containers running). Memory limits summing to 6 GB. The OpenPanel containers were on an internal network with no way out; `DISABLE_PING=1`. [RAN]
- One test project of type "backend", no allowed domains, one write, one read, one root client. Made-up accounts and public test addresses.
- "Hours later" was made with `SESSION_TIMEOUT_MS=60000` (default 30 min); "next day" by rotating the salt in Postgres the way the nightly job does. A real day was not waited. [RAN]
- A second trial, on a fresh stack, tried the join by our own visitor number (section 1). Funnels there were asked from the dashboard's own query, `GET /api/trpc/chart.funnel`, signed in, and over MCP. [RAN]
- In the first trial funnels were asked through the MCP tool `get_funnel`, which calls the same funnel service as the reports [CODE]. The dashboard's funnel screen was not opened in a browser. [⚠]

## 1. One line from visit to paid plan: by our own visitor number

**It works, with no experimental setting.** [RAN]

Our server sends on every event `properties.__deviceId`, at most 64 characters, and no `profileId`:

- on a page view: a hash of the shortened address, the shortened browser and our own salt of the day (`sha256` as hex is 64 characters);
- at sign-up it keeps that number with the account and sends it with every later step;
- an account without a visit gets a random one.

OpenPanel then uses the number as device id and as `profile_id`. [RAN] Shortening as tried: address `a.b.c.d` to `a.b.c.0`; in the User-Agent every dotted version cut to its first number.

### The funnel `screen_view → signed_up → first_form → first_message → plan_started`, one person

| Case | Grouped by profile | Grouped by session | Mark |
|---|---|---|---|
| All steps within minutes | all 5 | all 5 | [RAN] |
| Last two steps after the session closed | **all 5** | first 3 | [RAN] |
| Last two after OpenPanel's salt was rotated twice | all 5 (its salt plays no part) | first 3 | [RAN] |
| First three 29 days back, window 24 h / 720 h | first 3 / **all 5** | as the row above on real days [⚠] | [RAN] |
| First three 31 days back, window 720 h / 1000 h | first 3 / all 5 | | [RAN] |
| Date range starting after the page view | nothing | nothing | [RAN] |
| Plan sent before the first message | stops at 4: the order counts | the same | [RAN] |

So group by profile. The window is counted from the page view, not from step to step. The dashboard takes any number of hours (default 24) [CODE]; MCP at most 720 [CODE]. Days were made by moving rows back in ClickHouse; no real days were waited.

**Splitting the funnel breaks the line.** A breakdown by referrer, country or path stopped at the third step, because later steps carry other or empty values. Device and browser held only because the stand-in happened to match the visitor's. [RAN]

### What a request must carry

| On a later step (same number) | Result | Mark |
|---|---|---|
| The visitor's headers, or another browser and address | joined | [RAN] |
| A fixed stand-in User-Agent `Mozilla/5 (X11; Linux x86_64) Chrome/1`, or `formward (Linux)`, no address | **joined**, stored whole; no country | [RAN] |
| Go's default User-Agent, an empty one, `formward/1.0`, `Mozilla/5` | "looks like a server": the number is **thrown away**, no device, no profile. The event is stored but joins nothing | [RAN] |
| `__timestamp` 20 minutes old | the same: joins nothing | [RAN] |
| A number of 65 characters | ignored without an error; another id is used | [RAN] |

The headers are needed only for country, city, device and browser, and the User-Agent must always read as a browser or an operating system.

### Two people on one shortened address and browser, one day

They have one number, so they are one visitor until a sign-up. [RAN] Our server can see that the number already belongs to an account and give the second sign-up a random one:

| Second account | Funnel from the page view | Funnel from sign-up | Mark |
|---|---|---|---|
| random number, nothing more | 1 (the first); the second never enters | 2 | [RAN] |
| random number, and a page view sent under it just before its sign-up | 2 | 2 | [RAN] |

The second choice adds one page view that nobody made. Later visitors of that pair on that day still go under the first account's number [CODE]. A visit one day and a sign-up the next have two different numbers, unless our server also looks at yesterday's [⚠, not tried].

### An organization with members

With every step under the founder's number, the funnel counts organizations: one line, one profile. A member who visited the website first shows as one more visitor who never signed up (funnel 2 → 1); the member's sign-up adds a second `signed_up` event but no second entry. [RAN]

### What it does to the website's numbers

Each later step made after the session closed opens a new session with no page view; each account with a random number adds one visitor and one session. Page views are not touched; visitor, session and bounce numbers are. One such account: visitors 20 → 21, sessions 24 → 25, page views 20 → 20. [RAN]

### Without the number (first trial)

With `profileId` alone a server step has no session once the session closed, a funnel by profile stops at the page view, and only `EXPERIMENTAL_PROFILE_BACKFILL=1` (last 6 hours of the closing session [CODE]) made the whole chain count. Not needed with the number. [RAN]

## 2. What is stored about a person

| Item | Stored | Mark |
|---|---|---|
| Address from the header | nowhere: searched every ClickHouse table, a Postgres data dump, every Redis key and value, every container log | [RAN] |
| Address sent as `properties.__ip` | **in clear**, in `events` and three derived tables (and in Redis while queued). Never send `__ip` | [RAN] |
| Country, region, city, latitude, longitude | yes, on events, sessions, profiles. Looked up from the header address in the GeoLite2 database inside the images (file dated August 2026). The shortened address still gave a city for several test addresses | [RAN] |
| Switch to turn place off | none found | [CODE] |
| Browser, OS, device, brand, model, path, referrer, custom properties | yes | [RAN] |
| Our visitor number | as `device_id`, `profile_id` and a property `__deviceId`, with a profile row. Kept with the account on our side, it ties the visit to a person: the privacy text must say so | [RAN] |
| Profiles | one row per visitor id (device id). An account number sent only as `profileId` on `track` gets no profile row; `identify` makes one | [RAN] |
| Container logs at the default level | API and worker log whole request bodies and events (account number, properties); client address shown as `[REDACTED]` | [RAN] |

### Country without the address

- Country and city come only from the address in the request. With none, both are empty; 2.3.0 has no field to send a country. [RAN], [CODE]
- 30 test addresses, local GeoLite2: full address, country for 27 and a city for 14; last part 0: the same country in 29 of 30, a city still for 14; last two parts 0: same country in 22; only the first part: 8. So the last part is the most that can be cut. [RAN]
- Other ways, not tried: our server finds the country itself and sends it as our own property (no address sent; the country column stays empty), or sends one fixed address per country that the database places in that country. [⚠]
- If no visitor address is sent and our server reaches OpenPanel over a public address, the server's own place is stored. [CODE]

## 3. Twice, refused, overloaded, down

| Case | Answer | Stored | Mark |
|---|---|---|---|
| Same body twice from a server without `Origin` | 200, 200 | twice | [RAN] |
| Same body twice with `Origin` and client address, at once | second: 200, plain text `Duplicate event` | once per 100 ms window; 1 s later again | [RAN], window [CODE] |
| Same `id` field, idempotency headers, same `__timestamp` | 200, 200 | twice. **No id prevents it** | [RAN] |
| Bad JSON, bad body, reserved name | 400 with JSON | no | [RAN] |
| Wrong secret, no secret | 401, text | no | [RAN] |
| Accepted | 200 `{"deviceId","sessionId"}`: means queued in Redis | later | [CODE], [RAN] |
| 20,000 with 100 at once (6,800/s) | all 200, p50 9 ms, p99 121 ms | all, 47 s after the last answer | [RAN] |
| Rate limit on `/track` | none | | [CODE] |
| ClickHouse stopped | 200 at once; `/api/healthcheck` 503 | kept in Redis, stored after restart (3 of 3) | [RAN] |
| Worker stopped | 200 | stored after start | [RAN] |
| Postgres stopped, API already running | 200 (client cached); healthcheck 503 | yes (3 of 3) | [RAN] |
| Postgres stopped, API restarted | API exits and restarts in a loop, proxy answers 502 | no | [RAN] |
| Redis memory full (`noeviction`) | 500 | no | [RAN] |
| Redis stopped | 500 after 11 s, or no answer in 15 s | one of the two came in later anyway | [RAN] |
| API stopped | 502 from the proxy | no | [RAN] |
| API frozen | client times out | stored afterwards | [RAN] |

So a client timeout does not say that an event was lost; "send once, never again" is the only way not to count twice.

## 4. `profileId` from the first visit, or none

A visitor id sent as `profileId` never joins an account number (`alias` answers 400 [CODE]); the same number as `__deviceId` on every step does (section 1). [RAN]

## 5. Keeping others out

- `ALLOW_REGISTRATION` must be exactly `false`. With it, a sign-up after the first account answers 401, also with a made-up invite id. [RAN] `ALLOW_INVITATION=false` turns invites off. [CODE]
- Leave the project's allowed domains empty and never put `*`: then only the client secret gets data in. [RAN] Setting up a "website" project with no domain writes `*`. [CODE]
- Make only `POST /api/track` reachable from outside.
- Keep a read client's secret as secret as the write client's.
- A request with the secret is not filtered as a bot: filtering crawlers is our job. [CODE]

## 6. Deleting

### One person
- With the visitor number: the same SQL, with the number in the place of the account number. Tried: 9 events, 2 sessions, 1 profile, 0.95 s, nothing left. Our server must hold the number to do it. Deleting a shared number also removes the other visitors under it. [RAN], last sentence [CODE]
- No API and no screen for it was found (routes and MCP tools read; only whole projects and organizations are deleted). [CODE]
- By hand in ClickHouse, tried with `ALTER TABLE … DELETE … SETTINGS mutations_sync=2` on `events`, `sessions`, `profiles`, `cohort_events_mv`, `profile_event_summary_mv`, `profile_event_property_summary_mv`, `cohort_members`, `profile_aliases`: two accounts in 160,000 events, 0.9 s; 0 rows left, also with `apply_deleted_mask=0`; `get_profile` then says "Profile not found". [RAN]
- Page views from before the sign-up carry the device id, so select the person's `device_id`s first and delete those too. This also removes anybody who shared that device id. [RAN], [CODE]
- Left over: `dau_mv` keeps a counting state that cannot be filtered by person [RAN, error 43]; replaced table parts stay on disk for `old_parts_lifetime` = 480 s [RAN]; container logs keep the number until they rotate [RAN]; backups keep everything.
- After an update from an older version there can also be dated copies (`profiles_YYYYMMDD`, `events_…`, `sessions_…`) holding the same rows. [RAN for profiles]

### Everything older than a time
- There is no setting. [CODE] A TTL can be added by hand. [RAN]
- `events`, `sessions`, `events_bots`: `toDateTime(created_at) + INTERVAL n DAY`. `profiles`: the same on `last_seen_at`.
- The six view tables (`.inner_id.<uuid of the view>`): `created_at` or `date`; for the two `profile_event…summary_mv` use **`event_date`**. `last_event_time` is accepted and then leaves a mutation that fails for ever (`KILL MUTATION`).
- With these, rows copied 400 days back were gone, and an old row inserted later was not kept. [RAN]
- A restart of 2.3.0 (migrations run again, all "already migrated") kept every TTL. [RAN]
- **An update can drop them**: TTLs added on 2.2.1, then updated to 2.3.0: the one on `profiles` was gone (that migration builds a new table and leaves the old one as `profiles_20260504`), and the two new view tables had none. [RAN]
- **A restore drops the view tables' TTLs** (12 tables with TTL before, 6 after), and their `.inner_id` names change. [RAN]

## 7. Copying and putting back

Tried: 159,997 events, 21,925 profiles, 19,993 sessions, 29 ClickHouse and Postgres' tables. Counts after restoring into empty volumes were the same in every table, view tables included; sign-in, a new event and the funnel worked. [RAN] **Redis is not needed**: it was empty after the restore. What was still queued in Redis at copy time would be missing. Exact steps in section 10.

## 8. Memory and disk

`docker stats`, MiB, on a busy machine; not a clean baseline.

| | At rest, near empty (181 s, 15 samples) | During 100,000 events at 150/s (11 min, 4 windows) |
|---|---|---|
| API | 560 | 607–614 |
| ClickHouse | 385–407 | 388–668 |
| Worker | 180 | 186–232 |
| Dashboard | 108 | 107–110 |
| Postgres | 32 | 32–37 |
| Redis | 9 | 12–54 |
| Proxy | 11 | 19–28 |
| **Whole** | **1,286–1,315** | **1,354–1,733** |

- Load: 100,000 of 100,000 answered 200, p50 1 ms, p99 3 ms; all stored 11 s after the last send; 126,382 event rows with the session ones. CPU medians: worker 38–46 % of one core, Redis 22–29 %, API 11 %, ClickHouse 2 %. [RAN]
- Disk: ClickHouse data 26 MB at the start, 164 MB after (with its own system tables); Postgres 45 MB; Redis 22 MB; a ClickHouse backup 8.2 MB. Images unpacked about 6 GB. [RAN]
- ClickHouse takes its ceiling from the container limit (0.9 of it: 2.9 GB at a 3 GB limit), so give it a limit. [RAN]

ClickHouse settings, same data, restart, 60 s rest, three rounds of reports:

| | Release's config | Low-memory config |
|---|---|---|
| Container at rest | 405–474 | 201–210 |
| Container under reports | 533–565 | 256–314 |
| Process resident | 669–729 | 417–453 |

The low-memory files (below) had no errors in these reports or in the 6,800/s burst. Not run for days. [RAN], long run [⚠]. ClickHouse's own tuning advice: clickhouse.com/docs/operations/tips [DOC].

```xml
<!-- config.d -->
<clickhouse><mark_cache_size>268435456</mark_cache_size><index_mark_cache_size>67108864</index_mark_cache_size>
<uncompressed_cache_size>0</uncompressed_cache_size><max_server_memory_usage>1610612736</max_server_memory_usage>
<max_concurrent_queries>20</max_concurrent_queries><max_thread_pool_size>2000</max_thread_pool_size>
<background_pool_size>4</background_pool_size><background_merges_mutations_concurrency_ratio>2</background_merges_mutations_concurrency_ratio>
<background_schedule_pool_size>16</background_schedule_pool_size>
<merge_tree><number_of_free_entries_in_pool_to_execute_mutation>2</number_of_free_entries_in_pool_to_execute_mutation>
<number_of_free_entries_in_pool_to_lower_max_size_of_merge>2</number_of_free_entries_in_pool_to_lower_max_size_of_merge>
<number_of_free_entries_in_pool_to_execute_optimize_entire_partition>2</number_of_free_entries_in_pool_to_execute_optimize_entire_partition></merge_tree></clickhouse>
<!-- users.d -->
<clickhouse><profiles><default><max_threads>2</max_threads><max_block_size>8192</max_block_size>
<input_format_parallel_parsing>0</input_format_parallel_parsing><output_format_parallel_formatting>0</output_format_parallel_formatting></default></profiles></clickhouse>
```

## 9. MCP server

- `POST /api/mcp`, `Authorization: Bearer base64(clientId:clientSecret)`. A read and a root client get in; a write client gets 401. [RAN]
- 38 tools, `get_funnel` among them, and it answers for the read client. A read client sees its own project. [RAN]
- All tools read; no tool that writes or deletes, and the MCP package writes nothing to either database. [RAN list], [CODE]
- A read client is refused on the management API (401). It can call the export and insights APIs. [RAN]

## 10. Steps for a guide

### Install
1. Take the compose file from the release; pin the three OpenPanel images to `2.3.0` by digest (the template says `:2`). Keep `restart: always`, give every service a memory limit, ClickHouse its `ulimits`.
2. `.env`: `SELF_HOSTED=true`, `NODE_ENV=production`, `ALLOW_REGISTRATION=false` (exactly), `ALLOW_INVITATION=false` if nobody is invited, `DISABLE_PING=1`, a random `COOKIE_SECRET`, a real Postgres password, the two URLs.
3. Start, make the first account at once (the first is always allowed), make the project as **backend**, check that its allowed domains are empty.
4. Keep the dashboard off the open internet where possible; our server only needs `POST /api/track`.
5. Make a write client for the service, a read client for agents.

### Sending
- Always the secret; on every event `properties.__deviceId` (64 characters at most), no `profileId`, a User-Agent that reads as a browser (the visitor's shortened one on a visit and at sign-up, a fixed stand-in later), `openpanel-client-ip` shortened and only where a country is wanted; never `__ip`, never `__timestamp`; a timeout of a few seconds, no retry; any answer but 200 is a loss to count, and a 200 body may be plain text.

### The funnel
- Group by profile; set the window in hours from the visit to the latest plan wanted (720 = 30 days); a date range that holds the visit; over MCP give an end date one day ahead; no breakdown.

### Copy (ClickHouse needs a config file with `<backups><allowed_path>/backups/</allowed_path></backups>` and a mounted `/backups`, writable by the ClickHouse user)
```
docker compose exec -T op-db pg_dump -U postgres -Fc postgres > postgres.dump
docker compose exec -T op-ch clickhouse-client -q "BACKUP DATABASE openpanel TO File('/backups/clickhouse.zip')"
```
Keep `.env` and the config files with them. A ClickHouse backup will not overwrite an existing file: use a new name each time [⚠, not tried].

### Put back into an empty stack
```
docker compose up -d --wait op-db op-ch op-kv
docker compose exec -T op-db pg_restore -U postgres -d postgres --exit-on-error < postgres.dump
docker compose exec -T op-ch clickhouse-client -q "RESTORE DATABASE openpanel FROM File('/backups/clickhouse.zip')"
docker compose up -d
```
Then add the view tables' TTLs again (below).

### Delete after a time (run after install, after every restore and every update; then check)
```
ALTER TABLE events      MODIFY TTL toDateTime(created_at)   + INTERVAL 395 DAY;
ALTER TABLE sessions    MODIFY TTL toDateTime(created_at)   + INTERVAL 395 DAY;
ALTER TABLE events_bots MODIFY TTL toDateTime(created_at)   + INTERVAL 395 DAY;
ALTER TABLE profiles    MODIFY TTL toDateTime(last_seen_at) + INTERVAL 395 DAY;
-- view tables, names from:
SELECT name, concat('.inner_id.', toString(uuid)) FROM system.tables WHERE database='openpanel' AND engine='MaterializedView';
ALTER TABLE `.inner_id.<…>` MODIFY TTL <event_date | created_at | date> + INTERVAL 395 DAY;   -- toDateTime() around created_at
-- check
SELECT name, create_table_query LIKE '%TTL%' FROM system.tables WHERE database='openpanel';
SELECT table, latest_fail_reason FROM system.mutations WHERE NOT is_done;
```
395 days is the number used in the test, not a proposal. After an update also drop or clear the dated copy tables.

### Delete one person
Take the account's visitor number from our database (it is the `device_id` and the `profile_id`); `ALTER TABLE … DELETE WHERE project_id=… AND (profile_id IN (…) OR device_id IN (…))` on the eight tables of section 6 (`profiles` by `id`); check for 0. The tested script is kept with the test (`delete_person.py`).

## 11. E14 to E18 and LCH-AC6

| | Holds? | |
|---|---|---|
| E14 visit from our server, shortened address and browser | **Yes, with two changes** | the visit must also carry our number [RAN]. "Two visitors of one day are still two" fails for an identical shortened pair [RAN], how often is unknown [⚠]. Country and city are kept |
| E15 steps with the number and plan | **Holds if "the number" is our visitor number** | one per account, and the founder's for an organization, on every step, with a browser-like User-Agent [RAN]. OpenPanel then holds no account number |
| E16 nobody waits, sent once | **Yes** | a second send counts twice [RAN]; a timeout or 500 may or may not have been stored |
| E17 do not track, opt-out, crawlers | **Holds only in our code** | crawlers are not filtered for requests with the secret [CODE]; `DNT`/`Sec-GPC` not tried [⚠] |
| E18 usage data of an install | **Not tested** | sent straight from an install, the install's country and city would be stored [CODE, by analogy] |
| LCH-AC6 one way from visit to paid | **Yes**, on a default install | grouped by profile, window long enough, no breakdown [RAN] |

## Not verified
- Real days between steps (rows were moved back in time), and real traffic.
- The dashboard's screens in a browser; its funnel query was run over its API.
- The low-memory settings and memory over weeks.
- IPv6 visitors and how "last part" is cut for them.
- An update to a later version than 2.3.0 (none public).
