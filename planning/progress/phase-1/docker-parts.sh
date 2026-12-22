#!/bin/bash
# What the scripts that upgrade an install with Docker share: T6-docker.sh and T12-docker.sh read this file.
# They set, before that:
#   me      the start of every name they make, "t6-check-<pid>"
#   port    the port of this computer the install answers on
#   new     the commit that is the new version
# It checks what it needs, makes a temporary folder with an empty install in it, goes there, and removes everything
# named after $me at the end, also when the script fails.
root=$(git -C "$(dirname "$0")" rev-parse --show-toplevel) || exit 2
new=$(git -C "$root" rev-parse --verify "$new^{commit}") || exit 2
site="http://127.0.0.1:$port"
export COMPOSE_PROJECT_NAME="$me" COMPOSE_FILE=docker-compose.yml:here.yml

fail=0
ok() { echo "ok    $*"; }
bad() { echo "FAIL  $*"; fail=1; }
check() { local what=$1; shift; if "$@"; then ok "$what"; else bad "$what"; fi; }
stop() { echo "$(basename "$0" .sh): $*" >&2; exit 2; }

for tool in docker curl python3; do command -v "$tool" > /dev/null || stop "$tool is not here"; done
docker info > /dev/null 2>&1 || stop "docker does not answer"
if curl -s -o /dev/null --max-time 5 "$site"; then stop "something else answers on port $port"; fi
# needs stops unless these tags are here.
needs() { for tag in "$@"; do git -C "$root" rev-parse --verify -q "$tag^{commit}" > /dev/null || stop "the tag $tag is not here: git fetch --tags"; done; }

work=$(mktemp -d "${TMPDIR:-/tmp}/t-check.XXXXXX") || exit 2
install="$work/install"
mkdir -p "$install/data"
images="" # ids of images the script made, beside the ones named after $me
cleanup() {
  code=$?
  cd "$install" 2> /dev/null && docker compose down --volumes --remove-orphans --timeout 1 > /dev/null 2>&1
  docker ps -aq --filter "name=^$me[-_]" | xargs docker rm -f -v > /dev/null 2>&1
  # On Linux the container's files belong to root.
  docker run --rm -v "$work:/work" alpine:3.19 sh -c 'rm -rf /work/install/data /work/folder' > /dev/null 2>&1
  docker volume ls -q --filter "name=^$me[-_]" | xargs docker volume rm > /dev/null 2>&1
  for image in $images $(docker image ls --format '{{.Repository}}:{{.Tag}}' | grep "^$me[-_/]"); do docker image rm -f "$image" > /dev/null 2>&1; done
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
is() { [ "$1" = "$2" ] || { printf 'got:\n%s\nwant:\n%s\n' "$1" "$2"; return 1; }; }
has() { case "$1" in *"$2"*) return 0 ;; *) printf 'got:\n%s\nwant in it: %s\n' "$1" "$2"; return 1 ;; esac; }
# makes_a_form makes the form Contact, and puts its id in $form.
makes_a_form() {
  form=$(curl -s -o /dev/null -w '%{redirect_url}' -b "$work/jar" --data-urlencode "name=Contact" "$site/admin/forms/new" | sed -E 's|.*/admin/forms/([^/]+)/edit$|\1|')
}
# ends_with_result prints the last line, and is the script's exit code.
ends_with_result() {
  echo
  if [ $fail -eq 0 ]; then echo "$(basename "$0" .sh): every check passed"; else echo "$(basename "$0" .sh): FAILED"; fi
  exit $fail
}
