# Upgrading to Formward

DSForms is now called Formward. This page takes an install of 1.3.0, 1.1.0 or
an older version to Formward. Your data, your form addresses and your settings
stay as they are.

The steps are: make a copy, get the new version, start it, sign in.

Which way did you install it?

- With one long Docker command (docker run): read "One container".
- With a `docker-compose.yml` that has an `image:` line: read "Compose with the image".
- With a `docker-compose.yml` that has a `build:` line: read "Compose with the source code". That is every install of 1.3.0.

**For every line on this page:** type one line at a time. After an error, stop,
put right what it says, and type the line again, unless the words below the
lines say something else.

**One container with another name.** `docker ps` shows the name in its last
column. If it is not `dsforms` but, say, `web`, type `docker rename web dsforms`.
You get your name back at the end. If this answers with an error, there is a
container `dsforms` already, and nothing has changed: look which one is yours.

**With Compose**, `dsforms` is the name in your file, and nothing has to change.
Stay in the same folder for every line: Compose names its storage after it. If
you have the old `docker-compose`, with a hyphen, type it in place of `docker
compose`, and type `docker-compose down` before each line with `up`. Without it
the old one can stop with an error, `ContainerConfig`. Your data stays.

## 1. Make a copy first

Do this while the old version runs. The copy has to be outside Docker.

One container:

```bash
docker exec -e BACKUP_LOCAL_DIR=/data/backups dsforms ./dsforms backup create
docker cp dsforms:/data/backups/. ./formward-copy
```

Compose:

```bash
docker compose exec -e BACKUP_LOCAL_DIR=/data/backups dsforms ./dsforms backup create
docker cp $(docker compose ps -q dsforms):/data/backups/. ./formward-copy
```

A good answer says "Backup created" and names a file. The same file is now in the
folder `formward-copy`. If it is not, stop here and change nothing.

## 2. Get the new version and start it

Keep the volume `dsforms_data`, the `data` folder and the setting `DB_PATH` as
they are. Do not change them: your data is there. A `BASE_URL` with a `/` right after the
host can stay too: Formward leaves that `/` out.

### One container, started with docker run

The new container gets the storage, the settings and the ports of the old one.
The old one is set aside under another name.

```bash
docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' dsforms > formward.env
docker pull ghcr.io/barancezayirli/formward
docker rename dsforms dsforms-old
docker create --name dsforms --volumes-from dsforms-old --env-file formward.env $(docker inspect -f '{{range $p,$b := .HostConfig.PortBindings}}{{range $b}}-p {{if .HostIp}}{{.HostIp}}:{{end}}{{.HostPort}}:{{$p}} {{end}}{{end}}--restart {{.HostConfig.RestartPolicy.Name}}{{if eq .HostConfig.RestartPolicy.Name "on-failure"}}:{{.HostConfig.RestartPolicy.MaximumRetryCount}}{{end}} --network {{.HostConfig.NetworkMode}}' dsforms-old) ghcr.io/barancezayirli/formward
```

After an error your old version still runs. Type `docker rename dsforms-old dsforms`,
which may say that there is no such container, and then these lines again.

Not carried over: labels, memory limits, a second network, `--rm` and `-P`. Leave
`--rm` out. If you need one of the others, add it to the last line, before the
image name.

Now stop the old one and start the new one. Never run both at once: they use the
same data.

```bash
docker update --restart no dsforms-old
docker stop dsforms-old
docker start dsforms
```

After an error, see "Go back to the version you had" below.

Open your address, sign in and look whether your messages are there. If they are
not, go back too. Only when they are there, remove the old one:

```bash
docker rm dsforms-old
rm formward.env
```

If `docker rm` answers "No such container", it is gone already, and that is fine.
The second line deletes formward.env, which holds your secret key. If your
container had another name, type `docker rename dsforms web` now.

### Compose with the image

The old image name in your file still works. But if the `image:` line ends in a
number, you stay on that version: put `:latest` in place of the number, as in:

```yaml
    image: ghcr.io/barancezayirli/formward:latest
```

Then type:

```bash
docker compose pull
docker compose up -d
```

After an error, go back to the version you had, below.

### Compose with the source code

In the folder of the source, type:

```bash
git pull
docker compose up -d --build
```

If `git pull` says that you are not on a branch, type `git checkout main` and
then both lines again. If it says that your local changes to `docker-compose.yml`
would be overwritten, you have changed that file, a port for example. To keep your
change, type `git stash`, then `git pull`, then `git stash pop`, and then the
second line. After any other error, go back to the version you had, below.

## 3. Sign in

Everyone signs in once more at the usual address, with the same name and
password. Your forms keep their addresses.

