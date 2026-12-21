#!/bin/bash
# PreToolUse(Bash) hook: refuse a wait loop with no deadline.
# `until <condition>; do sleep N; done` (or `while`) waits for a named condition; if the thing it watches is killed or
# never writes the line, the loop runs for ever (seven of them ran for 7 hours, each held its agent open). A loop
# that sleeps must carry its own end: a deadline variable, `timeout`, or `$SECONDS` compared with a limit, and say
# what it was waiting for and what it last saw when it gives up.
# Acts only in a project with `.claude/workflow.conf`. Quoted text (a commit message, an echo) is not read.
# Known limit: a loop inside `bash -c '...'` or `eval '...'` is not seen.
root=$(git rev-parse --show-toplevel 2>/dev/null) || exit 0
[ -f "$root/.claude/workflow.conf" ] || exit 0

cmd=$(jq -r '.tool_input.command // ""')
bare=$(printf '%s' "$cmd" | perl -0pe 's/"(?:[^"\\]|\\.)*"//gs; s/'"'"'[^'"'"']*'"'"'//gs')

# A loop head (`until` or `while` as a command word) with a sleep in the same command.
printf '%s' "$bare" | grep -Eq '(^|[;&|({]|then|do)[[:space:]]*(until|while)[[:space:]]' || exit 0
printf '%s' "$bare" | grep -Eq '(^|[^[:alnum:]_-])sleep[[:space:]]+[0-9]' || exit 0

# Its end: a deadline variable, `timeout`, a $SECONDS comparison or an attempt counter compared with a limit.
if printf '%s' "$cmd" | grep -Eqi 'deadline|(^|[^[:alnum:]_-])timeout[[:space:]]|\$SECONDS|\$\(\(\s*(SECONDS|attempt|tries|n|i)[^)]*\)\)|(-ge|-gt|-lt|-le)[[:space:]]+\$\{?(max|limit|tries|attempts)'; then
  exit 0
fi

cat >&2 <<'MSG'
Blocked: a wait loop with no deadline. If what it watches never happens, it waits for ever.
Give it an end and report what it was waiting for and the last value it saw, e.g.
  deadline=$((SECONDS+600)); until grep -q "gates: all" "$f" || [ $SECONDS -ge $deadline ]; do sleep 5; done
  grep -q "gates: all" "$f" || { echo "gave up: no 'gates: all' line in $f; last line: $(tail -1 "$f")"; exit 1; }
or run the wait as a background command and read its result when you are told it ended.
MSG
exit 2
