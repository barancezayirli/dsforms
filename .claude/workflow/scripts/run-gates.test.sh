#!/bin/bash
# Tests for run-gates.sh and tdd.sh, each case in a throwaway repository with its own workflow.conf.
here="$(cd "$(dirname "$0")" && pwd)"; gates="$here/run-gates.sh"; tdd="$here/tdd.sh"
fail=0; n=0; tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
unset WORKFLOW_BASE WORKFLOW_SLOT
g() { git -c user.name=t -c user.email=t@t -c commit.gpgsign=false "$@"; }
fresh() { # <conf lines…>: a repository on feature/phase-0, one commit past main, with that conf committed
  # The logs of a run are named after the repository's folder and the second, and here every folder has one name: with the
  # place for them shared, a run beside this one (another checkout's gates), or the case before, writes into the same logs.
  export TMPDIR="$tmp/logs"; rm -rf "$tmp/r" "$TMPDIR"; mkdir -p "$TMPDIR" "$tmp/r/.claude"; cd "$tmp/r" || exit 1
  git init -q -b main; printf '%s\n' "$@" > .claude/workflow.conf; echo ran.log > .gitignore
  g add -A; g commit -qm init; git switch -qc feature/phase-0; echo a > a.txt; g add -A; g commit -qm a
}
want() { # <exit> <text> <label> <command…>
  n=$((n+1)); local code=$1 text=$2 label=$3 out got; shift 3
  out=$("$@" 2>&1); got=$?
  if [ "$got" != "$code" ] || { [ -n "$text" ] && ! printf '%s' "$out" | grep -qF -- "$text"; }; then
    echo "FAIL $label: exit $got, wanted $code with '$text'"; printf '%s\n' "$out" | sed 's/^/    /' | tail -8; fail=1
  fi
}

fresh 'gate=true' 'gate=echo second'
want 0 "all 2 passed" "every gate runs" "$gates"
want 0 "saved pass" "the same files reuse the pass" "$gates"
want 0 "all 2 passed" "--force runs them again" "$gates" --force
echo b > a.txt; g commit -qam b
want 0 "all 2 passed" "a change runs them again" "$gates"

fresh 'gate=true' 'gate=echo broke; false' 'gate=touch never'
want 1 "FAIL 2/3" "a failure stops the run" "$gates"
[ ! -e never ] || { echo "FAIL a gate ran after a failure"; fail=1; }

# before= lines run ahead of the gates, once the lock is held; one that fails is noted and the gates still run; a saved
# pass runs none.
fresh 'before=echo trimmed; echo before >> ran.log' 'before=exit 4' 'gate=echo gate >> ran.log'
want 0 "trimmed" "a before= line's output is shown" "$gates"
[ "$(tr '\n' ' ' < ran.log)" = "before gate " ] || { echo "FAIL before= order: $(tr '\n' ' ' < ran.log)"; fail=1; }
: > ran.log; want 0 "saved pass" "a saved pass runs no before= line" "$gates"
[ ! -s ran.log ] || { echo "FAIL a saved pass ran before=: $(cat ran.log)"; fail=1; }
want 0 "before=exit 4 exited 4; the gates run anyway" "a failed before= line is noted" "$gates" --force

# --full runs every
# gate and names each failure; a task's gates still stop at the first.
fresh 'gate.full=echo one >> ran.log; false' 'gate.full=echo two >> ran.log' 'gate.full=echo three >> ran.log; false'
want 1 "gates: 2 failed (1/3 3/3), every gate ran" "--full runs every gate past a failure" "$gates" --full
[ "$(tr '\n' ' ' < ran.log)" = "one two three " ] || { echo "FAIL --full stopped early: $(tr '\n' ' ' < ran.log)"; fail=1; }
want 1 "FAIL 3/3" "--full shows the last failure's log too" "$gates" --full
: > ran.log; want 1 "" "--full saves no pass after a failure" "$gates" --full
[ -s ran.log ] || { echo "FAIL a failed --full run was saved as a pass"; fail=1; }

