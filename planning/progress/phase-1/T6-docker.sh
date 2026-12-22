#!/bin/bash
# T6 with Docker: a real 1.3.0 install, upgraded in place with our Compose file, and the commands its owner has in a
# schedule. What can be tested without Docker is in datafile_test.go and commands_test.go.
#
#   planning/progress/phase-1/T6-docker.sh [<commit>]      the new version, HEAD when not given; it must be committed
#
# It makes a project, containers, images and a volume that start with "t6-check-", a temporary folder and port 18096,
# and removes them at its end, also when it fails. Needs docker with Compose 2.24, curl, python3 and the tag v1.3.0.
# Exit: 0 every check passed, 1 one failed, 2 it could not run.
# The parts it shares with T12-docker.sh are in docker-parts.sh.
set -u
me="t6-check-$$" port=18096 new=${1:-HEAD}
. "$(dirname "$0")/docker-parts.sh"
needs v1.3.0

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
files() { (cd data && find . -type f -exec cksum {} + | sort -k3); }
# inside changes files in /data from a container. A change made on the computer can stay unseen in a new container for
# a while: seen with OrbStack, where a removed file was still found by its name.
inside() { docker run --rm -v "$install/data:/data" -w /data alpine:3.19 sh -c "$1" || bad "$1"; }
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
makes_a_form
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

ends_with_result
