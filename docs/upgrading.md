# Upgrading to Formward

DSForms is now called Formward. This page takes an install of 1.3.0, 1.1.0 or
an older version to Formward. Your data, your form addresses and your settings
stay as they are.

The steps are: make a copy, get the new version, start it, sign in.

Which way did you install it?

- With one long Docker command (docker run): read "One container".
- With a `docker-compose.yml` that has an `image:` line: read "Compose with the image".
- With a `docker-compose.yml` that has a `build:` line: read "Compose with the source code". That is every install of 1.3.0.

**Your container's name.** One container: type `docker ps` and read the last
column. If yours has another name than `dsforms`, put it in place of `dsforms`
in every line below. The name `./dsforms`, with a dot, is the program: it stays
as it is in every line.

With Compose, `dsforms` is the name in your file, and nothing has to change.
Stay in the same folder for every line: Compose names its storage after it. The
old `docker-compose`, with a hyphen, works the same.

## 1. Make a copy first

Do this while the old version runs. The copy has to be outside Docker. Type the
two lines for your install.

One container:

```bash
docker exec -e BACKUP_LOCAL_DIR=/data/backups dsforms ./dsforms backup create
docker cp dsforms:/data/backups ./formward-copy
```

Compose:

```bash
docker compose exec -e BACKUP_LOCAL_DIR=/data/backups dsforms ./dsforms backup create
docker compose cp dsforms:/data/backups ./formward-copy
```

A good answer says "Backup created", and then the folder `formward-copy` has a
file whose name starts with `dsforms-backup-`. If you do not get both, stop here
and change nothing.

## 2. Get the new version and start it

Keep the volume `dsforms_data`, the `data` folder and the setting `DB_PATH` as
they are. Do not change them: your data is there.

### One container, started with docker run

The new container gets the storage, the settings and the ports of the old one.
First set the old one aside under another name, and make the new one. Type one
line at a time, and do not go on after an error.

```bash
docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' dsforms > formward.env
docker pull ghcr.io/barancezayirli/formward
docker rename dsforms dsforms-old
docker create --name dsforms --volumes-from dsforms-old --env-file formward.env $(docker inspect -f '{{range $p,$b := .HostConfig.PortBindings}}{{range $b}}-p {{if .HostIp}}{{.HostIp}}:{{end}}{{.HostPort}}:{{$p}} {{end}}{{end}}--restart {{.HostConfig.RestartPolicy.Name}}{{if eq .HostConfig.RestartPolicy.Name "on-failure"}}:{{.HostConfig.RestartPolicy.MaximumRetryCount}}{{end}} --network {{.HostConfig.NetworkMode}}' dsforms-old) ghcr.io/barancezayirli/formward
```

A good answer to the last line is one long row of letters and digits. If it is
an error, stop: your old version still runs. `docker rename dsforms-old dsforms`
gives it its name back.

Not carried over: labels, memory limits, a second network, `--rm` and `-P`. If
you used one of these, add it to the last line yourself.

Now stop the old one and start the new one. Never run both at once: they use the
same data.

```bash
docker update --restart no dsforms-old
docker stop dsforms-old
docker start dsforms
```

Open your address, sign in and look whether your messages are there. If they are
not, see "Go back to the version you had" below. Only when they are there, remove
the old one:

```bash
docker rm dsforms-old
rm formward.env
```

The second line deletes formward.env, which holds your secret key. A container
started with `--rm` removes itself when it stops: then `docker rm` answers that
there is no such container, and that is fine.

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

### Compose with the source code

In the folder of the source, type:

```bash
git pull
docker compose up -d --build
```

If `git pull` says that you are not on a branch, type `git checkout main` and
then both lines again.

## 3. Sign in

Everyone signs in once more at the usual address, with the same name and
password. Your forms keep their addresses.

## What looks different

**Name and look.** The pages say Formward and look new, in light and in dark.
In a container the command is now `./formward`. `./dsforms` still works.

**Email subjects.** If a mail filter uses the old subject, change the filter.

- A new message was `[DSForms] New submission: Contact`. It is now `[Formward] New submission: Contact`.
- The daily summary was `dsforms: 3 submissions held for review`. It is now `Formward: 3 submissions held for review`.

**Long messages.** The email about a new message shows the first 1,000
characters and 10 fields. It says when there is more, and the page has all of
it. Before, the email held everything.

**Buttons in the quarantine** have plainer words and do what they did.
"Delete" was Confirm spam. "Block this sender" was Block sender. "Block this IP
address" was Block this IP. "Always allow this sender" was Allowlist sender.
"Report a mistake" was Report as a false positive.

**Access tokens.** New tokens start with `fwd_`. Your old tokens keep working.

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

### One container

**If you still have the old one** (no `docker rm` yet, and no `--rm`):

```bash
docker stop dsforms
docker rename dsforms dsforms-new
docker rename dsforms-old dsforms
docker update --restart $(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}{{if eq .HostConfig.RestartPolicy.Name "on-failure"}}:{{.HostConfig.RestartPolicy.MaximumRetryCount}}{{end}}' dsforms-new) dsforms
docker update --restart no dsforms-new
docker start dsforms
```

Sign in, and look whether your messages are there. Then:

```bash
docker rm dsforms-new
rm formward.env
```

**If you removed it**, or it removed itself: make it again from the new one.
These lines start version 1.1.0. Do not go on after an error.

```bash
docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' dsforms > formward.env
docker rename dsforms dsforms-new
docker create --name dsforms --volumes-from dsforms-new --env-file formward.env $(docker inspect -f '{{range $p,$b := .HostConfig.PortBindings}}{{range $b}}-p {{if .HostIp}}{{.HostIp}}:{{end}}{{.HostPort}}:{{$p}} {{end}}{{end}}--restart {{.HostConfig.RestartPolicy.Name}}{{if eq .HostConfig.RestartPolicy.Name "on-failure"}}:{{.HostConfig.RestartPolicy.MaximumRetryCount}}{{end}} --network {{.HostConfig.NetworkMode}}' dsforms-new) ghcr.io/barancezayirli/dsforms:1.1.0
docker update --restart no dsforms-new
docker stop dsforms-new
docker start dsforms
```

Sign in, and look whether your messages are there. Then:

```bash
docker rm dsforms-new
rm formward.env
```

These versions have an image: 1.1.0, 1.0.1, 1.0.0, 0.5.2, 0.5.1 and 0.1.1. To
start another of them, write its number in place of `1.1.0`. If yours has no
image, take the next older one; if it was older than all of them, take the
oldest, 0.1.1.

### Compose with the image

In `docker-compose.yml`, change the image line to this:

```yaml
    image: ghcr.io/barancezayirli/dsforms:1.1.0
```

Then type:

```bash
docker compose up -d
```

To come to Formward again, write `:latest` again and follow step 2.

### Compose with the source code

```bash
git checkout v1.3.0
docker compose up -d --build
```

For another version, write its number. To come to Formward again later:

```bash
git checkout main
git pull
docker compose up -d --build
```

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