# --every does the same for a task's gates: a builder who changed a test has the test check red until the test author
# has judged it, and still needs the rest, how long each test takes too.
fresh 'gate=echo one >> ran.log; false' 'gate=echo two >> ran.log' 'gate=echo three >> ran.log; false'
want 1 "gates: 2 failed (1/3 3/3), every gate ran" "--every runs every gate of a task past a failure" "$gates" --every
[ "$(tr '\n' ' ' < ran.log)" = "one two three " ] || { echo "FAIL --every stopped early: $(tr '\n' ' ' < ran.log)"; fail=1; }
: > ran.log; want 1 "" "--every saves no pass after a failure" "$gates" --every
[ -s ran.log ] || { echo "FAIL a failed --every run was saved as a pass"; fail=1; }
echo "# progress" > p.md; g add p.md; g commit -qm p
want 1 "every gate ran" "--every with --done" "$gates" --every --done p.md T1
grep -q done p.md && { echo "FAIL a failed --every run wrote a done line"; fail=1; }

fresh 'gate=echo task >> ran.log' 'gate.always=echo always >> ran.log' 'gate.full=echo full >> ran.log'
want 0 "all 2 passed" "a task's gates" "$gates"
[ "$(tr '\n' ' ' < ran.log)" = "task always " ] || { echo "FAIL the task level ran: $(tr '\n' ' ' < ran.log)"; fail=1; }
: > ran.log; want 0 "all 2 passed" "--every is of a task's gates, not the full ones" "$gates" --every --force
[ "$(tr '\n' ' ' < ran.log)" = "task always " ] || { echo "FAIL --every ran: $(tr '\n' ' ' < ran.log)"; fail=1; }
: > ran.log; want 0 "all 2 passed" "--full" "$gates" --full
[ "$(tr '\n' ' ' < ran.log)" = "always full " ] || { echo "FAIL the full level ran: $(tr '\n' ' ' < ran.log)"; fail=1; }

# A gate line that reads WORKFLOW_BASE: a pass saved on a clean tree holds for its base only. One saved since A is not
# reused since B (the lines changed between B and A would never be checked). A stand-in `check` notes the base it was
# given (its last argument).
mkdir -p "$tmp/bin8"; printf '#!/bin/sh\nfor a; do last=$a; done\necho "$last" >> ran.log\n' > "$tmp/bin8/check"; chmod +x "$tmp/bin8/check"
for line in 'gate=check changed "$WORKFLOW_BASE"' 'gate.full=check  full "${WORKFLOW_BASE}"'; do
  fresh "$line"
  level=(); case $line in gate.full=*) level=(--full) ;; esac
  echo c > c.txt; g add -A; g commit -qm c
  since_a=$(git rev-parse HEAD~1) since_b=$(git rev-parse main)
  want 0 "all 1 passed" "base ($line): since A runs the gate" env PATH="$tmp/bin8:$PATH" "$gates" ${level[@]+"${level[@]}"} --since "$since_a"
  [ "$(cat ran.log)" = "$since_a" ] || { echo "FAIL base ($line): the gate since A was given '$(cat ran.log)'"; fail=1; }
  : > ran.log; want 0 "" "base ($line): since B, earlier, passes" env PATH="$tmp/bin8:$PATH" "$gates" ${level[@]+"${level[@]}"} --since "$since_b"
  [ "$(cat ran.log)" = "$since_b" ] || { echo "FAIL base ($line): a pass saved since A was reused since B: the gate never ran for B (it ran for '$(cat ran.log)')"; fail=1; }
  : > ran.log; want 0 "saved pass" "base ($line): since B again reuses B's pass" env PATH="$tmp/bin8:$PATH" "$gates" ${level[@]+"${level[@]}"} --since "$since_b"
done
# A gate list that never reads WORKFLOW_BASE reuses its pass whatever the base (the control).
fresh 'gate=echo ran >> ran.log'
echo c > c.txt; g add -A; g commit -qm c
want 0 "all 1 passed" "base: a list that never reads the base, since A" "$gates" --since "$(git rev-parse HEAD~1)"
: > ran.log; want 0 "saved pass" "base: the same list since B reuses the pass" "$gates" --since "$(git rev-parse main)"

