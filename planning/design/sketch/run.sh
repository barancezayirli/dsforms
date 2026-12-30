#!/usr/bin/env bash
# Builds the sketch of Formward in a temporary folder and starts it twice:
#   http://127.0.0.1:18093  self-hosted      http://127.0.0.1:18094  hosted
# Sign in with admin / admin. Every screen: http://127.0.0.1:18093/admin/s/all
# Nothing here is product code. Stop it with: planning/design/sketch/run.sh stop
set -euo pipefail
stop() { for p in 18093 18094; do lsof -tiTCP:$p -sTCP:LISTEN | xargs kill 2>/dev/null || true; done; }
if [ "${1:-}" = stop ]; then stop; exit; fi
here=$(cd "$(dirname "$0")" && pwd); root=$(git -C "$here" rev-parse --show-toplevel)
base=092d4715929cca92da9531303aaab437c3536396 # the commit app.patch was made on
for p in 18093 18094; do if lsof -tiTCP:$p -sTCP:LISTEN >/dev/null; then echo "port $p is in use; stop it first" >&2; exit 1; fi; done
out=$(mktemp -d); git -C "$root" archive "$base" | tar x -C "$out"
cd "$out"; git apply "$here/app.patch"; cat "$here/../formward.css" >> static/app.css
cp -R "$here/gen" gen; cp -R "$here/pictures" skimg; mkdir -p sk
(cd gen && for n in 2 3 4 5 6 7 8 9 10; do python3 b$n.py; done && python3 index.py)
go build -o sketch .
start() { # port, database, hosted
  SKETCH_HOSTED=$3 LISTEN_ADDR=127.0.0.1:$1 BASE_URL=http://127.0.0.1:$1 DB_PATH="$out/$2" SECRET_KEY=sketch-only-not-a-real-secret-000 \
    SMTP_HOST=127.0.0.1 SMTP_PORT=1 SMTP_FROM=x@example.com RATE_BURST=100000 RATE_PER_MINUTE=100000 nohup ./sketch > "$2.log" 2>&1 &
  for _ in $(seq 1 60); do curl -sf "http://127.0.0.1:$1/healthz" >/dev/null && { python3 "$here/seed.py" "http://127.0.0.1:$1" "$2"; return; }; sleep .25; done
  echo "port $1 did not start; see $out/$2.log" >&2; exit 1
}
start 18093 self.db ""; start 18094 hosted.db 1
echo "ready in $out: http://127.0.0.1:18093/admin/s/all (admin / admin)"
