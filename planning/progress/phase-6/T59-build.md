# T59 build note: Go 1.25.14 to 1.27.5

No library changed (`go mod tidy -diff` is empty under 1.27.5).

## Red on the new line, all in tests (to be changed by whoever changes tests)

1. `hosted_paid_beside_test.go:238` - `%q` on `made.Outcome` (`pay.Outcome`, an int without `String`).
   1.27's vet refuses it, and `go test` and `make lint` vet first: the root package does not run at all.
   It should say `%v`; the check itself is unchanged.
2. `internal/fields/joined_test.go`, `internal/pay/standing_test.go` - 1.27's gofmt aligns them otherwise
   (`make fmt-check`). Running it over the two files is all.
3. `install_paid_test.go` `noneAnswer`, behind `TestAnInstallIsTheSameWithTheSettingsOfStripe` and
   `TestSlow_AnInstallLivesThroughTheTurnOfAMonth`. See below.

A comment in `sent_in_parts_test.go` (`lineBreaksInNames`) is stale: 1.27's writer escapes these itself.

## The CONNECT request

The two tests send `CONNECT /admin/plan/any` through an `httputil.ReverseProxy` of their own
(`signedInAt`). On 1.27 that proxy refuses every CONNECT itself and answers 405, so the program is never
asked. On 1.25.14 it sent `CONNECT //example.com/admin/plan/any` with `Host: https:`, so the program was
asked about another address than the test names: the CONNECT line proved nothing then either.

Asked directly, the program answers the same on both lines: `/admin/plan/any` as `/admin/never`, both 404,
signed in or not. The one difference is that 1.27 closes the connection after any answer to a CONNECT
(and on 2xx sends no length). Browsers and forms don't send CONNECT: nobody notices.

The test should send its CONNECT lines straight to the program, on a connection of their own with the
request line `CONNECT <path> HTTP/1.1`, and compare them with `CONNECT /admin/never` as now. No GODEBUG
is needed, and none exists for this.

## What 1.26 and 1.27 changed, and whether this program meets it

Sources: https://go.dev/doc/go1.26, https://go.dev/doc/go1.27, https://go.dev/doc/devel/release, and a
diff of the two toolchains' standard library for what the notes leave out. Behaviour marked "tried" was
run on both.

| Change | Do we meet it | What anyone notices | Done |
|---|---|---|---|
| `net/url`: more than one colon in the host of an `http(s)` URL is refused (`http://::1/`, `a:1:2`) (tried) | Yes: redirect, webhook, freebie, Twenty, OAuth redirect and base addresses are parsed | Such an address is now refused when saved or called. A browser never took one. One that was saved before as a redirect leads to our own page of thanks, and the message is kept (`stored_address_test.go`). IPv6 in brackets is as before | Kept |
| `net/http` server: an absolute request line with such a host answers 400 (tried) | Only by a hand-made request | Nothing | - |
| `net/http` server: more than 500 header values answer 431 (tried) | Every request | No browser or proxy comes near | Kept |
| `net/http` server: closes after a CONNECT (tried) | Only by a hand-made request | Nothing | See above |
| `ServeMux` redirects 307 instead of 301 | No `ServeMux`; the router is chi | Nothing | - |
| `FileServer`: `%2f` in the path is 404 (tried); more than 200 ranges are ignored | `/static/`, a freebie download | Nothing; our pages write no `%2f` | - |
| HTTP client: a redirect that turns into GET no longer carries `Content-Type` and the like | A plain-JSON webhook answered 302 or 303 is followed | The second, bodiless request has no `Content-Type` | Kept |
| HTTP client: closing an unread answer reads up to 256 KB for 50 ms first | Calls to typed addresses | Nothing; deadlines hold | - |
| `mime/multipart` `FormName`/`FileName`: `name*=`, `name*0=`, `filename*0=` are not read any more; differing doubles of other parameters are accepted (tried) | A visitor's post: no, its parts are read by `disposition` with `mime.ParseMediaType`, unchanged. Admin uploads use them | Nothing: browsers send neither | - |
| `Request.ParseForm`/`MultipartReader`: a `boundary*0=` is not read; differing doubles of other parameters are accepted (tried) | As above; visitors' boundary comes from `mime.ParseMediaType` | Nothing | - |
| `net/mail`: `a@[::1]` without `IPv6:` is refused, `a@[IPv6:...]` accepted (tried) | Fields of kind Email, waitlist sign-up, the screen | An address nobody types; it is refused and the visitor is told so | Kept |
| `encoding/json` runs on v2: same results, other error texts; invalid UTF-8 is written as the character U+FFFD instead of `\ufffd` (tried) | Messages are stored as JSON | The same text read back. Our answers name no parser error | - |
| `html/template`: JavaScript contexts | No value is put into a script | Nothing | - |
| `net/textproto`, `mime.ParseMediaType`, `archive/zip`, `time` | Read and written | Nothing found. Zip bytes may differ (compress/flate) | - |
| Unicode 15 to 17 | Names, tags, redaction | Newly assigned characters count as letters | - |
| crypto: `rand` arguments ignored; more post-quantum groups in TLS | We pass `crypto/rand`; outgoing TLS | A larger first TLS message to mail and webhook hosts | - |
| runtime: the Green Tea collector, randomized heap base | Everything | See the numbers | - |