# Phase end: after `git merge --no-ff` of a task on feature/phase-N, a plain task-level run (no --done, no --since)
# checks the merged task, as a --done run does: WORKFLOW_BASE is HEAD's first parent, the feature branch before the
# merge, never main (which would check the whole phase again). A --full run keeps the whole phase: main's fork point.
fresh 'gate=echo task $WORKFLOW_BASE > ran.log' 'gate.full=echo full $WORKFLOW_BASE > ran.log'
echo "# p" > p.md; g add -A; g commit -qm record
git switch -qc phase-0/t1-x; echo t > t.txt; g add -A; g commit -qm t
git switch -q feature/phase-0; g merge -q --no-ff -m "merge t1" phase-0/t1-x
before_merge=$(git rev-parse HEAD^1)
want 0 "passed" "a merge's task gates" "$gates"
[ "$(cat ran.log)" = "task $before_merge" ] || { echo "FAIL a plain run after a merge on feature/phase-0 took '$(cat ran.log)' for its base, want HEAD^1 ($before_merge), the merged task alone"; fail=1; }
want 0 "passed" "a merge's --full gates" "$gates" --full
[ "$(cat ran.log)" = "full $(git rev-parse main)" ] || { echo "FAIL --full after a merge took '$(cat ran.log)' for its base, want main's fork point, the whole phase"; fail=1; }
want 0 "passed" "a merge's done gates" "$gates" --force --done p.md T1
[ "$(cat ran.log)" = "task $before_merge" ] || { echo "FAIL a --done run after a merge took '$(cat ran.log)' for its base, want HEAD^1 ($before_merge)"; fail=1; }

# A task branch takes the feature branch's newer commits with `git merge feature/phase-N`
# (guides/epic.md "Merge, never rebase"), so its HEAD is a merge too, with commits of its own before it. A plain run
# there checks the task's own changes: WORKFLOW_BASE is its fork point from the feature branch (diff_base's), now the
# feature branch's tip, never HEAD^1 (the task's last commit, which would leave everything it did before unchecked).
fresh 'gate=echo task $WORKFLOW_BASE > ran.log'
git switch -qc phase-0/t5-x; echo t5 > t5.txt; g add -A; g commit -qm "t5 own work"
git switch -q feature/phase-0; echo other > other.txt; g add -A; g commit -qm "another task merged"
git switch -q phase-0/t5-x; g merge -q --no-ff -m "merge feature/phase-0" feature/phase-0
fork=$(git rev-parse feature/phase-0)
want 0 "passed" "merge: a task branch whose HEAD merges the feature branch" "$gates"
[ "$(cat ran.log)" = "task $fork" ] || { echo "FAIL merge: a plain run on a task branch whose HEAD merges feature/phase-0 took '$(cat ran.log)' for its base (HEAD^1 is $(git rev-parse HEAD^1)), want the fork point from the feature branch ($fork): the task's own commits"; fail=1; }

# When a wave's last task merges, main is merged into the feature branch
# (guides/epic.md §2), so feature/phase-N's HEAD is a merge whose second parent is reachable from the trunk. A plain
# run there checks the phase's own changes: WORKFLOW_BASE is the trunk's merge base, main's tip after the merge, never
# HEAD^1 (the feature branch before the merge, which would check only main's changes). The HEAD^1 shortcut is for a
# merged-in parent the trunk does not hold: a task.
fresh 'gate=echo task $WORKFLOW_BASE > ran.log'
echo "# p" > p.md; g add -A; g commit -qm record
git switch -q main; echo m > m.txt; g add -A; g commit -qm "main moved on"
git switch -q feature/phase-0; g merge -q --no-ff -m "merge main" main
trunk=$(git rev-parse main)
want 0 "passed" "merge: feature/phase-0 whose HEAD merges main" "$gates"
[ "$(cat ran.log)" = "task $trunk" ] || { echo "FAIL merge: a plain run on feature/phase-0 whose HEAD merges main took '$(cat ran.log)' for its base (HEAD^1 is $(git rev-parse HEAD^1)), want the trunk's merge base ($trunk): the phase's own changes"; fail=1; }

