#!/bin/bash
# Red first: run one narrow test command and record its red or green run, so a commit can show the
# test failed before the code was written. hooks/red-first.sh reads the record before a commit of source.
#   tdd.sh red -- <test command>     the test must fail on its assertion; recorded as red
#   tdd.sh green -- <test command>   the same command must pass; recorded as green
# Runs from the repo root. The command's output goes to a log; only its tail and the verdict are printed.
# A red is refused when the run passed, failed to build (`tdd_build_error=` in .claude/workflow.conf replaces the
# default words), or ran no tests (`tdd_no_tests=`). A green is refused when it failed or ran no tests.
# The record is `<git dir>/workflow-tdd.log`, one tab-separated line per run: kind, short HEAD sha, branch, command.
# Exit: 0 recorded, 1 refused, 2 bad arguments.
kind=${1:-}
case "$kind" in red|green) ;; *) echo "tdd: usage: tdd.sh red|green -- <test command>" >&2; exit 2 ;; esac
shift
[ "${1:-}" = "--" ] && shift
[ $# -gt 0 ] || { echo "tdd: no test command after --" >&2; exit 2; }
# One argument is a shell command line (run with bash -c); several are the command and its arguments, run as given,
# so a filter such as -E 'test(a) | test(b)' keeps its quoting. Both are recorded as one line.
if [ $# -eq 1 ]; then cmd="$1"; else cmd=$(printf '%q ' "$@"); cmd=${cmd% }; fi

root=$(git rev-parse --show-toplevel 2>/dev/null || pwd)
conf="$root/.claude/workflow.conf"
setting() { sed -n "s/^$1=//p" "$conf" 2>/dev/null | head -n1; }
build_error=$(setting tdd_build_error)
[ -n "$build_error" ] || build_error='error\[E[0-9]{4}\]|could not compile|error TS[0-9]+|SyntaxError|ModuleNotFoundError|ImportError|Cannot find module|Failed to resolve import|\[build failed\]|cannot find package|undefined: '
no_tests=$(setting tdd_no_tests)
[ -n "$no_tests" ] || no_tests='no tests to run|No test files found|No tests found|collected 0 items|(^|[^0-9])ran 0 tests|(^|[^0-9])0 tests run|testing: warning: no tests|Tests +[0-9]+ skipped \(|Test Files +[0-9]+ skipped \(|did not match any packages'

logs="${TMPDIR:-/tmp}/workflow-tdd"
mkdir -p "$logs"
log="$logs/$(basename "$root")-$(date +%Y%m%d-%H%M%S)-$$.log"
if [ $# -eq 1 ]; then
  (cd "$root" && bash -c "$1") > "$log" 2>&1
else
  (cd "$root" && "$@") > "$log" 2>&1
fi
status=$?
tail -n 30 "$log"
echo "---"

refuse() { echo "tdd: $kind not recorded: $1"; echo "log: $log"; exit 1; }
if grep -Eq -- "$no_tests" "$log"; then refuse "the run found no tests; name the test the change needs"; fi
if [ "$kind" = red ]; then
  [ $status -ne 0 ] || refuse "the test passed before the change, so it checks nothing yet"
  if grep -Eq -- "$build_error" "$log"; then
    refuse "it failed to build, not on its assertion; add the stub the test needs, then run red again"
  fi
  if [ $status -eq 126 ] || [ $status -eq 127 ] ||
    grep -Eq -- 'syntax error near unexpected token|unexpected EOF while looking for|: command not found' "$log"; then
    refuse "the shell couldn't run the command, so no test failed; quote the filter or pass the command's words as arguments"
  fi
  if grep -Eq -- 'could not determine executable to run|ERR_PNPM_RECURSIVE_EXEC_FIRST_FAIL|Command ".*" not found|Missing script: ' "$log"; then
    refuse "the test runner wasn't found from the repository root; run it where it is installed (e.g. sh -c 'cd <package> && npx <runner> …')"
  fi
else
  [ $status -eq 0 ] || refuse "the test failed (exit $status)"
fi

record="$(git -C "$root" rev-parse --absolute-git-dir 2>/dev/null)/workflow-tdd.log"
sha=$(git -C "$root" rev-parse --short HEAD 2>/dev/null || echo none)
branch=$(git -C "$root" branch --show-current 2>/dev/null)
printf '%s\t%s\t%s\t%s\n' "$kind" "$sha" "${branch:-detached}" "$cmd" >> "$record"
echo "tdd: $kind recorded at $sha"
