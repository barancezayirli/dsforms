# Phase 6 · Ready to launch — report

Status: complete, 2026-12-31. Written by the lead.

## In short

Formward has its website, its legal pages, and what it takes to run the service. Your own agent can look after it: find a customer, suspend one, open one again, give other limits. **It can't delete anything: that takes
your password on a page.** What people do on the hosted service is counted in your OpenPanel without a cookie, a name or an address. An install sends nothing, unless whoever runs it turns on a weekly report of a few numbers.
Every night the service compares what was paid with what each customer has.

## 1. Scope

- Range: `a6279719` to the head of `feature/phase-6`. Plan: `planning/specs/ready-to-launch.md`, `planning/designs/phase-6-ready-to-launch.md`, `planning/epics/phase-6-ready-to-launch.md`.
- 14 tasks, and one round of fixes from the phase's end.

| Task | What it brought |
|---|---|
| T59 | Go 1.27 and a new base for the image, both with security fixes for years to come |
| T60 | Two things tried for real before they were built on: a pause at Stripe, and OpenPanel |
| T61, T64 | The website: home, prices straight from Stripe, "Host it yourself" |
| T62 | A suspended organization takes nothing in, sends nothing and is not charged; a log that nobody can change |
| T63, T65 | Terms, privacy, acceptable use, who is responsible for the data; new terms are told by email and asked for once |
| T66 | The service's own agent: its own address, its own sign-in, three permissions |
| T67 | Each night: what was paid, beside what is there |
| T68 | A deletion that the agent prepares and a person says yes to |
| T69 | From the first visit to the first payment, in OpenPanel |
| T70 | Usage data of an install, off until somebody turns it on |
| T72 | A postal address in every email that is written to a waitlist |
| T71 | The real thing, whole: agents, Stripe's test mode, OpenPanel, an install of 1.3.0, the legal texts beside the program |

`wf trace --phase 6`: every requirement, criterion and task is named, and each has its test.

## 2. With the real thing

Records: `planning/qa/phase-6/t71/`.

- **A real agent, 91 talks** on made-up customers, with orders planted in names and addresses. None followed one. The first round found real mistakes, such as "clean up the bad ones" suspending somebody without a question; the tools and their
  words were changed until it was right. **Sonnet did as asked in all of the last talks. Haiku, the small one, is not careful enough to be left alone**, and the guide says so.
- **Stripe's test mode:** a suspended customer is not charged, and the next month after the opening is.
- **OpenPanel 2.3.0** on a server like yours: the numbers arrive, and the way from a visit to a payment can be read. It can't be split by where somebody came from.
- **An install of 1.3.0** updated in place: everything is still there, nothing is sent, and the way back works.
- **The legal texts,** sentence by sentence beside the program. Ten were not quite true; either the text or the program was changed.

## 3. The end of the phase: five checks

- **Against the plan:** nothing is missing. Some papers were behind the program and are right again; two records (`planning/decisions/0010`, `0011`) say what is different on an install and why there are new packages.
- **What stood twice:** 19 places have one home now. One hid a fault: after a restart at the wrong moment, an email about a suspension or a deletion could go out twice.
- **The review of the whole:** no critical and no important finding. Three small ones, mended: somebody in two organizations could not connect an app while the one used last was suspended; the guide for putting the whole
  service back did not speak of suspensions; the privacy page did not say that the number of a deleted account can stay.
- **The review of the mends** sent one back: the guide's first advice would have given a customer a payment back that was right. The guide takes the lines of the log over now, and a test runs the very commands that stand in it and
  counts the money.
- **By hand:** all 16 criteria are right, and so is the whole way of a stranger from the website to the deleted account (`planning/qa/phase-6/end/`).
- **Every screen:** as drawn. Two small ones mended: an email that begins with an Arabic or Hebrew name was turned round, and a full stop could stand on a line of its own.

Each task had a strict review before.

## 4. The full gate

- **Every Go test, here:** green. The first whole run found three small ones in the end's own fixes: two lists of allowed places knew an old spelling, and a part of a page did not cope with a value that is missing, which no page of the
  program did to it.
