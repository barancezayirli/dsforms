#!/bin/bash
# Tests for quiet-gates.sh: which commands it refuses in a project with .claude/workflow.conf, and that it does
# nothing elsewhere. Run: quiet-gates.test.sh
hook="$(cd "$(dirname "$0")" && pwd)/quiet-gates.sh"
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

for c in 'go test ./...' 'go test -race ./...' 'go test -race -count=1 ./...' 'make test' 'make test-changed' 'make test-full' \
         'make e2e' 'make cover' 'npx playwright test' 'cd x && make test-full'; do
  check 2 "$on" "$c"
done
for c in 'make test-full > /tmp/g.log 2>&1; tail -40 /tmp/g.log' 'make test | tail -40' 'go test ./... | grep FAIL' \
         'npx playwright test e2e/a.spec.ts --reporter=line' \
         'make e2e # full-output' 'make fmt' 'go test ./internal/store -run TestMerge' 'go test ./internal/screen/...' \
         'git status'; do
  check 0 "$on" "$c"
done
check 0 "$off" 'make test-full'
check 0 "$off" 'go test ./...'

rm -rf "$on" "$off"
[ $fail -eq 0 ] && echo "quiet-gates: all cases pass"
exit $fail
