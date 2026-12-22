#!/bin/bash
# T12 with Docker: the upgrade guide, followed on real installs, forwards and back (GRD-AC15, GRD-R9). What it types is
# taken out of the guide, the README and the deployment page, so a wrong line there fails here.
#
#   planning/progress/phase-1/T12-docker.sh [<commit> [<guide>]]
#       the new version, HEAD when not given; it must be committed. The guide is that commit's docs/upgrading.md
#
# One container is started in each way an owner may have: the README's, --rm with no place for the data, a folder, and a
# container and a volume with other names, 127.0.0.1 in front of the port and --restart always. Each goes forward, back
# before the old one is removed, forward, back after it is removed, and forward. Then Compose and the source. The lead
# runs this before the merge, and again for the QA round.
#
# Nothing is pushed or published. The new image is built here, and gets both names under "t12-check-<pid>/" instead of
# ghcr.io/barancezayirli/. "docker pull" and "git pull" of the guide are answered here: they bring the new version.
# The rest runs as it is written, with names, volume and port of this script's own; it removes them at its end, also
# when it fails. Needs docker with Compose 2.24, curl, python3, the tags v1.1.0 and v1.3.0, and the network the first
# time, for the published image of 1.1.0. About three minutes once the images are there.
# Exit: 0 every check passed, 1 one failed, 2 it could not run.
set -u
me="t12-check-$$" port=18097 new=${1:-HEAD} guide=${2:-}
[ -z "$guide" ] || guide=$(cd "$(dirname "$guide")" && pwd)/$(basename "$guide")
. "$(dirname "$0")/docker-parts.sh"
needs v1.1.0 v1.3.0
published=ghcr.io/barancezayirli/dsforms:1.1.0
docker image inspect "$published" > /dev/null 2>&1 || docker pull -q "$published" > /dev/null || stop "could not get $published"

# page writes a page of a commit to the temporary folder, and prints where it is.
page() { git -C "$root" show "$1:$2" > "$work/$1-$(basename "$2")" || stop "$1 has no $2"; echo "$work/$1-$(basename "$2")"; }
[ -n "$guide" ] || guide=$(page "$new" docs/upgrading.md) || exit 2

# blocks prints the blocks of a page in one language that match a pattern, in the section whose heading matches one, but
# none that match the pattern after that.
blocks() {
  python3 -I - "$@" << 'PY'
import re, sys
file, language, section, wanted = sys.argv[1:5]
without = sys.argv[5] if len(sys.argv) > 5 else r"(?!)"
depth, inside, found, block = 0, section == "", [], None
for line in open(file, encoding="utf-8"):
    if block is not None:
        if line.startswith("```"):
            text = "".join(block)
            if inside and re.search(wanted, text, re.M) and not re.search(without, text, re.M):
                found.append(text)
            block = None
        else:
            block.append(line)
    elif line.startswith("```"):
        block = [] if line.strip() == "```" + language else ["\0"]
    elif section and (title := re.match(r"(#{2,6}) +(.*)", line)):
        level = len(title[1])
        if inside and level <= depth:
            inside, section = False, r"(?!)"
        elif not inside and re.search(section, title[2], re.I):
            inside, depth = True, level
found = [b for b in found if "\0" not in b]
if not found:
    sys.exit(f"no {language} block like {wanted!r} below a heading like {sys.argv[3]!r} in {file}")
print("\n".join(found))
PY
}

