#!/usr/bin/env bash
# Tests for guard-main.sh against one project: which tool calls it lets through on `main`, and which it blocks.
# Run: guard-main.test.sh <repo>   (default: the repository of the working directory).
# The project's own cases are `<repo>/.claude/guard-main.cases`, sourced below.
# Each case feeds the hook the JSON a tool call gives it (a description included, as Claude Code sends), with the
# branch as the hook's first argument.

set -uo pipefail

hook="$(cd "$(dirname "$0")" && pwd)/guard-main.sh"
# The hook reads the repository from its working directory: run from the project's.
cd "${1:-.}" || exit 1
repo="$(git rev-parse --show-toplevel)" || exit 1
cd "$repo" || exit 1
if ! grep -q '^guard_dirs=' "$repo/.claude/workflow.conf" 2>/dev/null; then
  echo "guard-main: skipped, $repo has no guard_dirs= in .claude/workflow.conf"
  exit 0
fi
if [ ! -f "$repo/.claude/guard-main.cases" ]; then
  echo "FAIL: no .claude/guard-main.cases, so nothing tests this project's paths"
  exit 1
fi
failed=0

# The hook's input for a Bash command, and a description: backslashes, quotes and line breaks escaped as JSON escapes
# them.
bash_call() {
  local command description="${2:-Run a command}"
  command="$(printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' -e 's/	/\\t/g' | awk 'BEGIN{ORS="\\n"} {print}' | sed 's/\\n$//')"
  printf '{"session_id":"s","tool_name":"Bash","tool_input":{"command":"%s","description":"%s"},"tool_use_id":"t"}' \
    "$command" "$description"
}

# The hook's input for an edit of `path`, absolute as Claude Code sends it (`notebook_path` for NotebookEdit).
edit_call() {
  local key=file_path
  [ "$1" = NotebookEdit ] && key=notebook_path
  printf '{"tool_name":"%s","tool_input":{"%s":"%s/%s","content":"x"}}' "$1" "$key" "$repo" "$2"
}

# expect <exit code> <branch> <what> <json>. A block must say so ("Blocked: …"), so a crash that exits 2 isn't one.
expect() {
  local want="$1" branch="$2" what="$3" input="$4" got said
  said="$(printf '%s' "$input" | "$hook" "$branch" 2>&1 >/dev/null)"
  got=$?
  if [ "$got" != "$want" ]; then
    echo "FAIL on $branch: $what (wanted $want, got $got: $said)"
    failed=1
  elif [ "$want" = 2 ] && [ "${said#Blocked: }" = "$said" ]; then
    echo "FAIL on $branch: $what (exited 2 without saying Blocked: $said)"
    failed=1
  fi
}
pass() { expect 0 main "$1" "$2"; }
block() { expect 2 main "$1" "$2"; }

# Docs stay editable on main.
pass "Write of a doc" "$(edit_call Write docs/notes.md)"

# On a slice branch nothing is blocked.
expect 0 phase-2/x "a redirect into internal, on a branch" "$(bash_call 'cat > internal/x.go')"
expect 0 phase-2/x "Write into internal, on a branch" "$(edit_call Write internal/a.go)"

# The project's own cases.
if [ -f "$repo/.claude/guard-main.cases" ]; then
  # shellcheck source=/dev/null
  . "$repo/.claude/guard-main.cases"
fi

