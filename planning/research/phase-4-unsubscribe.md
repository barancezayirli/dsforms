# Phase 4: what an unsubscribe in one click must do (F57)

Scope: waitlist emails (F57) and the screens `planning/design/batch-5/public.unsubscribe.*` and
`waitlist.people.unsub`. Date 2026-12-25. Facts only; the decisions are the owner's.

## Source key
- [DOC] RFC 2369, RFC 8058, RFC 6376 (rfc-editor.org); Google "Email sender guidelines" (support.google.com/a/answer/81126) and its FAQ
  (support.google.com/a/answer/14229414); Yahoo Sender Hub best practices and FAQs (senders.yahooinc.com). Read 2026-12-25.
- [CODE] this repository.
- [RAN] a scratch program on go1.25.4/1.27.4 (`httptest`, not kept in the repository).
- [⚠] not verified.

## The headers

| Rule | Detail | Mark |
|---|---|---|
| Exactly one of each | `List-Unsubscribe: <https://...>` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click` | [DOC] RFC 8058 §3.1, §5 |
| `List-Unsubscribe` | MUST contain one HTTPS URI; MAY also contain others such as `mailto:` | [DOC] 8058 §3.1 |
| Syntax | URLs in `<>`, comma separated, in order of preference left to right; whitespace inside the brackets is ignored | [DOC] RFC 2369 §2 |
| Once only | No more than one of each list field in a message | [DOC] 2369 §3 |
| URL content | MUST identify the recipient and the list by itself; SHOULD carry an opaque or hard-to-forge part that the server SHOULD verify | [DOC] 8058 §3.1, §6 |
| DKIM | The message MUST have a valid DKIM signature and both headers MUST be in its `h=`; otherwise receivers SHOULD NOT offer one-click | [DOC] 8058 §4 |
| `h=` and injection | `List-*` are among the fields recommended for signing; naming a field one extra time in `h=` stops a second copy being added later | [DOC] RFC 6376 §5.4.1, §5.4.2, §8.15 |

## The POST and the GET

| Input | Result required | Why | Mark |
|---|---|---|---|
| `POST` to the URI, body `List-Unsubscribe=One-Click`, `multipart/form-data` (SHOULD) or `application/x-www-form-urlencoded` (MAY) | unsubscribed, no question asked | the receiver has no user at our page | [DOC] 8058 §3.2 |
| The POST carries no cookies, no HTTP auth, no context | must work with none | | [DOC] 8058 §3.1, §6 |
| Our answer | MUST NOT be a redirect | redirected POSTs are unreliable | [DOC] 8058 §3.1 |
| `GET` of the same URI (scanner, or a person) | must not unsubscribe; show the "Leave this list?" page | anti-spam software fetches header URLs without the user; a GET is the manual path with a confirmation step | [DOC] 8058 §1 |
| Go reads both body encodings | `r.PostFormValue("List-Unsubscribe")` gives `One-Click` for both; empty for a POST without body or a GET with the value in the query | | [RAN] |
| Go's `http.CrossOriginProtection` on a POST with no `Origin`/`Sec-Fetch-Site` | allowed | | [RAN] |
| Token in the URL and a body field | the URL's query is still readable on such a POST | | [RAN] |

The drawn page "Leave this list?" with a button is the GET; the button needs its own POST, which has no `One-Click` body unless the form sends it. [⚠] consequence, not a rule.

## What Gmail and Yahoo ask, and of whom

| | Gmail | Yahoo | Mark |
|---|---|---|---|
| All senders | SPF or DKIM; PTR/forward DNS; TLS; spam rate below 0.3 %; RFC 5322 | SPF or DKIM; spam below 0.3 %; forward and reverse DNS; RFC 5321/5322 | [DOC] |
| Who is "bulk" | "close to 5,000 messages or more to personal Gmail accounts within a 24-hour period", counted by **primary domain** (subdomains add up); once bulk, permanently | "a significant volume of mail. We will not specify a volume threshold"; judged by DKIM or From domain | [DOC] both FAQs |
| Bulk senders also | SPF **and** DKIM, DMARC (p=none suffices), From aligned with one of them; one-click for marketing and subscribed messages **and** a visible link in the body | SPF and DKIM, DMARC p=none that passes, alignment; list-unsubscribe header ("Post (RFC 8058) method is highly recommended", `mailto:` acceptable); visible body link | [DOC] |
| Transactional | exempt; Google's examples: password resets, reservation confirmations, **form submission confirmations** | exempt (order confirmations, password resets) | [DOC] |
| Honour within | 48 hours (FAQ: "we recommend"; its enforcement table lists "not honored within 48 hours" as losing delivery support) | 2 days | [DOC] |
| Body link | need not be one-click; may go to a preference page. A `mailto:` or body link alone does not meet Gmail's rule | a body link alone does not meet the rule | [DOC] |
| Spam rate detail | keep below 0.1 %, never reach 0.3 % | 0.3 % | [DOC] |
| Enforcement | since November 2025, temporary and permanent rejections for non-compliant traffic | since 2024 | [DOC] Google FAQ; Yahoo |
| Consent | "Confirm each recipient's email address before subscribing them" (guideline) | opt-in confirmation recommended | [DOC] |

On a hosted service the sending domain is shared, so every organization's volume and spam reports count together toward one domain's 5,000 and 0.3 %. The first half is Google's counting rule [DOC]; that reports of one customer harm the others is a consequence [⚠].

## "The same list"

| Question | Answer | Mark |
|---|---|---|
| What must one click remove | RFC 8058: "the list from which the recipient is to be removed", identified by the URI | [DOC] §3.1 |
| Must it remove from all lists of the sender | No: Google says the recipient "can be removed only from the mailing list associated with the message"; a preference page may offer more | [DOC] FAQ |
| Who defines a list | Neither bulk rule defines it; the sender's URI does | [⚠] absence, from the pages read |
| The screen | "You get no more emails about **Workshop places** from Boxworks": one waitlist | design |

## Is the confirmation to a new sign-up covered?

| Fact | Mark |
|---|---|
| RFC 8058 and 2369 do not require the headers on any particular message; 2369 says list fields SHOULD be on all list messages, and on others "where the message clearly applies to one distinct list" | [DOC] 2369 §3 |
| Gmail and Yahoo require one-click for marketing/promotional (Gmail also "subscribed") messages, not transactional; Google names "form submission confirmations" as transactional | [DOC] |
| Both say recipients, not the provider, decide what is promotional ("Message recipients, not Google, determine the nature") | [DOC] Google FAQ |
| Our confirmation's words are the owner's free text (subject and body per waitlist), so it can be promotional | [CODE] `internal/letter`, `handler/owed.go` `Confirm` |
| The drawn confirmation email already has "Leave the list" in its foot | design `email.waitlist.confirm` |

## The token

| Requirement or fact | Mark |
|---|---|
| Identifies recipient and list by itself; hard to forge; verified server side | [DOC] 8058 §3.1, §6 |
| May contain the address, but "opaque identifier or another hard-to-forge component in addition to, or instead of" it | [DOC] 8058 §3.1 |
| Anyone holding the message can unsubscribe the person (accepted by the RFC) | [DOC] 8058 §6 |
| The sign-up's id is a UUIDv4, but the service **writes it to the log** where addresses are hidden (`"sign-up " + id`), so as a token it would be readable there | [CODE] `handler/waitlist_submit.go` `sendConfirmation` |
| The URL itself reaches proxy access logs where those are on | [⚠] |
| The "done" screen shows the address to whoever holds the link | design `public.unsubscribe.done` |
| Old emails must keep working: neither RFC gives an expiry. A legal minimum (CAN-SPAM: 30 days after sending) | RFCs [DOC]; CAN-SPAM [⚠] |

## Signing up again, and what the code holds today

| Fact | Mark |
|---|---|
| The mail written today has only From, To, Subject, Date, MIME-Version, Content-Type: no `List-Unsubscribe`, no `Message-ID`, no `Reply-To` | [CODE] `internal/mail/message.go` |
| Mail goes to a configured SMTP server with Go's `net/smtp`; the service does not sign DKIM itself. Whether the relay signs, includes the two headers in `h=`, or adds or rewrites its own `List-Unsubscribe` is the relay's behaviour | [CODE] `internal/mail/smtp.go`; relay [⚠] |
| One entry per `(waitlist_id, email)`; a second sign-up is answered "already joined" and gets no confirmation | [CODE] `store/schema.go`, `handler/waitlist_submit.go` |
| So with an "unsubscribed" mark, a new sign-up of the same address changes nothing unless written to; the screen offers "Left by mistake? Join again" | [CODE]; design |
| The address is compared byte for byte (no lowering): `Hannah@` and `hannah@` are two sign-ups, and leaving one keeps the other | [CODE] no `NOCASE`/`ToLower` in the sign-up path |
| Sign-up is a public POST with no address proof, so a stranger can sign an address up again after it left | [CODE] |
| The people page has a remove (x) per row; removing an unsubscribed entry would forget the refusal, and a later sign-up or import would email again | design; [CODE] unique row |
| The broadcast picks recipients by `waits_until = ''`; queued deliveries join the same condition | [CODE] `store/broadcasts.go`, `waiting.go` `onList` |
| No standard says what a re-sign-up after leaving is. Google and Yahoo ask that only people who want the mail get it, and suggest confirming addresses | [DOC]; absence [⚠] |

## Expected values for tests

| ID | Given | Expect | Source |
|---|---|---|---|
| U1 | a broadcast | one `List-Unsubscribe` with one `https` URI in `<>`, and `List-Unsubscribe-Post: List-Unsubscribe=One-Click` | 8058 §3.1 |
| U2 | POST, urlencoded, valid token | 200, unsubscribed, no `Location` | 8058 §3.1-3.2 |
| U3 | the same as multipart/form-data | as U2 | 8058 §3.2 |
| U4 | POST with no cookie, Origin or auth | as U2 | 8058 §3.1 |
| U5 | GET or HEAD, valid token | page with a button; still subscribed | 8058 §1 |
| U6 | forged or altered token | nothing changes; "This link does not work" | 8058 §3.1; design |
| U7 | POST twice | same answer, still unsubscribed | [⚠] sensible, no rule |
| U8 | broadcast after U2, including one already queued | not sent to that address | 48 h / 2 days |

## Differs from our plan
- D1 The plan says "everyone who gets a waitlist email can leave" (F57); Gmail's and Yahoo's one-click rule excludes transactional mail such as a form confirmation. Question: headers on the confirmation too?
- D2 The invalid-link page says "answer that email and ask to be taken off"; the mail has no `Reply-To`, so an answer goes to the From address. Question: who reads it?
- D3 "Only forms, waitlists and their thank-you pages" are served on a customer's domain; the unsubscribe page is not in that list. Question: which host is in the link? A link on a customer's domain stops working if the domain does.

## Not verified
- That the chosen mail provider signs both headers in `h=`: send one message to a test mailbox and read its `DKIM-Signature`.
- CAN-SPAM, GDPR and similar law (sender's postal address, time limits, proof of consent): not researched.
- Whether Gmail shows the button at low volume: Google says it is decided by automated eligibility checks.
- Microsoft's (Outlook.com) sender rules: not in the question, not read.