# The two commands the guide's lines meet instead of the real ones.
mkdir "$work/bin"
docker=$(command -v docker) git=$(command -v git)
mine="$me-dsforms" gone="" # the owner's container, and whether it removes itself when it stops
export me port new root work docker git mine gone
export -f stop source_of
cat > "$work/bin/docker" << 'SH'
#!/bin/bash
# The words of the guide, in the names of this check. A pull brings the new version under both names.
released() { for name in formward dsforms; do "$docker" tag "$me/new" "$me/$name:latest" || exit 1; done; }
words=()
for word in "$@"; do
  case "$word" in ghcr.io/barancezayirli/*) word="$me/${word#ghcr.io/barancezayirli/}" ;; esac
  if [ "$1" != compose ]; then
    case "$word" in
      dsforms | dsforms:/* | dsforms-[a-z]*) word="$mine${word#dsforms}" ;; # the name that docker ps shows
      formward | formward:/* | *_data:/*) word="$me-$word" ;; # a volume of this check, never the reader's own
    esac
  fi
  words+=("$word")
done
last="${words[$((${#words[@]} - 1))]}"
case "$1 ${2:-}" in
  "pull "*) released; exec "$docker" image inspect -f 'pulled {{.Id}}' "$last" ;;
  "compose pull") released; exit 0 ;;
  "run "* | "create "*) exec "$docker" "$1" --pull=never "${words[@]:1}" ;;
  "rm "* | "update "*) # the guide says that a container started with --rm is gone by now
    if [ -n "$gone" ] && ! "$docker" inspect "$last" > /dev/null 2>&1; then exit 0; fi ;;
esac
exec "$docker" "${words[@]}"
SH
cat > "$work/bin/git" << 'SH'
#!/bin/bash
# The source of the version that is asked for.
case "$1" in
  pull) source_of "$new" ;;
  checkout) source_of "$2" ;;
  fetch) ;;
  -C) exec "$git" "$@" ;; # source_of asks the real one
  *) echo "git $1 is not expected here" >&2; exit 1 ;;
esac
SH
chmod +x "$work/bin/docker" "$work/bin/git"

# follow types the lines of a page: what they are for, then what blocks takes.
follow() {
  local what=$1 lines
  shift
  lines=$(blocks "$@") || { bad "$what: the page has it"; exit 1; }
  printf '%s\n' "$lines" | sed 's/^/      $ /'
  if (cd "$install" && PATH="$work/bin:$PATH" bash -euc "$lines") > "$work/typed.log" 2>&1 < /dev/null; then
    ok "$what: every line works"
  else
    tail -n 30 "$work/typed.log"
    bad "$what: every line works"
    exit 1
  fi
}
# called: the running version calls itself this on its sign-in page.
called() { is "$(curl -s "$site/admin/login" | tr '[:upper:]' '[:lower:]' | grep -oE 'formward|dsforms' | sort -u)" "$1"; }
# starts_with_messages makes a form in the earlier version, with two messages.
starts_with_messages() {
  serving || exit 1
  check "the earlier version runs" called dsforms
  check "the earlier version: signs in" signs_in admin admin
  makes_a_form
  check "the earlier version: takes a message" stored "written before"
  check "the earlier version: takes its last message" stored "just before the upgrade"
}
# is_upgraded: what an owner sees after the guide, and one more message.
is_upgraded() {
  serving || exit 1
  check "GRD-AC15 Formward runs" called formward
  check "GRD-AC15 the same person signs in" signs_in admin admin
  check "GRD-AC15 the first message is shown" shown "written before"
  check "GRD-AC15 the last message is shown" shown "just before the upgrade"
  check "GRD-AC15 the old form address takes a message" stored "after the upgrade"
}
# is_back: the same after the way back.
is_back() {
  serving || exit 1
  check "GRD-R9 back: the earlier version runs" called dsforms
  check "GRD-R9 back: the same person signs in" signs_in admin admin
  for text in "written before" "just before the upgrade" "after the upgrade"; do
    check "GRD-R9 back: shown: $text" shown "$text"
  done
  check "GRD-R9 back: takes a message" stored "after going back"
}
ours() { docker ps "$@" --filter "name=^$me[-_]" --format '{{.Names}}'; }
# has_a_copy: the copy that was taken out of Docker holds every message of the earlier version.
has_a_copy() {
  local file
  file=$(find "$install" -name 'dsforms-backup-*.db' -not -path "$install/data/*" | head -n 1)
  [ -n "$file" ] || { echo "no backup outside Docker"; return 1; }
  is "$(messages "$file")" "$(printf 'just before the upgrade\nwritten before')"
}
# no_copies clears the folder for the next install.
no_copies() { find "$install" -mindepth 1 -maxdepth 1 ! -name data -exec rm -rf {} +; }
data_files() { docker exec "$1" ls /data | grep '\.db$'; }
# earlier gives the old name the image it had before the release.
earlier() {
  docker image rm "$me/formward:latest" > /dev/null 2>&1
  docker tag "$published" "$me/dsforms:latest" && docker tag "$published" "$me/dsforms:1.1.0" || stop "no image of 1.1.0"
}

echo "== the new image, under both names"
mkdir "$work/new" && git -C "$root" archive "$new" | tar xf - -C "$work/new" || stop "could not read $new"
docker build -q -t "$me/new" --build-arg VERSION=0.0.0-check "$work/new" > "$work/build.log" 2>&1 || { tail -n 30 "$work/build.log"; stop "the image can't be built"; }
ok "it is built"

# options are what a container has beside its data: ports, restart rule, network and settings.
options() {
  docker inspect -f '{{json .HostConfig.PortBindings}} {{.HostConfig.RestartPolicy.Name}} {{.HostConfig.RestartPolicy.MaximumRetryCount}} {{.HostConfig.NetworkMode}}' "$1"
  docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$1" | grep -v -e '^PATH=' -e '^$' | sort
}
# storage is where a container has its data.
storage() { docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Type}} {{.Source}}{{end}}{{end}}' "$1"; }
# alone: one container runs, and no other starts with the computer, which would be a second one on the same data.
alone() {
  local name
  is "$(ours | wc -l | tr -d ' ')" 1 || return 1
  for name in $(ours -a); do
    [ "$name" = "$(ours)" ] || is "$name: $(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}' "$name")" "$name: no" || return 1
  done
}
# last: one container is left, under the name its owner's schedule has, and no file with the secret key.
last() { is "$(ours -a)" "$mine" && is "$(find "$install" -name '*.env')" "" && docker exec "$mine" ./dsforms user list > /dev/null; }

back='\b(go|going) back\b' anew='^docker (inspect|create|pull|run) '
forward() {
  follow "GRD-AC15 the upgrade" "$guide" bash 'docker run' '^docker (inspect|pull|create|rename|update|stop|start) ' '^docker rm '
  is_upgraded
  check "GRD-R9 only the new one runs" alone
  check "GRD-R9 it has the options of the old one" is "$(options "$(ours)")" "$had"
  check "GRD-R9 it has the data of the old one" is "$(storage "$(ours)")" "$at"
}
cleaned() {
  follow "GRD-R9 the old one is removed" "$guide" bash 'docker run' '^docker rm '
  check "GRD-R9 one is left, with the old name" last
  check "GRD-R9 the messages are still there" shown "just before the upgrade"
  check "GRD-D4 the data file has its old name, and there is no other" is "$(data_files "$mine")" dsforms.db
}
# typed_back types the way back of one kind: the blocks of the guide's last section up to the first that makes a
# container anew are for whoever still has the old one, and those from there on for whoever has not.
typed_back() {
  local what=$1 kind=$2 wanted=$3 part="$work/back-$2.md"
  python3 -I - "$guide" "$part" "$kind" "$back" "$anew" << 'PY' || { bad "$what: the page has it"; exit 1; }
import re, sys
guide, part, kind, back, anew = sys.argv[1:]
text = open(guide, encoding="utf-8").read()
section = re.search(r"(?ims)^## [^\n]*" + back + r".*?(?=^## |\Z)", text)
section = section and re.search(r"(?ims)^### [^\n]*one container.*?(?=^### |\Z)", section[0])
if not section:
    sys.exit("no section for one container in the one for going back")
found = re.findall(r"(?ms)^```bash\n.*?^```\n", section[0])
first = next((i for i, block in enumerate(found) if re.search(anew, block, re.M)), len(found))
open(part, "w", encoding="utf-8").write("\n".join(found[:first] if kind == "before" else found[first:]))
PY
  follow "$what" "$part" bash "" "$wanted" "${4:-(?!)}"
}
# one_container takes one start of 1.1.0 through the guide: what it is, then the words after "docker run -d".
one_container() {
  local what=$1 had at
  shift
  echo "== 1.1.0, $what"
  earlier
  no_copies
  docker run -d --pull=never --name "$mine" "$@" -e SECRET_KEY='only for "this" $check=' -e 'SMTP_FROM=A "B c" <a@example.com>' "$me/dsforms:latest" > "$work/run.log" 2>&1 || { cat "$work/run.log"; bad "it starts"; exit 1; }
  starts_with_messages
  had=$(options "$mine") at=$(storage "$mine")
  follow "GRD-R9 the copy" "$guide" bash '\bcopy\b' '^docker (exec|cp) '
  check "GRD-R9 the copy is outside Docker, with every message" has_a_copy
  forward
  if [ -z "$gone" ]; then
    typed_back "GRD-R9 the way back, with the old one there" before '^docker start ' '^docker rm '
    is_back
    check "GRD-R9 back: only the old one runs" alone
    typed_back "GRD-R9 back: the new one is removed" before '^docker rm '
    check "GRD-R9 back: one is left, with the old name" last
    had=$(options "$mine")
    forward
  fi
  cleaned
  gone=""
  typed_back "GRD-R9 the way back, without the old one" after "$anew" '^docker rm '
  is_back
  check "GRD-R9 back: only the old version runs" alone
  check "GRD-R9 back: it has the options there were" is "$(options "$(ours)")" "$had"
  check "GRD-R9 back: it has the same data" is "$(storage "$(ours)")" "$at"
  typed_back "GRD-R9 back: the new one is removed" after '^docker rm '
  check "GRD-R9 back: one is left, with the old name" last
  forward
  cleaned
  docker rm -f -v "$mine" > /dev/null # with -v a volume without a name goes too
}

check "the README of 1.1.0 has the volume dsforms_data, no --rm and no --restart" is \
  "$(blocks "$(page v1.1.0 README.md)" bash "" '^docker run ' | grep -oE -e '--rm|--restart|-v [^ ]*')" "-v dsforms_data:/data"
one_container "as its README starts it" -p "$port:8080" -v "$me-dsforms_data:/data"
gone=1
one_container "started with --rm and no place for the data" --rm -p "$port:8080"
one_container "with its data in a folder" -p "$port:8080" -v "$work/folder:/data" --restart unless-stopped
mine="$me-mail-forms"
one_container "with names of its own, 127.0.0.1 and --restart always" -p "127.0.0.1:$port:8080" -v "$me-other:/data" --restart always
mine="$me-dsforms"

# own_file writes a deployment page's Compose file, as an owner has it: without a mail server, for this address.
own_file() {
  blocks "$(page "$1" docs/deployment.md)" yaml "" '^    image: ' > "$work/page.yml" || { bad "docs/deployment.md of $1 has a Compose file"; exit 1; }
  sed -e "s|ghcr.io/barancezayirli/|$me/|" -e "s|BASE_URL=.*|BASE_URL=$site|" -e '/SMTP_/d' "$work/page.yml" > docker-compose.yml
}
# image_line puts another image in the file.
image_line() { sed "s|^ *image: .*|    image: $1|" docker-compose.yml > "$work/edited.yml" && cp "$work/edited.yml" docker-compose.yml; }
composed='compose.*image|image.*compose'
# latest_line puts the guide's image line in the file, in place of the one there.
latest_line() {
  local line
  line=$(blocks "$guide" yaml "$composed" '^ *image: .*:latest') || { bad "the guide has the image line with :latest"; exit 1; }
  line=${line##* }
  image_line "$me/${line##*/}"
}
for file in "its own file, and the old image name" "our new file" "its own file, held at 1.1.0"; do
  echo "== 1.1.0 with Compose: $file"
  earlier
  no_copies
  own_file v1.1.0
  case "$file" in *"held at"*) image_line "$me/dsforms:1.1.0" ;; esac
  here
  up
  starts_with_messages
  follow "GRD-R9 the copy" "$guide" bash '\bcopy\b' '^docker compose (exec|cp) '
  check "GRD-R9 the copy is outside Docker, with every message" has_a_copy
  case "$file" in
    "our new file")
      own_file "$new"
      check "GRD-R7 our new file has the new image name" grep -q "image: $me/formward:latest" docker-compose.yml ;;
    *"held at"*) latest_line ;;
  esac
  follow "GRD-AC15 the upgrade" "$guide" bash "$composed" '^docker compose pull'
  is_upgraded
  check "GRD-AC15 one container runs" is "$(ours)" "$me-dsforms-1"
  check "GRD-AC15 on the same volume" is "$(docker volume ls -q --filter "name=^${me}_")" "${me}_dsforms_data"
  check "GRD-D4 the data file has its old name, and there is no other" is "$(data_files "$me-dsforms-1")" dsforms.db
  image_line "$me/dsforms:1.1.0"
  follow "GRD-R9 the way back" "$guide" bash "$back" '^docker compose up -d( dsforms)?$'
  is_back
  latest_line
  follow "GRD-R9 forward again" "$guide" bash "$composed" '^docker compose pull'
  is_upgraded
  docker compose down --volumes --timeout 1 > /dev/null 2>&1
done

echo "== 1.3.0 built from its source"
no_copies
printf 'SECRET_KEY=only-for-this-check-0123456789abcdef\nBASE_URL=%s\n' "$site" > .env
source_of v1.3.0
here
up
images="$(docker image inspect -f '{{.Id}}' "$me-dsforms")"
starts_with_messages
follow "GRD-R9 the copy" "$guide" bash '\bcopy\b' '^docker compose (exec|cp) '
check "GRD-R9 the copy is outside Docker, with every message" has_a_copy
follow "GRD-AC15 the upgrade" "$guide" bash '\bsource\b' '^docker compose up -d --build'
is_upgraded
check "GRD-AC15 one container runs" is "$(ours)" "$me-dsforms-1"
follow "GRD-R9 the way back" "$guide" bash "$back" '^git checkout v1\.3\.0$'
is_back

ends_with_result
