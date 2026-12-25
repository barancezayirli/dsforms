#!/bin/bash
# The workflow's own tests: the Go tool (format, vet, tests), the hooks and the scripts. The parts share nothing, so
# they run side by side; each one's output is printed whole, in order.
#   self-test.sh                every test
#   self-test.sh --if-changed   only when the branch changed the workflow since WORKFLOW_BASE (run-gates.sh sets it);
#                               says so when it skips
cd "$(git rev-parse --show-toplevel)" || exit 1
if [ "${1:-}" = --if-changed ]; then
  [ -n "${WORKFLOW_BASE:-}" ] || { echo "self-test: --if-changed needs WORKFLOW_BASE" >&2; exit 2; }
  names=$(git diff --name-only "$WORKFLOW_BASE" -- && git ls-files --others --exclude-standard) || exit 1
  if ! printf '%s\n' "$names" | grep -Eq '^\.claude/(workflow/(hooks|scripts|tool)/|workflow\.conf$|guard-main\.cases$|settings\.json$)'; then
    echo "self-test: skipped, the change touches none of the workflow's hooks, scripts, tool or settings"
    exit 0
  fi
fi
unformatted() { local out; out=$("$(go env GOROOT)/bin/gofmt" -l .claude/workflow/tool) && [ -z "$out" ] || { echo "$out"; return 1; }; }
tool() { env -u GOFLAGS -u GOCOVERDIR GOWORK=off go "$1" -C .claude/workflow/tool "${@:2}" ./...; }
out=$(mktemp -d) || exit 1
trap 'rm -rf "$out"' EXIT
names=() pids=()
step() { # <name> <command…>: starts it, its output to a file of its own
  local i=${#names[@]}; names+=("$1"); shift
  "$@" > "$out/$i" 2>&1 & pids+=($!)
}
step "tool format" unformatted
step "tool vet" tool vet
step "tool tests" tool test
step "settings.json" jq empty .claude/settings.json
for t in .claude/workflow/hooks/*.test.sh .claude/workflow/scripts/*.test.sh; do step "$(basename "$t")" bash "$t"; done
failed=0
for i in "${!names[@]}"; do
  if wait "${pids[$i]}"; then echo "ok   ${names[$i]}"; else echo "FAIL ${names[$i]}"; failed=1; fi
  sed 's/^/       /' "$out/$i"
done
exit $failed
