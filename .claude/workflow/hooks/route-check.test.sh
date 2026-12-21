#!/bin/bash
# Tests for route-check.sh. Run: bash .claude/workflow/hooks/route-check.test.sh
hook="$(cd "$(dirname "$0")" && pwd)/route-check.sh"
fail=0; n=0
on="$(mktemp -d)"; git -C "$on" init -q; mkdir -p "$on/.claude"; : > "$on/.claude/workflow.conf"
off="$(mktemp -d)"; git -C "$off" init -q
trap 'rm -rf "$on" "$off"' EXIT

check() { # <want> <dir> <agent> <model> <prompt> <description> <label>
  n=$((n+1))
  got=$(cd "$2" && jq -n --arg a "$3" --arg m "$4" --arg p "$5" --arg d "$6" \
    '{tool_input:({subagent_type:$a, prompt:$p, description:$d} + (if $m == "" then {} else {model:$m} end))}' \
    | "$hook" >/dev/null 2>&1; echo $?)
  [ "$got" = "$1" ] || { echo "FAIL want=$1 got=$got :: $7"; fail=1; }
}

check 0 "$on" test-author "" $'Route: opus (tests)\nMode: write' 'T1 tests' 'test-author on its own model'
check 0 "$on" test-author opus $'Route: opus (tests)\nMode: cases' 'T1 cases' 'test-author named opus'
for a in logic-builder screen-builder adapter-builder reviewer; do
  check 0 "$on" "$a" "" $'Route: sonnet\nwork' 'T1 work' "$a default"
  check 0 "$on" "$a" sonnet $'Route: sonnet\nwork' 'T1 work' "$a sonnet"
  check 2 "$on" "$a" opus $'Route: sonnet\nwork' 'T1 work' "$a refused on opus"
done
check 0 "$on" escalation opus $'Route: opus (escalated)\nretry' 'T1 retry' 'escalation'
check 2 "$on" escalation sonnet $'Route: opus (escalated)\nretry' 'T1 retry' 'escalation on sonnet'
check 0 "$on" reviewer opus $'Sensitive: yes' 'T1 review' 'sensitive review on opus'
check 2 "$on" reviewer "" $'Sensitive: yes' 'T1 review' 'sensitive review without opus'
check 2 "$on" reviewer opus $'Sensitive: no' 'T1 review' 'opus without sensitive paths'
check 0 "$on" auditor "" 'map' 'map' 'other agents pass'
check 0 "$on" Explore "" 'search' 'search' 'built-in agents pass'

check 2 "$on" test-author sonnet $'Route: opus (tests)\nMode: write' 'T1' 'test-author on sonnet'
check 2 "$on" test-author "" $'Route: opus (tests)\nno mode' 'T1' 'test-author without a mode'
check 2 "$on" adapter-builder "" $'Route: sonnet\nDone when: passes 5 times' 'T1' 'repeat count'
check 2 "$on" adapter-builder "" $'Route: sonnet\nDone when: three runs in a row' 'T1' 'in a row'

brief="$on/brief.md"; printf 'Route: opus (tests)\nMode: write\n' > "$brief"
check 0 "$on" test-author "" "Read your brief at $brief" 'T2 tests' 'mode read from the brief file'

check 2 "$on" test-author "" $'Route: opus (tests)\nMode: check' 'test check' 'a check names its task'
check 0 "$on" test-author "" $'Route: opus (tests)\nMode: check' 'T5 test check' 'first check of a task'
check 2 "$on" test-author "" $'Route: opus (tests)\nMode: check' 'T5 test check again' 'second check refused'
check 0 "$on" test-author "" $'Route: opus (tests)\nMode: check\nRecheck: the builder changed a restored test' 'T5 recheck' 'recheck with a reason'
check 0 "$on" test-author "" $'Route: opus (tests)\nMode: check' 'T55 test check' 'another task is not confused with T5'

# Route lines (the brief templates in .claude/workflow/briefs/ carry them)
check 2 "$on" test-author "" $'Mode: write' 'T1' 'test-author without a Route line'
check 2 "$on" adapter-builder "" 'work' 'T1' 'builder without a Route line'
check 2 "$on" logic-builder "" $'Route: sonnet\nRoute: opus (escalated)' 'T1' 'mixed opus and sonnet'
check 2 "$on" test-author "" $'Route: sonnet\nMode: write' 'T1' 'test-author routed sonnet'
check 2 "$on" test-author "" $'Route: opus\nMode: write' 'T1' 'opus without a reason'
check 2 "$on" test-author "" $'Route: opus (escalated)\nMode: write' 'T1' 'opus with another agent'"'"'s reason'
check 2 "$on" escalation opus $'Route: opus (tests)\nretry' 'T1' 'escalation with the tests reason'
check 2 "$on" escalation opus $'Route: sonnet\nretry' 'T1' 'escalation routed sonnet'
check 2 "$on" screen-builder "" $'Route: opus (tests)\nwork' 'T1' 'builder routed opus'
check 0 "$on" reviewer "" 'no route line' 'T1 review' 'a reviewer may omit Route'
check 0 "$on" reviewer "" $'Route: sonnet\nAspect: code' 'T1 review' 'reviewer routed sonnet'
check 0 "$on" reviewer opus $'Route: opus (sensitive)\nSensitive: yes' 'T1 review' 'sensitive reviewer routed opus'
check 2 "$on" reviewer opus $'Route: opus (tests)\nSensitive: yes' 'T1 review' 'sensitive reviewer with the wrong reason'
check 2 "$on" reviewer "" $'Route: opus (sensitive)\nSensitive: no' 'T1 review' 'opus review of a non-sensitive range'
brief2="$on/brief2.md"; printf 'Route: sonnet\nDone when: it passes.\n' > "$brief2"
check 0 "$on" logic-builder "" "Read your brief at $brief2" 'T2 build' 'Route read from the brief file'

check 0 "$off" test-author "" 'x' 'T1' 'no workflow.conf: not this hook'

[ $fail -eq 0 ] && echo "route-check: all $n passed"
exit $fail
