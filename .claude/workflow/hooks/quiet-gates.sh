#!/bin/bash
# PreToolUse(Bash) hook: refuse a full test gate whose output would flood the context.
# Acts only in a project with `.claude/workflow.conf`. Allowed when the command filters or redirects its output, or
# carries "# full-output". Narrow runs (one package, one file, one spec, a test filter) are not gates.
root=$(git rev-parse --show-toplevel 2>/dev/null) || exit 0
[ -f "$root/.claude/workflow.conf" ] || exit 0

cmd=$(jq -r '.tool_input.command // ""')

# A gate ends its own command: end of line, or ; & | ) next.
e='[[:space:]]*($|[;&|)])'
gate="(go test( -[a-z]+(=[^ ]+)?)* \./\.\.\."
gate+="|make (test|test-changed|test-full|e2e|cover)${e}"
gate+="|(npx )?playwright test( --[a-z-]+(=[^ ]+)?)*${e})"
filtered='(\| *(tail|head|grep|rg|wc|tee)|> *[^ &]|&> *[^ ]|--reporter[= ](dot|line|json)|# full-output)'

if echo "$cmd" | grep -Eq "$gate" && ! echo "$cmd" | grep -Eq "$filtered"; then
  cat >&2 <<'MSG'
Blocked: a full test gate with unfiltered output re-reads every line on every later turn.
Re-run it with the output sent to a file and read only the tail, e.g.
  <command> > "$TMPDIR/gate.log" 2>&1; tail -40 "$TMPDIR/gate.log"
or pipe it through `| tail -40` / `| grep -E "FAIL|---|Tests"`. For one failure, run only that
package or spec. If you truly need the full output, add `# full-output` to the command.
MSG
  exit 2
fi
exit 0
