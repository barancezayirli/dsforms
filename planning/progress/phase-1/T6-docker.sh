#!/bin/bash
# T6 with Docker: a real 1.3.0 install, upgraded in place with our Compose file, and the commands its owner has in a
# schedule. What can be tested without Docker is in datafile_test.go and commands_test.go.
#
#   planning/progress/phase-1/T6-docker.sh [<commit>]      the new version, HEAD when not given; it must be committed
#
# It makes a project, containers, images and a volume that start with "t6-check-", a temporary folder and port 18096,
# and removes them at its end, also when it fails. Needs docker with Compose 2.24, curl, python3 and the tag v1.3.0.
# Exit: 0 every check passed, 1 one failed, 2 it could not run.
set -u
root=$(git -C "$(dirname "$0")" rev-parse --show-toplevel) || exit 2
new=$(git -C "$root" rev-parse --verify "${1:-HEAD}^{commit}") || exit 2
port=18096
site="http://127.0.0.1:$port"
me="t6-check-$$"
export COMPOSE_PROJECT_NAME="$me" COMPOSE_FILE=docker-compose.yml:here.yml

fail=0
ok() { echo "ok    $*"; }
bad() { echo "FAIL  $*"; fail=1; }
check() { local what=$1; shift; if "$@"; then ok "$what"; else bad "$what"; fi; }
stop() { echo "T6-docker: $*" >&2; exit 2; }

for tool in docker curl python3; do command -v "$tool" > /dev/null || stop "$tool is not here"; done
git -C "$root" rev-parse --verify -q 'v1.3.0^{commit}' > /dev/null || stop "the tag v1.3.0 is not here: git fetch --tags"
docker info > /dev/null 2>&1 || stop "docker does not answer"
if curl -s -o /dev/null --max-time 5 "$site"; then stop "something else answers on port $port"; fi

work=$(mktemp -d "${TMPDIR:-/tmp}/t6-check.XXXXXX") || exit 2
install="$work/install"
mkdir -p "$install/data"
images=""
cleanup() {
  code=$?
  cd "$install" 2> /dev/null && docker compose down --volumes --remove-orphans --timeout 1 > /dev/null 2>&1
  docker ps -aq --filter "name=^$me" | xargs docker rm -f > /dev/null 2>&1
  # On Linux the container's files belong to root.
  docker run --rm -v "$work:/work" alpine:3.19 sh -c 'rm -rf /work/install/data' > /dev/null 2>&1
  docker volume rm "$me-new" > /dev/null 2>&1
  for image in $images "$me-dsforms"; do docker image rm -f "$image" > /dev/null 2>&1; done
  cd / && rm -rf "$work"
  exit "$code"
}
trap cleanup EXIT
trap 'exit 2' INT TERM
cd "$install" || exit 2