## What looks different

**Name and look.** The pages say Formward and look new, in light and in dark.
In a container the command is now `./formward`. `./dsforms` still works.

**After a submit.** A form's email address, webhook and page after a message are
now actions under [After a submit](after-a-submit.md). You have nothing to do. An
email or a notice that had waited unsent for over a day is not sent: the
message's page says it failed, and has **Try again**.

**The page after a message.** A form that leads to no page of your own now ends at
an address of its own, `/f/<form>/thanks`, and no longer at `/success`. If you count
visits to `/success`, change that.

**Email subjects.** If a mail filter uses the old subject, change the filter.

- A new message was `[DSForms] New submission: Contact`. It is now `[Formward] New submission: Contact`.
- The daily summary was `dsforms: 3 submissions held for review`. It is now `Formward: 3 messages are waiting`.

**The sender's name.** If your settings say `SMTP_FROM=DSForms <you@example.com>`,
your emails keep that name as their sender until you have changed it there.

**Long messages.** The email about a new message shows the first 1,000
characters and 10 fields. It says when there is more, and the page has all of
it. Before, the email held everything.

**Buttons in the quarantine** have plainer words and do what they did.
"Delete" was Confirm spam. "Block this sender" was Block sender. "Block this IP
address" was Block this IP. "Always allow this sender" was Allowlist sender.
"Report a mistake" was Report as a false positive.

**Forms that send files.** A form with a file in it is now taken, with
everything that was typed. The file itself is not kept: the message shows its
name and "(file not kept)".

**Several values of one field.** Ticked boxes of one name are now all kept,
joined by ", ", in the message, its email, a webhook and Twenty. Before, the first
alone was kept. So a hidden "no" before a checkbox now gives "no, yes" when the
box is ticked. Change your form, or whatever reads the value, if it expects one
word. An address field keeps the first one that is filled in.

**Which field is the person's address.** It is `email`. If a form takes only the
fields you chose and none is called `email`, it is now the first field of the
kind Email: for replying, a freebie, a waitlist and Twenty. If a form that keeps
every field sends both `Email` and `email` filled in, `Email` counts.

**Sending from another website.** A script on another site can now send JSON, and
can read the answer of a form or a waitlist. If your proxy adds the header
`Access-Control-Allow-Origin` itself to these addresses, take that out: with the
header there twice, a browser refuses the answer.