fresh 'gate=true' 'docs_only=^notes/|\.md$' 'gate.docs=echo docs >> ran.log'
mkdir -p notes; echo "# p" > notes/progress.md; g add -A; g commit -qm record
want 0 "all 1 passed" "gates" "$gates"
want 0 "saved pass" "done line from the saved pass" "$gates" --done notes/progress.md T1
grep -q " T1 done: gates passed at" notes/progress.md || { echo "FAIL no done line"; fail=1; }
g commit -qam "T1 done"
want 0 "running the 1 docs gate" "a committed done line runs the docs gate alone" "$gates"
want 0 "already has a done line" "one done line per task" "$gates" --done notes/progress.md T1
want 2 "not found" "--done needs the record" "$gates" --done nope.md T1

fresh 'gate=true' 'gate=true'
want 2 "every gate was skipped" "skipping every gate is not a pass" "$gates" --skip true --force
fresh 'gate=echo one' 'gate=true'
echo "# p" > p.md; g add -A; g commit -qm p
want 0 "done line not written" "no done line with a gate skipped" "$gates" --skip one --done p.md T1

fresh 'gate=echo $WORKFLOW_BASE > ran.log'
want 0 "passed" "base" "$gates"
[ "$(cat ran.log)" = "$(git rev-parse main)" ] || { echo "FAIL WORKFLOW_BASE isn't main's commit"; fail=1; }
git switch -qc phase-0/t1-x; echo t > t.txt; g add -A; g commit -qm t
want 0 "passed" "base of a task branch" "$gates"
[ "$(cat ran.log)" = "$(git rev-parse feature/phase-0)" ] || { echo "FAIL WORKFLOW_BASE isn't the feature branch's commit"; fail=1; }

# On a trunk that isn't main: what isn't on its remote yet, or else everything since main, never an empty range.
fresh 'gate=echo $WORKFLOW_BASE > ran.log' 'diff_base=feature/* release/x'
fork=$(git rev-parse main); git switch -qc release/x; echo 1 > one.txt; g add -A; g commit -qm one
want 0 "passed" "a release trunk" "$gates"
[ "$(cat ran.log)" = "$fork" ] || { echo "FAIL a release trunk's base isn't main's commit"; fail=1; }
git update-ref refs/remotes/origin/release/x HEAD; pushed=$(git rev-parse HEAD); echo 2 > two.txt; g add -A; g commit -qm two
want 0 "passed" "a release trunk ahead of its remote" "$gates"
[ "$(cat ran.log)" = "$pushed" ] || { echo "FAIL a release trunk's base isn't its remote's commit"; fail=1; }

# The test check is the first gate once a test stage ran.
fresh 'gate=true'
g commit -q --allow-empty -m $'t\n\nTests: two cases still pass'
want 0 "all 1 passed" "a prose Tests: line is no test stage" "$gates"
fresh 'gate=true'
mkdir -p internal/a; echo one > internal/a/a_test.go; g add -A; g commit -qm $'t\n\nTests: T1'
want 0 "test-check" "the test check runs" "$gates"
echo two > internal/a/a_test.go; g commit -qam build
want 1 "a_test.go changed since" "a changed test fails the gates" "$gates"
want 1 "gates: 1 failed (1/2), every gate ran" "--every runs the rest after the test check" "$gates" --every

