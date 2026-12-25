# T6 · build stage

`webhook.NewGuardedSender` in `internal/webhook/guard.go`; `Sender.Try` gives the one sentence and logs the reason. The tests of 0360ca3, and those of the fix round (4465c50), are green, none edited by the builder.

## Decisions

- One function, `Guard.allows`, judges. It is asked twice: for every address of a name before any is connected, and by the dialer's `Control` for the address it connects to (the tests have a connection end elsewhere, which only that step sees).
- The dialer is given the judged address, never the name. TLS is still checked against the name of the URL.
- Old style: public is what `closed4` does not hold. New style: only `2000::/3`, without `closed6`. 6to4 and `2001::/23` are refused whole; NAT64 lies outside `2000::/3`.
- A dial has 5 seconds, lookup and every address together; the time left is shared by the addresses left.
- Each sender has a copy of `http.DefaultTransport` that keeps no connection, so that net/http writes nothing of the other side to the log; the guarded one is also without proxy. HTTP/2 is spoken as before.
- The computer's own addresses are read at each connection and count as `Own`; unread, nothing is sent.
- A mapped range of `Own` of length 96 or more holds the old addresses it wraps; bits behind a length count for nothing.

The last step is built (tests of 7769210 green, none edited): `newDoor` makes the one guarded sender with `cfg.Hosted.Own`, and every organization's routes get it; an install keeps `webhook.NewSender()`.
Of what follows, only the settings of the hosted server are still to be kept (`OWN_ADDRESSES`, and a resolver without DNS64).

## Left: after T5, a commit of its own

- In `hosted.go`: `webhook.NewGuardedSender(webhook.Guard{Own: own})` in place of `webhook.NewSender()` (`main.go:226`). `Lookup` and `Connect` stay nil. Every organization's routes get this sender, so that submit, restore and "Test webhook" all go through it.
- `own` is `[]netip.Prefix`: every public address, of both styles, that a form's name leads to (behind a proxy, the proxy's), and each machine elsewhere that lets only this server in. Never the address of a CDN that others share. Empty: the hosted program refuses to start.
- The setting refuses what is no range (a zero `netip.Prefix` holds nothing, in silence), a mapped one shorter than 96, and one wrapped in NAT64 or 6to4: it would do nothing for the old address in it.
- The test with the built program: a hosted form names 127.0.0.1 and a listener there gets nothing; the same program without `HOSTED_DIR` delivers.
- The hosted server's resolver must not do DNS64: it costs every name with only an old-style address, also on a host with both styles.