**Tags and actions.** You can put [tags](tags.md) on messages, and have an action
run only for [a tag](after-a-submit.md#run-it-for-a-tag). A CSV export has a new
column, `tags`, right after `read`.

**Form names.** A form's name can be 200 letters long. A longer one that you
have stays.

**An email field left empty.** The message is now taken. Before, it was refused.
A wrong address is still refused.

**Fewer names held as spam.** The check for random letters now leaves ordinary
names and words alone, so less waits in the quarantine for that reason.

**Waitlists.** Someone who signs up again with other capitals in their address
keeps their first place. If a list has both spellings from before, both stay.
`{{name}}` in an email is now also filled when your form calls the field `Name`
or `full_name`.

**An email to a waitlist that your mail server does not take at first** is tried
again after 1 minute, then 10, then every 30, and no longer a few times in a row.
It is given up after 4 tries, or after the number in `BROADCAST_MAX_ATTEMPTS`.

**Removing somebody from a waitlist** now also takes their address out of the
record of the emails they were sent. The records of people you removed before this
version stay as they are.

Every email to a waitlist now has a link to leave the list. Whoever has left gets
no more emails from it. You can also give a postal address, which then stands in
each email that you write to the list, and in the email that confirms a sign-up.
You may leave it empty.

**Usage data.** Under Settings there is a new page, **Usage data**. It is off, and
sends nothing unless you turn it on. The page shows what would be sent.

**The daily summary** goes out at 8:00 in the server's time zone, which is UTC in a
container unless you [set another](operations.md#the-daily-summary). Before, it
went out 24 hours after the last start.

**The address of a form you deleted.** A visitor who uses it now sees a page that
says the form is no longer here and that nothing was sent.

**Behind nginx.** Add the line `client_max_body_size 100m;` to its settings, as
in the [proxy settings](deployment.md#reverse-proxy). Without it nginx refuses a
backup or a form with files over 1 MB.

**Access tokens.** New tokens start with `fwd_`. Your old tokens keep working.

**Agents.** An agent sees that a form has a webhook, not its address.
Its search now lists the newest messages first. There are two new permissions,
**Tag** and **Set up forms**. No token or connected app that you have gets them:
make a new token, or approve the app again, and tick them. For a change by an
agent, a form whose messages you deleted before the upgrade counts as one that
never had any, see [MCP](mcp.md#setting-up-a-form).

**Backups.** A backup that you download from the page is named
`formward-backup-`, then the day. A backup made by command is still named
`dsforms-backup-`, so your scripts find it.

**Data file and image names.** An install from before keeps
`/data/dsforms.db`. Every release has both names, and both are the same image:
`ghcr.io/barancezayirli/formward` and `ghcr.io/barancezayirli/dsforms`.

## Go back to the version you had

The older version opens the same data. Messages received since the upgrade are
there too. Do not restore your copy for this: a restore would remove what came
in after you made it. Everyone signs in again.

**Better write to no waitlist from the older version.** It doesn't know who has
left a list with the link in an email, and would write to them again.

The older version knows one email address, one webhook (or Slack or Discord) and
one page after a message for each form. It takes each from the first action of
that kind that is on and runs for every message. Your other actions do nothing
there: one for a tag, one that waits for you, a second email, Twenty, a waitlist.
It has no tags and no freebies, so it gives no link, also not one that waits.
Your tags are kept and are there when you come back.

While you are on the older version, better leave a form's email address, webhook
and page after a message as they are: when you change to the newer version again,
the form has those from before you went back.

### One container

If your container has another name, type `docker rename web dsforms` first.

Then type `docker ps -a`. If it does not show `dsforms-old`, make it again:

```bash
docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' dsforms > formward.env
docker create --name dsforms-old --volumes-from dsforms --env-file formward.env $(docker inspect -f '{{range $p,$b := .HostConfig.PortBindings}}{{range $b}}-p {{if .HostIp}}{{.HostIp}}:{{end}}{{.HostPort}}:{{$p}} {{end}}{{end}}--restart {{.HostConfig.RestartPolicy.Name}}{{if eq .HostConfig.RestartPolicy.Name "on-failure"}}:{{.HostConfig.RestartPolicy.MaximumRetryCount}}{{end}} --network {{.HostConfig.NetworkMode}}' dsforms) ghcr.io/barancezayirli/dsforms:1.1.0
```

An error here has changed nothing: type both lines again. These versions have an
image: 1.1.0, 1.0.1, 1.0.0, 0.5.2, 0.5.1 and 0.1.1. If yours is not there, take
the next older one, or else the oldest.

Now everybody:

```bash
docker update --restart $(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}{{if eq .HostConfig.RestartPolicy.Name "on-failure"}}:{{.HostConfig.RestartPolicy.MaximumRetryCount}}{{end}}' dsforms) dsforms-old
docker stop dsforms
docker rename dsforms dsforms-new
docker rename dsforms-old dsforms
docker start dsforms
docker update --restart no dsforms-new
```

After an error, type `docker rename dsforms dsforms-old` and
`docker rename dsforms-new dsforms`. Either may fail. Then type these lines again.

Sign in, and look whether your messages are there. Then:

```bash
docker rm dsforms-new
rm formward.env
```

If your container had another name, type `docker rename dsforms web` now.

### Compose with the image

In `docker-compose.yml`, change the image line to this:

```yaml
    image: ghcr.io/barancezayirli/dsforms:1.1.0
```

Then type:

```bash
docker compose up -d
```

After an error, type the line again.

To come to Formward again, write `:latest` again and follow step 2.

### Compose with the source code

```bash
git checkout v1.3.0
docker compose up -d --build
```

After an error, type both lines again. If `git checkout` says that your local
changes to `docker-compose.yml` would be overwritten, you have changed that file, a
port for example. To keep your change, type `git stash`, then `git checkout v1.3.0`,
then `git stash pop`, and then the second line.

For another version, write its number. To come to Formward again later:

```bash
git checkout main
git pull
docker compose up -d --build
```

If Git says here that your local changes to `docker-compose.yml` would be
overwritten, do the same: put your change aside first, then type the command that
refused, then bring your change back. After any other error, type these lines
again.

## Special cases

**It says it found both `/data/dsforms.db` and `/data/formward.db`.** It does
not know which one holds your messages. Set `DB_PATH` to the right one, usually
`/data/dsforms.db`, and start it again.

**You built the program without Docker.** Make your own copy first. The build
now writes `formward`. The old file `dsforms` stays, so a service or a
scheduled line has to name `./formward`.

**MCP behind a proxy on the same computer.** If the app runs without a
container, behind a proxy on the same computer, `/mcp` answers 403 when the
proxy passes on your public host name. For `/mcp`, the proxy has to send the
host name `localhost:8080` or `127.0.0.1:8080`, with the port your app listens
on. This was so before the upgrade too. The
[proxy settings](deployment.md#reverse-proxy) do this.