# Slow and failed tests.
fresh 'gate=mkdir -p w && printf "%s\n" "{\"Action\":\"pass\",\"Package\":\"p\",\"Test\":\"TestA\",\"Elapsed\":30}" > w/r.jsonl' 'slow_limit=10' 'slow_mark=^TestSlow_' 'junit=w/*.jsonl'
want 1 "a test over slow_limit" "an unmarked slow test fails" "$gates"
want 1 "gates: 1 failed (1/1), every gate ran" "--every goes on after a slow test too" "$gates" --every
# Over the limit in a full run says little on a busy computer: the test's own time, run alone, decides.
slow_report='gate=mkdir -p w && printf "%s\n" "{\"Action\":\"pass\",\"Package\":\"p\",\"Test\":\"TestA\",\"Elapsed\":30}" "{\"Action\":\"pass\",\"Package\":\"p\",\"Test\":\"TestB\",\"Elapsed\":31}" > w/r.jsonl'
fresh "$slow_report" 'gate=echo later >> ran.log' 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=echo {test} >> ran.log; echo took 1.5s; echo 1 test passed'
want 0 "p TestA took 30.0s among the others and 1.5s alone" "a test that is quick alone passes, and is named" "$gates"
[ "$(tr '\n' ' ' < ran.log)" = "p TestA p TestB later " ] || { echo "FAIL quick alone: ran $(tr '\n' ' ' < ran.log)"; fail=1; }
# On a very busy computer many are over the limit: each is run alone, up to a number of them that no full run comes to (280 were seen).
many() { printf 'gate=mkdir -p w && for n in $(seq %s); do printf "{\\"Action\\":\\"pass\\",\\"Package\\":\\"p\\",\\"Test\\":\\"Test%%s\\",\\"Elapsed\\":30}\\n" "$n"; done > w/r.jsonl' "$1"; }
fresh "$(many 60)" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=echo took 1s; echo 1 test passed'
want 0 "p Test60 took 30.0s among the others and 1s beside 7 others" "60 tests that are quick alone pass" "$gates"
fresh "$(many 300)" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=echo took 1s; echo 1 test passed'
want 0 "p Test300 took 30.0s among the others and 1s beside 7 others" "300 tests that are quick alone pass" "$gates"
fresh "$(many 4)" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=echo took 1s; echo 1 test passed'
want 1 "a test over slow_limit" "one more slow test than are run alone fails the gate" env WORKFLOW_SLOW_ALONE=3 "$gates"
# More than eight are timed eight at a time first: within the limit beside others is within it alone. The rest are timed alone.
# The first eight stay until they have met, for a minute at most: a slow computer too has them beside each other. Then each stays long enough for a ninth.
together='others() { echo $(($(ls now.* 2>/dev/null | grep -c .) - 1)); }; touch now.$$; until [ -e met ]; do n=$(others); echo $n >> beside.log; [ $n -lt 7 ] && [ $SECONDS -lt 60 ] || touch met; sleep 0.1; done; sleep 0.5; others >> beside.log; rm now.$$'
fresh "$(many 16)" 'slow_limit=10' 'junit=w/*.jsonl' "alone.*.jsonl=$together; echo {test} >> ran.log; echo took 1s; echo 1 test passed"
want 0 "p Test16 took 30.0s among the others and 1s beside 7 others" "16 tests are timed beside each other" "$gates"
[ "$(sort -u ran.log | grep -c .) $(grep -c . ran.log)" = "16 16" ] || { echo "FAIL together: $(grep -c . ran.log) runs of $(sort -u ran.log | grep -c .) tests, want 16 of 16"; fail=1; }
[ "$(sort -n beside.log | tail -1)" = 7 ] || { echo "FAIL together: at most $(sort -n beside.log | tail -1) others beside one, want 7"; fail=1; }
fresh "$(many 9)" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=echo {test} >> ran.log; case {test} in *Test4) [ $(grep -c "Test4$" ran.log) = 1 ] && echo took 12s || echo took 6s ;; *) echo took 1s ;; esac; echo 1 test passed'
want 0 "p Test4 took 30.0s among the others and 6s alone" "one that is over the limit beside others is judged alone" "$gates"
fresh "$(many 9)" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=case {test} in *Test4) echo took 12s ;; *) echo took 1s ;; esac; echo 1 test passed'
want 1 "slow: p Test4 took 30.0s, 12s alone at best" "one that is over it alone too fails the gate" "$gates"
# Beside others the time counts as it was: what is taken off for a busy computer grows with the others.
fresh "$(many 9)" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=echo {test} >> ran.log; case {test} in *Test4) echo "14.00s passed, the computer was 2.0 times slower than idle"; echo took 7s ;; *) echo took 1s ;; esac; echo 1 test passed'
want 0 "p Test4 took 30.0s among the others and 7s alone" "beside others nothing is taken off for a busy computer" "$gates"
fresh "$(many 9)" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=echo {test} >> ran.log; echo took 1s; case {test} in *Test4) [ $(grep -c "Test4$" ran.log) = 1 ] && { echo 1 test failed; exit 1; } ;; esac; echo 1 test passed'
want 0 "p Test4 took 30.0s among the others and 1s alone" "one that fails beside others is judged alone" "$gates"
fresh "$(many 9)" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=case {test} in *Test4) echo 1 test failed; exit 1 ;; esac; echo took 1s; echo 1 test passed'
want 1 "a test over slow_limit" "one that fails alone too fails the gate" "$gates"
# The computer's slowness during the gate is taken out before a test counts as over the limit. A wf that says "4 times
# slower" stands in for a busy computer.
mkdir -p "$tmp/busy/scripts"; cp "$gates" "$tmp/busy/scripts/"; ln -s "$here/../tool" "$tmp/busy/tool"; ln -s "$here/wf" "$tmp/busy/scripts/realwf"
printf '#!/bin/bash\n[ "$1" != slowdown ] || { echo 4; exit; }\nexec "%s/wf" "$@"\n' "$here" > "$tmp/busy/scripts/wf"; chmod +x "$tmp/busy/scripts/wf"
took() { printf 'gate=sleep %s; mkdir -p w && echo "{\\"Action\\":\\"pass\\",\\"Package\\":\\"p\\",\\"Test\\":\\"TestA\\",\\"Elapsed\\":%s}" > w/r.jsonl' "$1" "$2"; }
fresh "$(took 2 3.9)" 'slow_limit=1' 'junit=w/*.jsonl' 'alone.*.jsonl=echo ran >> ran.log; echo took 9s; echo 1 test passed'
want 0 "all 1 passed" "3.9 s on a computer 4 times slower is under a limit of 1 s" "$tmp/busy/scripts/run-gates.sh"
[ ! -e ran.log ] || { echo "FAIL it was run alone all the same"; fail=1; }
fresh "$(took 2 4.1)" 'slow_limit=1' 'junit=w/*.jsonl' 'alone.*.jsonl=echo took 9s; echo 1 test passed'
want 1 "p TestA took 4.1s, 9s alone" "4.1 s there is over it, and is judged alone" "$tmp/busy/scripts/run-gates.sh"
fresh "$slow_report" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=case {test} in *TestB) echo took 10.1s ;; *) echo took 2s ;; esac; echo 1 test passed'
want 1 "slow: p TestB took 31.0s, 10.1s alone at best" "a test that is slow alone too fails" "$gates"
# One bad moment says nothing: the best of up to three runs alone counts.
fresh "$slow_report" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=echo x >> tries.log; [ $(grep -c x tries.log) -lt 3 ] && echo took 12s || echo took 5s; echo 1 test passed'
want 0 "p TestA took 30.0s among the others and 5s alone" "a test within the limit on its third run alone passes" "$gates"
[ "$(grep -c x tries.log)" = 4 ] || { echo "FAIL ran alone $(grep -c x tries.log) times, want 3 for the first test and 1 for the second"; fail=1; }
fresh "$slow_report" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=echo x >> tries.log; echo took $((10 + $(grep -c x tries.log)))s; echo 1 test passed'
want 1 "slow: p TestA took 30.0s, 11s alone at best" "a test over the limit three times alone fails, by its best time" "$gates"
fresh "$slow_report" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=echo took 1s; echo 1 test failed; false'
want 1 "a test over slow_limit" "a slow test that fails alone fails the gate" "$gates"
fresh "$slow_report" 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=echo no tests to run'
want 1 "a test over slow_limit" "a slow test that can't be run alone fails the gate" "$gates"
fresh "$slow_report" 'slow_limit=1' 'junit=w/*.jsonl' 'alone.*.jsonl=sleep 2; echo 1 test passed'
want 1 "a test over slow_limit" "a runner that doesn't say how long a test took is timed" "$gates"
fresh 'gate=mkdir -p w && printf "%s\n" "{\"Action\":\"fail\",\"Package\":\"p\",\"Test\":\"TestA\",\"Elapsed\":1}" > w/r.jsonl; false' 'slow_limit=10' 'junit=w/*.jsonl' 'alone.*.jsonl=echo 1 test passed {test}'
want 1 "flaky: p TestA" "a test that passes alone is named flaky, and the gate stays failed" "$gates"