# A call that works in more than one checkout is judged in each it works in.
other="$(mktemp -d)"; git -C "$other" init -q -b main
guarded="$(mktemp -d)"; git -C "$guarded" init -q -b main; mkdir -p "$guarded/.claude"; cp .claude/workflow.conf "$guarded/.claude/"
pass "a write in a repository that isn't guarded" "$(bash_call "cd $other && rm -rf internal/x")"
pass "git in another repository alone" "$(bash_call "git -C $other rm internal/x.go")"
pass "git twice in another repository" "$(bash_call "git -C $other add internal/x && git -C $other rm internal/y")"
block "git elsewhere, then a write here" "$(bash_call "git -C $other status && rm -rf internal/x")"
block "git elsewhere, then a redirect here" "$(bash_call "git -C $other log; echo x > internal/x.go")"
block "git elsewhere, redirected here" "$(bash_call "git -C $other log > internal/x.go")"
block "moved elsewhere and back with cd -" "$(bash_call "cd $other && true; cd - && rm internal/x.go")"
block "moved elsewhere and back with popd" "$(bash_call "pushd $other; popd; rm internal/x.go")"
block "moved elsewhere in a subshell, then a write here" "$(bash_call "(cd $other && ls); rm internal/x.go")"
block "moved elsewhere, then to a folder that can't be read" "$(bash_call "cd $other && cd \"\$D\" && rm internal/x.go")"
block "moved elsewhere and back by path" "$(bash_call "cd $other && cd $repo && rm internal/x.go")"
block "a write in a guarded repository" "$(bash_call "cd $guarded && rm internal/x.go")"
expect 2 phase-2/x "a write in a guarded repository on main, from a branch" "$(bash_call "true; cd $guarded && rm internal/x.go")"
expect 2 phase-2/x "git settings in front of a removal in a checkout on main" "$(bash_call "GIT_CONFIG_COUNT=0 git -C $guarded rm internal/x.go")"
expect 2 phase-2/x "another git folder named for a removal in a checkout on main" "$(bash_call "GIT_DIR=$guarded/.git git -C $guarded rm internal/x.go")"
expect 2 phase-2/x "an option that names the git folder of a checkout on main" "$(bash_call "git -C $guarded --git-dir=$guarded/.git rm internal/x.go")"
expect 0 phase-2/x "a write elsewhere, after git in a guarded repository" "$(bash_call "git -C $guarded status; cd $other && rm x.go")"
# What only redirects, or moves and redirects, is judged where it stands.
block "a redirect with no command" "$(bash_call '> internal/x.go')"
block "an assignment that redirects" "$(bash_call 'X=1 > internal/x.go')"
block "a cd that redirects" "$(bash_call "cd $other > internal/x.go")"
block "a cd that redirects, then git elsewhere" "$(bash_call "cd $other > internal/x.go; git -C $other status")"
block "a pushd that redirects, then git elsewhere" "$(bash_call "git -C $other status; pushd $other >> internal/x.go")"
block "an eval that redirects, then git elsewhere" "$(bash_call "git -C $other status; eval 'git -C $other log' > internal/x.go")"
# A cd that may not happen, or may not last, leaves this checkout in play.
block "a cd to a folder that isn't there" "$(bash_call 'cd /no/such/folder; rm internal/x.go')"
block "a cd in a pipeline" "$(bash_call "cd $other | cat; rm internal/x.go")"
block "a cd in the background" "$(bash_call "cd $other & rm internal/x.go")"
block "a cd after a failed command" "$(bash_call "false && cd $other; rm internal/x.go")"
block "a cd after ||" "$(bash_call "true || cd $other; rm internal/x.go")"
block "a cd in an if" "$(bash_call "if false; then cd $other; fi; rm internal/x.go")"
block "a cd in a condition" "$(bash_call "if ! cd $other; then :; fi; rm internal/x.go")"
block "a cd in a loop" "$(bash_call "for f in; do cd $other; done; rm internal/x.go")"
block "a cd in a function" "$(bash_call "f() { cd $other; }; rm internal/x.go")"
block "a cd in a named function" "$(bash_call "function f { cd $other; }; rm internal/x.go")"
block "a cd in a case" "$(bash_call "case x in y) cd $other;; esac; rm internal/x.go")"
block "a cd in a block that is piped" "$(bash_call "{ cd $other; } | cat; rm internal/x.go")"
expect 2 phase-2/x "a cd that may happen, into a guarded repository on main" "$(bash_call "true && cd $guarded && rm internal/x.go")"
expect 2 phase-2/x "a relative cd after one that may happen" "$(bash_call "true && cd $(dirname "$guarded"); cd $(basename "$guarded") && rm internal/x.go")"
pass "a certain cd after one that may fail" "$(bash_call "cd /no/such/folder; cd $other; rm internal/x.go")"
pass "a certain cd with a message on failure" "$(bash_call "cd $other || exit 1; rm internal/x.go")"
pass "a certain cd on a second line" "$(bash_call "X=1
cd $other
rm internal/x.go")"
rm -rf "$other" "$guarded"

# A repository without guard_dirs= is not guarded, and outside a repository nothing is blocked.
bare="$(mktemp -d)"
git -C "$bare" init -q
( cd "$bare" && printf '%s' "$(edit_call Write internal/a.go)" | "$hook" main >/dev/null 2>&1 ) \
  || { echo "FAIL: a repository without workflow.conf was guarded"; failed=1; }
rm -rf "$bare"
nogit="$(mktemp -d)"
( cd "$nogit" && printf '%s' "$(bash_call 'rm -rf internal')" | "$hook" main >/dev/null 2>&1 ) \
  || { echo "FAIL: a folder outside git was guarded"; failed=1; }
rm -rf "$nogit"

if [ "$failed" = 0 ]; then
  echo "guard-main: all cases pass for $repo"
fi
exit "$failed"