### GODEBUG defaults that change with `go 1.27.5` in go.mod

`urlstrictcolons` (above), `httpservecontentmaxranges` (above), `tlssecpmlkem` (above),
`cryptocustomrand` (above), `tracebacklabels` (we set no labels), `x509sslcertoverrideplatform`
(Windows and macOS only). Removed for good: `asynctimerchan`, `tlsunsafeekm`, `tlsrsakex`, `tls3des`,
`tls10server`, `x509keypairleaf`. Their defaults were already the new ones under 1.25; only an owner who
set one in the container's environment would notice, and it is now ignored. None is set here.

## Go issues 82026 and 83201

Both open on 2026-12-30: https://go.dev/issue/82026 (milestone Go1.28), https://go.dev/issue/83201
(Go1.29). Not fixed in 1.27.5. 82026's reporter reproduces it on 1.24.0 to 1.27.0 and a later comment on
1.23 too, so this move changes nothing about it.

Searched by type (go/types over every package built, tests and dependencies included, on darwin/arm64
and linux/amd64 and arm64): an array held by a function itself, two elements or more, elements with
pointers, indexed by no constant or ranged with a value.

- Product code: one place, `internal/steps/told.go:65`, `return of[stands]`. No call between taking the
  address and reading: not the shape.
- Test code: a number of small `[2]` and `[3]` arrays. They don't ship, and ran alike on 1.25.14.
- Third-party modules: none.
- The standard library has some (`math/big`, `bigmod`, `nistec`, `reflect`, `runtime`, ...). That is Go's.

The scan's fixture trips on each form and not on a slice, a pointer to an array or an array of ints.

## Memory and speed, 1.25.14 beside 1.27.5

One Mac (16 cores), busy all along; old and new by turns. Only the two columns compare.

**An install** (the built program; 6,000 form posts, 6,000 JSON posts, 1,500 posts with a 2 MB file,
1,500 pages, 16 at once; 5 runs each, medians): within 2% in everything.

| | 1.25.14 | 1.27.5 |
|---|---|---|
| form / JSON / file / page runs, s | 1.33 / 1.52 / 0.68 / 0.52 | 1.33 / 1.51 / 0.68 / 0.52 |
| CPU, s | 15.46 | 15.44 |
| memory idle / peak, MB | 61 / 138 | 62 / 140 |

**The hosted service** (`TestSlow_ThreeThousandOrganizationsAreAskedAtOnce`, 3 runs each):

| | macOS 1.25.14 | macOS 1.27.5 | Linux 1.25.14 | Linux 1.27.5 |
|---|---|---|---|---|
| mean wait of 10,000 random requests, ms | 738, 743, 778 | 900, 930, 956 | 936, 992, 904 | 1022, 951, 992 |
| the whole test, s | 67, 68, 70 | 79, 80, 82 | 93, 88, 83 | 99, 82, 88 |
| memory with 500 / 1,000 databases, MB | 452-455 / 732-745 | 449-460 / 741-754 | 435-440 / 660-671 | 436-440 / 660-668 |

**On macOS the new line is over the bar of a tenth** under the crowd: the mean wait is about 25% longer
(medians 743 and 930). It is the program and not the test that asks it: with the two crossed, the program's
toolchain decides. Building it with `nogreenteagc`, `nosizespecializedmalloc` or `nojsonv2` brings none of
it back (one run each). The cause is not found. **On Linux, where it runs, it is within the bar** (mean
wait +6%, the whole test the same). Linux is a container on the same Mac.

The test's own bar of 800 MB after the mail server comes back is passed by a few MB now and then on this
Mac, on both lines (801, 805 on the new, 803 on the old).

## The base image: alpine 3.19 to 3.24

3.19 gets no fixes since 2025-11-01; 3.24 does until 2028-06-01 (https://alpinelinux.org/releases/).
The crowd's slower wait above is the Mac's alone, and its cause is not found; on Linux, which the image
runs on, it is within the bar.

Compared and tried (image of 1.3.0 built from its tag, beside the image of this branch):

- As before: the user (root), `/bin/sh` (busybox's, 1.36 to 1.37), no bash, the same list of busybox
  commands, `wget` for the health check, `/etc/ssl/certs/ca-certificates.crt`, `tzdata` (newer).
- New: `apk` is version 3. It only matters to somebody who builds on top of this image.
- Healthy on a new folder's settings; `TZ` moves the clock of `date` and of the log; an https request
  gets out; `./formward` and `./dsforms` both run.
- An install made by the 1.3.0 image from `testdata/upgrade` (its database and settings), then started
  with the new image on the same folder: healthy, each account signs in, each form's page opens, an old
  form address takes a post, a scheduled `docker exec ... sh -c 'umask 077 && ./dsforms backup create'`
  writes its copy, and every row of every old table is there unchanged.
