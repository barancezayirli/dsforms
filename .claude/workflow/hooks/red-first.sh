#!/bin/bash
# PreToolUse(Bash) hook: refuse a commit of source with no red run since the last commit.
# A project opts in with `tdd_src=` (an ERE of source paths) in .claude/workflow.conf; `tdd_tests=` optionally marks
# test paths inside it that need no red run, and `tdd_style=` style- and measurement-only ones. Anywhere else the
# hook does nothing.
# A commit that changes a `tdd_src` path needs, at the current HEAD, a red run of a test command followed by a green
# run of the same command (scripts/tdd.sh records both in `<git dir>/workflow-tdd.log`). A change with no new
# behaviour (generated code, a rename, a refactor its tests already cover) says why in its message:
# `No-red: <reason>`; reviewers read every one.
# The files are the staged ones, the paths after ` -- `, and every changed file for `-a`/`--all`. Quoted text (the
# message) is never read as paths or flags. A commit that names its checkout, with `git -C <dir> commit` or after
# `cd <dir> &&` at the start, is judged there: that checkout's conf, its files and its own
# `<git dir>/workflow-tdd.log`. The folder is read as guard-main.sh reads it (lib-target-dir.sh: `~`, $HOME and the
# variables set earlier in the command); one it can't resolve (a variable set elsewhere) is judged in this checkout.
# Known limit: a commit run through a script or `bash -c` is not seen.
. "$(dirname "$0")/lib-target-dir.sh"
cmd=$(jq -r '.tool_input.command // ""')
# The command without its quoted text, so a message's words are not paths, flags or a second command.
bare=$(printf '%s' "$cmd" | perl -0pe 's/"(?:[^"\\]|\\.)*"//gs; s/'"'"'[^'"'"']*'"'"'//gs')
commit=$(printf '%s\n' "$bare" | grep -Eo '(^|[;&|(])[[:space:]]*git([[:space:]]+-C[[:space:]]*[^[:space:]]*)?[[:space:]]+commit([[:space:]][^;&|]*|$)' | head -n1)
[ -n "$commit" ] || exit 0

filled=$(printf '%s' "$cmd" | fill_vars)
dir=$(git_c_dir commit "$filled")
[ -n "$dir" ] || dir=$(leading_dir "$filled")
root=$(git -C "${dir:-.}" rev-parse --show-toplevel 2>/dev/null) || root=$(git rev-parse --show-toplevel 2>/dev/null) || exit 0
conf="$root/.claude/workflow.conf"
src=$(sed -n 's/^tdd_src=//p' "$conf" 2>/dev/null | head -n1)
[ -n "$src" ] || exit 0
tests=$(sed -n 's/^tdd_tests=//p' "$conf" 2>/dev/null | head -n1)
style=$(sed -n 's/^tdd_style=//p' "$conf" 2>/dev/null | head -n1)

if printf '%s' "$cmd" | grep -Eq 'No-red:[[:space:]]*[^"'"'"'[:space:]]'; then exit 0; fi

files=$(git -C "$root" diff --cached --name-only)
case "$commit" in
  *" -- "*)
    read -r -a paths <<< "${commit##* -- }"
    files+=$'\n'$(git -C "$root" diff --name-only HEAD -- "${paths[@]}" 2>/dev/null)
    files+=$'\n'$(git -C "$root" ls-files --others --exclude-standard -- "${paths[@]}")
    ;;
esac
if printf '%s\n' "$commit" | grep -Eq '[[:space:]](-[b-zA-Z]*a[a-zA-Z]*|--all)([[:space:]]|$)'; then
  files+=$'\n'$(git -C "$root" diff --name-only HEAD)
fi
changed=$(printf '%s\n' "$files" | grep -E -- "$src" | { if [ -n "$tests" ]; then grep -Ev -- "$tests"; else cat; fi; } \
  | { if [ -n "$style" ]; then grep -Ev -- "$style"; else cat; fi; } | sort -u)
[ -n "$changed" ] || exit 0

record="$(git -C "$root" rev-parse --absolute-git-dir)/workflow-tdd.log"
head=$(git -C "$root" rev-parse --short HEAD 2>/dev/null || echo none)
if [ -f "$record" ] && awk -F'\t' -v h="$head" '
    $2 == h && $1 == "red" { red[$4] = 1 }
    $2 == h && $1 == "green" && ($4 in red) { ok = 1 }
    END { exit ok ? 0 : 1 }' "$record"; then
  exit 0
fi

tdd="$(cd "$(dirname "$0")/.." && pwd)/scripts/tdd.sh"
{
  echo "Blocked: this commit changes source with no red run since the last commit:"
  printf '  %s\n' $changed
  echo "Red first: write the test, then run, from $root,"
  echo "  $tdd red -- <the narrow test command>"
  echo "and see it fail on its assertion. Write the code, then run the same command with green:"
  echo "  $tdd green -- <the same command>"
  echo "A change with no new behaviour (generated code, a rename, a refactor its tests already cover) gives its"
  echo "reason in the message instead: -m \"No-red: <reason>\". Reviewers read every one."
} >&2
exit 2