# source_of puts one version's files in the install's folder, as `git pull` would; data/ and .env stay.
source_of() {
  find . -mindepth 1 -maxdepth 1 ! -name data ! -name .env ! -name here.yml -exec rm -rf {} +
  git -C "$root" archive "$1" | tar xf - || stop "could not read $1"
}
# here writes the one thing that differs from the owner's: the port. More lines for the service can be given.
here() { printf 'services:\n  dsforms:\n    ports: !override ["127.0.0.1:%s:8080"]\n%s' "$port" "${1:-}" > here.yml; }
up() { docker compose up -d --build > "$work/up.log" 2>&1 || { tail -n 30 "$work/up.log"; bad "docker compose up"; exit 1; }; }
# serving waits until the server answers, for a minute at most.
serving() {
  local last="" end=$((SECONDS + 60))
  while [ $SECONDS -lt $end ]; do
    last=$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 "$site/healthz")
    [ "$last" = 200 ] && return 0
    sleep 0.2
  done
  echo "waited a minute for $site/healthz to answer 200, last: $last"
  docker compose logs --tail 30
  return 1
}
# ends runs words in a new container until it ends, for a minute at most; what it says is in $said, its code in $ended.
ends() {
  local end=$((SECONDS + 60)) state=""
  docker compose run -d --no-deps --name "$me-once" dsforms "$@" > /dev/null 2>&1
  while [ $SECONDS -lt $end ]; do
    state=$(docker inspect -f '{{.State.Status}}' "$me-once" 2> /dev/null)
    [ "$state" = exited ] && break
    sleep 0.2
  done
  said=$(docker logs "$me-once" 2>&1)
  ended=$(docker inspect -f '{{.State.ExitCode}}' "$me-once" 2> /dev/null)
  [ "$state" = exited ] || { ended=0; said="still $state after a minute: $said"; }
  docker rm -f "$me-once" > /dev/null 2>&1
}
login() {
  rm -f "$work/jar"
  curl -s -o /dev/null -w '%{redirect_url}' -c "$work/jar" --data-urlencode "username=$1" --data-urlencode "password=$2" "$site/admin/login"
}
signs_in() { case "$(login "$1" "$2")" in */admin/forms) return 0 ;; *) return 1 ;; esac; }
write() { curl -s -o /dev/null -w '%{http_code}' -H 'Accept: application/json' --data-urlencode "message=$1" "$site/f/$form"; }
stored() { [ "$(write "$1")" = 200 ]; }
# shown opens every message the form's page leads to and looks for the text.
shown() {
  local path
  for path in $(curl -s -b "$work/jar" "$site/admin/forms/$form" | grep -oE "/admin/forms/$form/submissions/[0-9a-f-]{36}" | sort -u); do
    curl -s -b "$work/jar" "$site$path" | grep -qF "$1" && return 0
  done
  return 1
}
# messages prints the texts a database file holds.
messages() {
  python3 -I - "$1" << 'PY'
import json, sqlite3, sys
db = sqlite3.connect(f"file:{sys.argv[1]}?immutable=1", uri=True)
assert db.execute("PRAGMA integrity_check").fetchone()[0] == "ok"
print("\n".join(sorted(json.loads(row[0])["message"] for row in db.execute("SELECT data FROM submissions"))))
PY
}
files() { (cd data && find . -type f -exec cksum {} + | sort -k3); }
# inside changes files in /data from a container. A change made on the computer can stay unseen in a new container for
# a while: seen with OrbStack, where a removed file was still found by its name.
inside() { docker run --rm -v "$install/data:/data" -w /data alpine:3.19 sh -c "$1" || bad "$1"; }
is() { [ "$1" = "$2" ] || { printf 'got:\n%s\nwant:\n%s\n' "$1" "$2"; return 1; }; }
has() { case "$1" in *"$2"*) return 0 ;; *) printf 'got:\n%s\nwant in it: %s\n' "$1" "$2"; return 1 ;; esac; }
# refused: it ended with 1 and said why in words for a person.
refused() {
  case "${ended:-0} $said" in
    1\ *panic* | 1\ *goroutine\ *) ;;
    1\ ?*) return 0 ;;
  esac
  printf 'ended with %s:\n%s\n' "$ended" "$said"
  return 1
}

echo "== a 1.3.0 install, with the settings of its guide"
cat > .env << ENV
SECRET_KEY=only-for-this-check-0123456789abcdef
BASE_URL=$site
BACKUP_LOCAL_DIR=/data/backups
ENV
source_of v1.3.0
here
up
images="$(docker image inspect -f '{{.Id}}' "$me-dsforms")"
serving || exit 1
docker compose exec dsforms ./dsforms user add alice secretpassword < /dev/null || bad "1.3.0 adds a person"
check "1.3.0: signs in" signs_in admin admin
form=$(curl -s -o /dev/null -w '%{redirect_url}' -b "$work/jar" --data-urlencode "name=Contact" "$site/admin/forms/new" | sed -E 's|.*/admin/forms/([^/]+)/edit$|\1|')
check "1.3.0: takes a message" stored "written in 1.3.0"
check "1.3.0: takes its last message" stored "just before the upgrade"

echo "== upgraded in place, with our Compose file"
source_of "$new"
up
serving || exit 1
check "GRD-D12 one container runs, the upgraded one" is "$(docker ps -q --filter "label=com.docker.compose.project=$me" | wc -l | tr -d ' ')" 1
check "GRD-AC7 the same person signs in" signs_in alice secretpassword
check "GRD-AC7 the first message is shown" shown "written in 1.3.0"
check "GRD-AC7 the last message is shown" shown "just before the upgrade"
check "GRD-D4 the data file has its old name" test -s data/dsforms.db
check "GRD-AC7 there is none under the new name" test ! -e data/formward.db

