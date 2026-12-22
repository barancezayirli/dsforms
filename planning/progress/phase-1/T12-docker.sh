#!/bin/bash
# T12 with Docker: the upgrade guide, followed on real installs, forwards and back (GRD-AC15, GRD-R9). What it types is
# taken out of the guide, the README and the deployment page, so a wrong line there fails here.
#
#   planning/progress/phase-1/T12-docker.sh [<commit> [<guide>]]
#       the new version, HEAD when not given; it must be committed. The guide is that commit's docs/upgrading.md
#
# Nothing is pushed or published. The new image is built here, and gets both names under "t12-check-<pid>/" instead of
# ghcr.io/barancezayirli/. "docker pull" and "git pull" of the guide are answered here: they bring the new version.
# The rest runs as it is written, with names, volume and port of this script's own; it removes them at its end, also
# when it fails. Needs docker with Compose 2.24, curl, python3, the tags v1.1.0 and v1.3.0, and the network the first
# time, for the published image of 1.1.0. About a minute once the images are there.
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

# blocks prints the blocks of a page in one language that match a pattern, in the section whose heading matches one.
blocks() {
  python3 -I - "$@" << 'PY'
import re, sys
file, language, section, wanted = sys.argv[1:]
depth, inside, found, block = 0, section == "", [], None
for line in open(file, encoding="utf-8"):
    if block is not None:
        if line.startswith("```"):
            if inside and re.search(wanted, "".join(block), re.M):
                found.append("".join(block))
            block = None
        else:
            block.append(line)
    elif line.startswith("```"):
        block = [] if line.strip() == "```" + language else ["\0"]
    elif section and (title := re.match(r"(#{2,6}) +(.*)", line)):
        level = len(title[1])
        if inside and level <= depth:
            inside, section = False, "$^"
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
export me port new root work docker git
export -f stop source_of
cat > "$work/bin/docker" << 'SH'
#!/bin/bash
# The words of the guide, in the names of this check. A pull brings the new version under both names.
released() { for name in formward dsforms; do "$docker" tag "$me/new" "$me/$name:latest" || exit 1; done; }
words=()
for word in "$@"; do
  case "$word" in
    ghcr.io/barancezayirli/*) word="$me/${word#ghcr.io/barancezayirli/}" ;;
    8080:8080 | 127.0.0.1:8080:8080) word="127.0.0.1:$port:8080" ;;
  esac
  if [ "$1" != compose ]; then
    case "$word" in dsforms | formward | dsforms:/* | formward:/* | *_data:/*) word="$me-$word" ;; esac
  fi
  words+=("$word")
done
case "$1 ${2:-}" in
  "pull "*) released; exec "$docker" image inspect -f 'pulled {{.Id}}' "${words[$((${#words[@]} - 1))]}" ;;
  "compose pull") released; exit 0 ;;
  "run "*) exec "$docker" run --pull=never "${words[@]:1}" ;;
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
# containers and volumes are how many of this check there are.
containers() { docker ps -q --filter "name=^$me[-_]" | wc -l | tr -d ' '; }
volumes() { docker volume ls -q --filter "name=^$me[-_]" | wc -l | tr -d ' '; }
# has_a_copy: the backup made by command holds every message of the earlier version. It is read out of the container.
has_a_copy() {
  local file
  file=$(docker exec "$1" sh -c 'find /data -name "dsforms-backup-*.db"' | head -n 1)
  [ -n "$file" ] || { echo "no backup in /data"; return 1; }
  docker cp "$1:$file" "$work/copy.db" > /dev/null || return 1
  is "$(messages "$work/copy.db")" "$(printf 'just before the upgrade\nwritten before')"
}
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

echo "== 1.1.0 from its README's one command"
earlier
follow "the README of 1.1.0" "$(page v1.1.0 README.md)" bash "" '^docker run '
starts_with_messages
follow "GRD-R9 the copy" "$guide" bash '\bcopy\b' '^docker exec '
check "GRD-R9 the copy holds every message" has_a_copy "$me-dsforms"
follow "GRD-AC15 the upgrade" "$guide" bash 'docker run' '^docker run '
is_upgraded
check "GRD-AC15 one container runs" is "$(containers)" 1
check "GRD-AC15 on the one volume" is "$(volumes)" 1
running=$(docker ps --filter "name=^$me[-_]" --format '{{.Names}}')
check "GRD-D4 the data file has its old name, and there is no other" is "$(data_files "$running")" dsforms.db
follow "GRD-R9 the way back" "$guide" bash '\b(go|going) back\b' '^docker run '
is_back
docker ps -aq --filter "name=^$me[-_]" | xargs docker rm -f > /dev/null
docker volume rm "$me-dsforms_data" > /dev/null || bad "the volume is $me-dsforms_data"

# own_file writes a deployment page's Compose file, as an owner has it: without a mail server, for this address.
own_file() {
  blocks "$(page "$1" docs/deployment.md)" yaml "" '^    image: ' > "$work/page.yml" || { bad "docs/deployment.md of $1 has a Compose file"; exit 1; }
  sed -e "s|ghcr.io/barancezayirli/|$me/|" -e "s|BASE_URL=.*|BASE_URL=$site|" -e '/SMTP_/d' "$work/page.yml" > docker-compose.yml
}
backups='    environment:
      BACKUP_LOCAL_DIR: /data/backups
'
for file in "its own file and the old image name" "our new file"; do
  echo "== 1.1.0 with Compose, upgraded with $file"
  earlier
  own_file v1.1.0
  here "$backups"
  up
  starts_with_messages
  follow "GRD-R9 the copy" "$guide" bash '\bcopy\b' '^docker compose exec '
  check "GRD-R9 the copy holds every message" has_a_copy "$me-dsforms-1"
  if [ "$file" = "our new file" ]; then
    own_file "$new"
    check "GRD-R7 our new file has the new image name" grep -q "image: $me/formward:latest" docker-compose.yml
  fi
  follow "GRD-AC15 the upgrade" "$guide" bash 'compose.*image|image.*compose' '^docker compose pull'
  is_upgraded
  check "GRD-AC15 one container runs" is "$(containers)" 1
  check "GRD-AC15 on the same volume" is "$(volumes)" 1
  check "GRD-D4 the data file has its old name, and there is no other" is "$(data_files "$me-dsforms-1")" dsforms.db
  sed -i.bak "s|image: $me/.*|image: $me/dsforms:1.1.0|" docker-compose.yml
  follow "GRD-R9 the way back" "$guide" bash '\b(go|going) back\b' '^docker compose up -d( dsforms)?$'
  is_back
  docker compose down --volumes --timeout 1 > /dev/null 2>&1
done

echo "== 1.3.0 built from its source"
printf 'SECRET_KEY=only-for-this-check-0123456789abcdef\nBASE_URL=%s\nBACKUP_LOCAL_DIR=/data/backups\n' "$site" > .env
source_of v1.3.0
here
up
images="$(docker image inspect -f '{{.Id}}' "$me-dsforms")"
starts_with_messages
follow "GRD-R9 the copy" "$guide" bash '\bcopy\b' '^docker compose exec '
check "GRD-R9 the copy holds every message" has_a_copy "$me-dsforms-1"
follow "GRD-AC15 the upgrade" "$guide" bash '\bsource\b' '^docker compose up -d --build'
is_upgraded
check "GRD-AC15 one container runs" is "$(containers)" 1
follow "GRD-R9 the way back" "$guide" bash '\b(go|going) back\b' '^git checkout v1\.3\.0$'
is_back

ends_with_result