# WORKFLOW_SLOT has limits (one to five digits, and
# each port= line's base + the slot at most 65535), before any gate runs, naming WORKFLOW_SLOT (exit 2); the slot that
# gives the last port runs the gates with it.
fresh 'gate=echo "$APP_TEST_PORT" >> ran.log' 'port=APP_TEST_PORT:65000'
want 0 "all 1 passed" "slot: the slot that gives port 65535" env WORKFLOW_SLOT=535 "$gates" --force
[ "$(cat ran.log)" = 65535 ] || { echo "FAIL slot: WORKFLOW_SLOT=535 gave the gate port '$(cat ran.log)', not 65535"; fail=1; }
for slot in 536 123456 000001 99999999999999999999; do
  : > ran.log
  want 2 "WORKFLOW_SLOT" "slot: WORKFLOW_SLOT=$slot is refused" env WORKFLOW_SLOT=$slot "$gates" --force
  [ ! -s ran.log ] || { echo "FAIL slot: WORKFLOW_SLOT=$slot ran a gate, with port $(cat ran.log)"; fail=1; }
done

# One run per checkout.
fresh 'gate=true'
ln -s "$$ 2026-01-01 00:00:00 0" .git/workflow-gates.lock
want 3 "already running" "a held lock refuses" "$gates"
want 3 "giving up" "--wait ends at its deadline" "$gates" --wait=1
rm .git/workflow-gates.lock; ln -s "999999 2026-01-01 00:00:00 0" .git/workflow-gates.lock
want 0 "taking over" "a dead holder's lock is taken" "$gates"