echo "== the lines of the 1.3.0 guide, word for word"
stored "after the upgrade" || bad "takes a message"
docker compose exec dsforms ./dsforms backup create < /dev/null
check "GRD-AC11 the backup line ends well" test $? -eq 0
backup=$(find data/backups -name 'dsforms-backup-*.db')
check "GRD-D13 GRD-AC11 one backup, with the old start of its name" is "$(printf '%s\n' "$backup" | grep -c .)" 1
check "GRD-AC11 the backup opens and holds every message" is "$(messages "$backup")" "$(printf 'after the upgrade\njust before the upgrade\nwritten in 1.3.0')"
list=$(docker compose exec dsforms ./dsforms user list < /dev/null)
check "GRD-R6 the people are listed" has "$list" alice
docker compose exec dsforms ./dsforms user set-password alice another-passphrase < /dev/null
check "GRD-R6 a password set by command signs in" signs_in alice another-passphrase

echo "== a container whose own start command is the old name"
for command in './dsforms' '["./dsforms"]' '/app/dsforms'; do
  here "    command: $command
"
  up
  if serving; then ok "GRD-R6 starts with command: $command"; else bad "GRD-R6 starts with command: $command"; fi
done
here

echo "== a backup folder on another disk"
docker compose down --timeout 1 > /dev/null 2>&1
# made_in runs the guide's line with a backup folder of this size, and lists what is left in it.
made_in() {
  here "    tmpfs: [\"/disk:size=$1\"]
    environment:
      BACKUP_LOCAL_DIR: /disk
"
  ends sh -c './dsforms backup create; code=$?; ls -l /disk | grep -v ^total | sed "s/^/left: /"; exit $code'
}
made_in 64m
check "GRD-AC11 the backup line ends well" is "$ended" 0
check "GRD-AC11 one backup, which others can read as before" is \
  "$(printf '%s\n' "$said" | sed -nE 's/^left: ([-rwx]+) .* (dsforms-backup-).*/\1 \2/p')" "-rw-r--r-- dsforms-backup-"
made_in 64k
check "GRD-AC11 a disk that is full fails the line" refused
check "GRD-AC11 it leaves nothing there" is "$(printf '%s\n' "$said" | grep '^left: ')" ""
here

echo "== refusals, with the image's own /data"
for words in "./dsforms backupp create" "./formward serve"; do
  before=$(files)
  # shellcheck disable=SC2086 # these are words
  ends $words
  check "GRD-R6 a wrong command fails and starts no server: $words" refused
  check "GRD-R6 it changes nothing: $words" is "$(files)" "$before"
done
inside "cp dsforms.db formward.db"
before=$(files)
for words in "./formward" "./dsforms user list" "./dsforms backup create"; do
  # shellcheck disable=SC2086
  ends $words
  check "GRD-AC9 both files, refused: $words" refused
  check "GRD-AC9 it says how to choose: $words" has "$said" "Found both /data/dsforms.db and /data/formward.db. Set DB_PATH to the one to use."
done
check "GRD-AC9 nothing changed" is "$(files)" "$before"
inside "rm formward.db"

# A log the forced stop left belongs to the file beside it, so it moves with it and back.
inside 'for part in "" -wal -shm; do [ ! -e "dsforms.db$part" ] || mv "dsforms.db$part" "dsforms.db.rollback$part"; done'
before=$(files)
ends ./formward
check "GRD-AC10 only the parked copy, refused" refused
check "GRD-AC10 it names the parked copy" has "$said" "/data/dsforms.db.rollback"
check "GRD-AC10 nothing changed" is "$(files)" "$before"
inside 'for part in "" -wal -shm; do [ ! -e "dsforms.db.rollback$part" ] || mv "dsforms.db.rollback$part" "dsforms.db$part"; done'
up
serving || exit 1
check "GRD-AC10 moved back, the person signs in" signs_in alice another-passphrase
check "GRD-AC10 moved back, the messages are shown" shown "just before the upgrade"
docker compose down --timeout 1 > /dev/null 2>&1

echo "== a new install on an empty volume"
docker run -d --name "$me-new" -p "127.0.0.1:$port:8080" -e SECRET_KEY=only-for-this-check-0123456789abcdef -e BASE_URL="$site" \
  -v "$me-new:/data" "$me-dsforms" > /dev/null || bad "the new install starts"
serving || exit 1
check "GRD-AC8 its data file has the new name, and there is no other" is \
  "$(docker exec "$me-new" sh -c 'ls /data' | grep -v -e '-wal$' -e '-shm$')" formward.db

echo "== the Compose files"
check "GRD-D12 the development file adds only the mail server" is \
  "$(COMPOSE_FILE=docker-compose.yml:docker-compose.dev.yml docker compose config --services | sort | tr '\n' ' ')" "dsforms mailpit "

echo
if [ $fail -eq 0 ]; then echo "T6-docker: every check passed"; else echo "T6-docker: FAILED"; fi
exit $fail
