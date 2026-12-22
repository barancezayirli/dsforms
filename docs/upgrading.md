# Upgrading to Formward

DSForms is now called Formward. This page takes an install of 1.3.0, 1.1.0 or
an older version to Formward. Your data, your form addresses and your settings
stay as they are.

The steps are: make a copy, get the new version, start it, sign in.

Which way did you install it?

- You started it with one long Docker command (docker run): read "One container".
- You have a `docker-compose.yml` with an `image:` line: read "Compose with the image".
- You have a `docker-compose.yml` with a `build:` line: read "Compose with the source code". That is every install of 1.3.0.

## 1. Make a copy first

Do this while the old version still runs. Type the command for your install.

One container:

```bash
docker exec -e BACKUP_LOCAL_DIR=/data/backups dsforms ./dsforms backup create
```

Compose, typed in the folder that has your `docker-compose.yml`:

```bash
docker compose exec dsforms ./dsforms backup create
```

If it answers `BACKUP_LOCAL_DIR is not set`, type this instead:

```bash
docker compose exec -e BACKUP_LOCAL_DIR=/data/backups dsforms ./dsforms backup create
```

The command prints where the copy is. It should be below `/data`, or in another
folder that you have connected to the container. If your container has another
name than `dsforms`, write that name in its place. `docker ps` shows the names.

To also have the copy outside Docker, type one of these. For one container:

```bash
docker cp dsforms:/data/backups ./formward-copy
```

For Compose:

```bash
docker compose cp dsforms:/data/backups ./formward-copy
```

## 2. Get the new version and start it

Keep the volume `dsforms_data`, the `data` folder and the setting `DB_PATH` as
they are. Do not change them: your data is there.

### One container, started with docker run

First look at how you started it. The first command shows your settings, the
second shows where the data is.

```bash
docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' dsforms
docker inspect -f '{{range .Mounts}}{{.Name}} {{.Source}} to {{.Destination}}{{println}}{{end}}' dsforms
```

The second command should name `dsforms_data` for `/data`. If it names another
volume or a folder, write that one in place of `dsforms_data` below. A long row
of letters and digits is a volume too: Docker made it because you started
without `-v`. Your messages are in it, so write that name.

Then type these. In the last line, add every `-e`, `-p` and `--restart` option
you used before, such as your address and your mail server. A container that is
removed takes its options with it.

```bash
docker pull ghcr.io/barancezayirli/formward
docker stop dsforms
docker rm dsforms
docker run -d --name dsforms -p 8080:8080 -e SECRET_KEY="$(openssl rand -base64 32)" -v dsforms_data:/data ghcr.io/barancezayirli/formward
```

The first command showed your old `SECRET_KEY`, if you had set one. Use it in
place of `$(openssl rand -base64 32)`.

### Compose with the image

Your file can stay as it is, with the old image name. Type:

```bash
docker compose pull
docker compose up -d
```

The service in your file stays `dsforms`, so scheduled commands keep working.

### Compose with the source code

In the folder of the source, type:

```bash
git pull
docker compose up -d --build
```

If `git pull` says that you are not on a branch, type `git checkout main` and
then both lines again.

## 3. Sign in

Open your usual address. Everyone signs in once more, with the same name and
password. Your forms and messages are there, and your forms keep their
addresses.

## What looks different

**Name and look.** The pages say Formward and look new, in light and in dark.
In a container the command is now `./formward`. `./dsforms` still works.

**Email subjects.** If a mail filter uses the old subject, change the filter.

- A new message was `[DSForms] New submission: Contact`. It is now `[Formward] New submission: Contact`.
- The daily summary was `dsforms: 3 submissions held for review`. It is now `Formward: 3 submissions held for review`.

**Long messages.** The email about a new message shows the first 1,000
characters and 10 fields. It says when there is more, and the page has all of
it. Before, the email held everything.

**Buttons in the quarantine.** They do what they did before.

| Before | Now |
|---|---|
| Confirm spam | "Delete" |
| Block sender | "Block this sender" |
| Block this IP | "Block this IP address" |
| Allowlist sender | "Always allow this sender" |
| Report as a false positive | "Report a mistake" |

**Access tokens.** New tokens start with `fwd_`. Your old tokens keep working.

**Backups.** A backup that you download from the page is named
`formward-backup-`, then the day. A backup made by command is still named
`dsforms-backup-`, so your scripts find it.

**Image names.** Every release has both names, and both are the same image:
`ghcr.io/barancezayirli/formward` and `ghcr.io/barancezayirli/dsforms`.

**Data file.** An install from before keeps `/data/dsforms.db`.

## Go back to the version you had

The older version opens the same data. Messages received since the upgrade are
there too. Do not restore your copy for this: a restore would remove what came
in after you made it. Everyone signs in again.

### One container

Use the same options as in step 2.

```bash
docker stop dsforms
docker rm dsforms
docker run -d --name dsforms -p 8080:8080 -e SECRET_KEY="$(openssl rand -base64 32)" -v dsforms_data:/data ghcr.io/barancezayirli/dsforms:1.1.0
```

Versions 1.1.1 to 1.3.0 never had an image, so 1.1.0 is the newest one you can
start this way. If you ran an older version, write its number instead.

### Compose with the image

In `docker-compose.yml`, change the image line to this:

```yaml
    image: ghcr.io/barancezayirli/dsforms:1.1.0
```

Then type:

```bash
docker compose up -d
```

### Compose with the source code

```bash
git checkout v1.3.0
docker compose up -d --build
```

If you had another version, write its number in place of `v1.3.0`.

To come to Formward again later:

```bash
git checkout main
git pull
docker compose up -d --build
```

## Special cases

**It says it found both `/data/dsforms.db` and `/data/formward.db`.** It does
not know which one holds your messages. Set `DB_PATH` to the right one, usually
`/data/dsforms.db`, and start it again.

**You built the program without Docker.** Make your copy, get the new source,
build it, and start it from the same folder with the same settings.

**MCP behind a proxy on the same computer.** If the app runs without a
container, behind a proxy on the same computer, `/mcp` answers 403 when the
proxy passes on your public host name. For `/mcp`, the proxy has to send the
host name `localhost:8080` or `127.0.0.1:8080`, with the port your app listens
on. This was so before the upgrade too. The
[proxy settings](deployment.md#reverse-proxy) do this.
