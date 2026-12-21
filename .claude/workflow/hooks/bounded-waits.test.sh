#!/bin/bash
# Tests for bounded-waits.sh: which commands it refuses in a project with .claude/workflow.conf, and that it does
# nothing elsewhere. Run: bounded-waits.test.sh
hook="$(cd "$(dirname "$0")" && pwd)/bounded-waits.sh"
fail=0
on="$(mktemp -d)"; git -C "$on" init -q; mkdir -p "$on/.claude"; : > "$on/.claude/workflow.conf"
off="$(mktemp -d)"; git -C "$off" init -q

run() { # <dir> <command> -> exit code
  (cd "$1" && jq -n --arg c "$2" '{tool_input:{command:$c}}' | "$hook" >/dev/null 2>&1); echo $?
}
check() { # <want> <dir> <command>
  got=$(run "$2" "$3")
  [ "$got" = "$1" ] || { echo "FAIL want=$1 got=$got :: $3"; fail=1; }
}

for c in 'until grep -q done /tmp/x.log; do sleep 5; done' \
         'cd /tmp && until [ -f /tmp/ready ]; do sleep 2; done; echo ok' \
         'while ! pgrep -f run-gates.sh >/dev/null; do sleep 20; done' \
         'S=/tmp/s; until grep -q "gates: all" $S/out; do sleep 5; done; tail -50 $S/out' \
         'until curl -s localhost:3000 >/dev/null; do sleep 1; done'; do
  check 2 "$on" "$c"
done
for c in 'deadline=$((SECONDS+600)); until grep -q done /tmp/x.log || [ $SECONDS -ge $deadline ]; do sleep 5; done' \
         'timeout 120 bash -c "until [ -f /tmp/ready ]; do sleep 2; done"' \
         'n=0; until [ -f /tmp/ready ] || [ $n -ge 60 ]; do n=$((n+1)); sleep 2; done' \
         'git commit -m "wait until the run ends; do sleep 5"' \
         'echo "until x; do sleep 5; done"' \
         'sleep 5' 'make fmt' 'git status' 'for i in 1 2 3; do echo $i; done' \
         'go test ./internal/jobs -run "until"'; do
  check 0 "$on" "$c"
done
check 0 "$off" 'until [ -f /tmp/ready ]; do sleep 2; done'

rm -rf "$on" "$off"
[ $fail -eq 0 ] && echo "bounded-waits: all cases pass"
exit $fail