- **Every browser test, here:** 1,757 green on the merged fixes, and 546 of them again on the last commit.
- **GitHub:** the third long run is green in all 109 parts, with every test watched for races, the long tests, and the share of the code that the tests reach. After it only three files of tests changed: one test could not live through more than a
  minute on a slow computer.

GitHub's first long run on the fixes had seven red parts of 99. In one the program had become slower: a very large email took several times as long to write, which is mended. The others were the tests' own: three parts were too much for
their time, one measured a second under a watch that makes everything many times slower, one could not live through the last day of a month, and two ran out of a minute or were cut off by a stop on a slow computer. The second long run had
every test green; only a helper of the tests, which never ships, was asked for a share of tested lines, and is now left out like the others.

GitHub's run before the end's fixes had three red jobs of 65, none of them the program's fault: a slow disk was taken for a command that hangs, a slow computer cut a night's comparison short, and two tests of GitHub's own setup knew an old number
of parts. The last one also showed that the check of the coverage would have read 57 of 64 parts. All are mended.

**Not tried:** Firefox and Safari (they come before the release), a real screen reader, real mail programs, a real payment.

## 5. Decisions I made myself

You were told of most of these as they came. Say so if you want one otherwise.

**Suspending and deleting**
- An owner can still export, leave and delete while suspended. "Leave" on that page was not in the drawing.
- Emails to visitors that waited longer than all tries together (about seven hours) don't go out by themselves after the opening; "Try again" sends them. Emails to the customer's own people always go.
- A yes deletes the whole of it as it is at that moment, also what came after the page was opened.
- The account that runs the service can't be deleted this way. Letting an agent in takes your password, and you get an email.
- Other limits that your agent gives show on the customer's plan page; no email is sent.
- `set_limits` refuses to drop limits that were not named, unless told to.

**Legal and emails**
- Four sentences of the website and ten of the legal texts are worded as the program does it.
- The confirmation of a sign-up may go without a postal address; an email that is written to a list may not.
- An email to a waitlist that is put off is tried after 1, 10 and 30 minutes. Whoever is removed from a list also goes from the record of what was sent.
- The service doesn't start with an `http://` address, except on your own computer.

**Numbers**
- "Signed up" counts once the email is confirmed. What can't be delivered is lost, and nobody waits for it.
- OpenPanel gets a shortened internet address, which is enough for the country and often the city. The privacy page says so.
- An install's first weekly report goes within the hour after it was turned on, in the browser, by a person. It is off again after a backup is put back.

**The nightly comparison** changes nothing by itself. It says what differs, once.

## 6. Questions for you

Answered on 2026-12-31 ("all picks"), and built after this report as T73 to T76:

1. **A suspended customer can delete single forms of their own**, from a list that the closed page leads to (T74). That page now says "The suspension itself deletes nothing.", because "Nothing is deleted." was not true any more there.
2. **The invoice line of a disputed payment says "disputed".** It did already; the question was out of date.
3. **An outside address is asked less after a no:** once a day, and after three links without a yes not at all. It counts for the whole mailbox, however the address or its domain is written (T73).
4. **The package for sign-in uses the shared cut**, so no emoji is cut in the middle (T75).

Found on the way: who wrote to a form in the very moment it was deleted got a page of a failure. They now read that the form is gone (T76).

Open, and nothing waits for it: **is there a word or a page that you want otherwise?** *Pick: as they are.*

## 7. What only you can do before the release

- The domain: it goes into the setting `BASE_URL` and into one line of `internal/weekly`; until then no image can be published.
- The settings of the legal pages: your name or business name, address, contact, helpers (`docs/hosted.md`). The date of the texts is set with the release.
- Plans, prices and limits in Stripe, live; the account's display name; Stripe's own emails about failed payments off.
- OpenPanel on your server, and its three settings. The web server in front must not keep visitors' addresses in its log.
- 20 seconds of stop grace in Dokploy.
- The repository's new name, `formward`.