# Red first.
fresh 'gate=true' 'tdd_src=^internal/.*\.go$' 'tdd_tests=_test\.go$'
want 1 "passed before the change" "a passing test is not a red" "$tdd" red -- true
want 1 "failed to build" "a build error is not a red" "$tdd" red -- 'echo "./a.go:1: undefined: X"; echo "FAIL app/a [build failed]"; exit 1'
want 1 "found no tests" "no tests is not a red" "$tdd" red -- 'echo "testing: warning: no tests to run"; exit 1'
want 1 "couldn't run" "a missing command is not a red" "$tdd" red -- no-such-command-here
# npm's missing script exits 1, as a failed test does.
want 1 "runner wasn't found" "npm's missing script is not a red" "$tdd" red -- 'echo "npm error Missing script: \"test\""; exit 1'
want 0 "red recorded" "a failed assertion is" "$tdd" red -- '[ -f fixed ] || { echo "--- FAIL: TestA"; exit 1; }'
hook="$here/../hooks/red-first.sh"
commit_call() { jq -n --arg c "$1" '{tool_input:{command:$c}}'; }
refused() { commit_call "$1" | "$hook"; }
mkdir -p internal/a; echo x > internal/a/a.go; g add -A
want 2 "no red run" "a commit with a red and no green" refused 'git commit -m x'
touch fixed; want 0 "green recorded" "green" "$tdd" green -- '[ -f fixed ] || { echo "--- FAIL: TestA"; exit 1; }'
want 0 "" "a commit after red and green" refused 'git commit -m x'
g commit -qm x; echo y > internal/a/a.go; g add -A
want 2 "no red run" "the next commit needs its own" refused 'git commit -m y'
want 0 "" "a reason instead" refused 'git commit -m "y

No-red: a rename"'
g commit -qm y; echo t > internal/a/a_test.go; g add -A
want 0 "" "test files need none" refused 'git commit -m t'

[ $fail -eq 0 ] && echo "run-gates and tdd: all $n passed"
exit $fail
