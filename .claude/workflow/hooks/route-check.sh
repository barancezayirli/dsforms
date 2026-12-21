#!/bin/bash
# PreToolUse(Agent) hook: keeps each agent on its model, holds the Opus test
# check to once per task, and refuses a repeat count in a `Done when:` line. Logs each start to
# <git common dir>/workflow-progress/routing.log.
#
# Opus runs only as test-author, escalation, or a reviewer whose brief says `Sensitive: yes`.
# A second `Mode: check` for one task needs a `Recheck: <reason>` line.
#
# Every brief for an editing agent (test-author, the three builders, escalation) carries one
# `Route:` line per item, as run-epic's briefs/ templates write them:
#   Route: opus (tests)       test-author
#   Route: opus (escalated)   escalation
#   Route: opus (sensitive)   reviewer with `Sensitive: yes` (optional there)
#   Route: sonnet             everything else
# Refused: no Route line (editing agents); opus and sonnet items in one brief; an opus item with a missing or
# unlisted reason, or a reason that is not the agent's; a Route that is not the agent's model.
root=$(git rev-parse --show-toplevel 2>/dev/null) || exit 0
[ -f "$root/.claude/workflow.conf" ] || exit 0

input=$(cat)
agent=$(printf '%s' "$input" | jq -r '.tool_input.subagent_type // ""')
refuse() { printf 'Blocked: %s\nThe agent table is in .claude/skills/run-epic/SKILL.md.\n' "$1" >&2; exit 2; }

case "$agent" in
  test-author|escalation) want=opus ;;
  logic-builder|screen-builder|adapter-builder|reviewer) want=sonnet ;;
  *) exit 0 ;;
esac

model=$(printf '%s' "$input" | jq -r '.tool_input.model // ""' | tr 'A-Z' 'a-z')
prompt=$(printf '%s' "$input" | jq -r '.tool_input.prompt // ""')
desc=$(printf '%s' "$input" | jq -r '.tool_input.description // ""')

# The brief: the prompt and every existing .md file it names.
brief=$prompt
while IFS= read -r f; do
  [ -f "$f" ] && brief="$brief
$(cat "$f")"
done < <(printf '%s' "$prompt" | grep -oE '/[^[:space:]`"'"'"')]+\.md' | sort -u)

routes=$(printf '%s\n' "$brief" | grep -iE '^[[:space:]]*([-*][[:space:]]+)?route:[[:space:]]*(opus|sonnet)\b' | tr 'A-Z' 'a-z')
r_opus=$(printf '%s\n' "$routes" | grep -c 'route:[[:space:]]*opus')
r_sonnet=$(printf '%s\n' "$routes" | grep -c 'route:[[:space:]]*sonnet')
line() { printf '%s\n' "$brief" | grep -iE "^[[:space:]]*([-*][[:space:]]+)?$1:" ; }

if [ "$agent" = reviewer ] && line sensitive | grep -qiE ':[[:space:]]*yes\b'; then
  want=opus
  [ "$model" = opus ] || refuse "a review of sensitive paths runs with model: opus."
fi
[ -z "$model" ] || [ "$model" = "$want" ] || refuse "$agent runs on $want, not $model."

# Route lines. A reviewer may omit them; an editing agent may not.
if [ $((r_opus + r_sonnet)) -eq 0 ]; then
  [ "$agent" = reviewer ] || refuse "the brief for $agent has no Route line (Route: $want, one per item)."
else
  [ "$r_opus" -gt 0 ] && [ "$r_sonnet" -gt 0 ] && refuse "the brief mixes $r_opus opus and $r_sonnet sonnet items; split it into two briefs."
  case "$want" in
    opus)
      [ "$r_sonnet" -eq 0 ] || refuse "$agent runs on opus, but its brief has Route: sonnet."
      case "$agent" in test-author) reason=tests ;; escalation) reason=escalated ;; *) reason=sensitive ;; esac
      bad=$(printf '%s\n' "$routes" | grep -vE "\\($reason\\)" | head -n1)
      [ -z "$bad" ] || refuse "an opus item for $agent is Route: opus ($reason), not '$(printf '%s' "$bad" | sed 's/^[[:space:]]*//')'."
      ;;
    sonnet)
      [ "$r_opus" -eq 0 ] || refuse "$agent runs on sonnet, but its brief has Route: opus; only test-author, escalation and a sensitive review are opus."
      ;;
  esac
fi

repeat=$(line 'done when' | grep -iE 'in a row|consecutive|[0-9]+[[:space:]]*/[[:space:]]*[0-9]+([[:space:]]+(runs|passes|pass|green|clean)|[[:space:]]*[.]?[[:space:]]*$)|([0-9]+|two|three|four|five|several|many)[[:space:]]+(times|runs)([^[:alnum:]]|$)|(^|[^[:alnum:]])(twice|thrice)([^[:alnum:]]|$)' | head -n1)
[ -z "$repeat" ] || refuse "a done-line with a repeat count: a scenario runs once."

mode=$(line mode | head -n1 | sed -E 's/.*:[[:space:]]*//' | awk '{print tolower($1)}')
case "$agent" in
  test-author) case "$mode" in cases|write|check|add) ;; *) refuse "test-author needs Mode: cases, write, check or add." ;; esac ;;
esac

common=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null) || exit 0
log="$common/workflow-progress/routing.log"
if [ "$agent" = test-author ] && [ "$mode" = check ]; then
  unit=$(printf '%s' "$desc" | grep -oE '\bT[0-9]+\b' | head -n1)
  [ -n "$unit" ] || refuse "a test check names its task (T12) in the description."
  if [ -f "$log" ] && grep -E " test-author opus .* check:1 :: " "$log" | grep -qE ":: .*\b$unit\b" && [ -z "$(line recheck)" ]; then
    refuse "$unit already had its Opus test check; a second one needs a Recheck: <reason> line."
  fi
fi

mkdir -p "$common/workflow-progress"
o=0; s=1; [ "$want" = opus ] && { o=1; s=0; }
printf '%s %s %s opus=%s sonnet=%s %s:1 :: %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$agent" "$want" "$o" "$s" \
  "${mode:-run}" "$desc" >> "$log"
exit 0
