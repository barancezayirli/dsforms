#!/bin/bash
# Run the project's full gates in order. Each `gate=<command>` line in .claude/workflow.conf is one
# gate, cheapest first. Runs from the repo root, stops at the first failure (with --full, runs every gate and reports
# each failure: a phase end's run is long, and one that stopped at the first would leave the rest for another run), writes each gate's output to its own log and prints one line per gate, plus each failing gate's tail. Passing
# output never reaches the caller's context.
#   run-gates.sh [--skip <ERE>] [--force] [--wait[=<seconds>]] [--log-dir <dir>] [--tail <lines>]
#                [--done <progress file> <task id>] [--since <rev>] [--full] [--every]
# Two levels: `gate=` lines are a task's gates, affected-only where the project can say what a change affects (the
# tests of the changed packages and the packages depending on them). `gate.full=` lines are the whole suite, run with
# --full at an epic's end (phase-end.md), in place of the gate= lines; a project with none runs its gate= lines either
# way. gate.always=, the test check and mutation= run at both levels.
# --every runs every one of a task's gates past a failure, as --full does: for a builder who changed a test, whose test
# check stays red until the test author has judged it. The rest, how long each test takes too, is checked all the same.
# --skip drops gates whose command matches (for example `--skip e2e` when no UI or mocks changed). A
# `gate.always=<command>` line is a gate --skip never drops, for a check an affected-only run would miss (a CSS audit);
# it runs in its place in the order and counts like any other gate. Where the test stage ever ran, `wf test-check`
# is an always gate first; a `mutation=<command>` line is an always gate after them all. Every gate gets
# WORKFLOW_BASE, the start of the branch's own changes (below), for a gate that checks only those.
# --done appends "<task id> done" to the progress file, only when every gate ran (none skipped) and passed, and only
# once per task. It is the only writer of done lines, so a done line in the progress record always means the full
# gates passed. A --done run off the trunk checks the merged task, not the whole epic again: when HEAD is a merge commit its
# WORKFLOW_BASE is HEAD's first parent (the feature branch before the merge), so the test check and the mutation gate
# cover that task's changes only.
# --since <rev> sets WORKFLOW_BASE itself: the feature branch's commit before a squash or fast-forward merge.
# One run per checkout at a time: a run holds `<git dir>/workflow-gates.lock` until it exits. The lock is a symbolic
# link whose target is the holder's pid, start time and process group, made in one step with `ln -s` (macOS has no
# flock), so it never exists without its owner. A second run in the same checkout refuses with exit 3 and names the
# holder; --wait waits for it instead, up to an hour or the seconds given (--wait=600), then exits 3 (use it, never a
# `while pgrep -f run-gates.sh` loop). A lock whose holder is gone, or that names none, is taken over, by one waiter
# at a time. The gone run's gates may have left servers running: when it led its own process
# group, that group is stopped; otherwise the takeover warns. A run removes the lock on exit only while it is its own.
# Parallel runs: each `port=<ENV VAR>:<base>` line exports VAR=base+WORKFLOW_SLOT to every gate, and WORKFLOW_SLOT
# itself (from the environment, 0 when unset: the main checkout), so worktrees in other slots don't share a port. A
# malformed port= line stops the run before any gate. The slot isn't part of a saved pass: the same files pass the same
# gates in any slot.
# The first line gives the 1-minute load average and the core count, and the summary line the load at start and end.
# A saved pass: when every gate ran (none skipped) and passed on a clean tree (no uncommitted or untracked files,
# before and after), the tree's hash and the gate list are saved in the git common directory, shared by worktrees. A
# later run on the same files and the same gates prints the saved pass and runs nothing: the lead's check after an
# agent's run, or the feature branch after a fast-forward merge. --force runs every gate anyway (for a gate that reads something
# outside the tree, such as a service or a downloaded browser).
# Docs only: with a `docs_only=<ERE>` line and at least one `gate.docs=<command>` line, a clean tree that differs from a
# saved pass's tree (same gates, any base) only in paths matching docs_only runs the gate.docs commands alone, and
# saves its pass and writes its done line as a full run would: a report or a ticked index after the gates passed, or a
# merge that adds one, takes seconds, not every gate again. --force turns it off. Without either line, nothing changes.
# Slow tests and flaky ones (a task's gates only, never --full): with `slow_limit=<seconds>` and `junit=<glob>` lines
# (the JUnit XML, or `go test -json` lines, the gate's test runner writes), a gate that passed fails when a report it wrote has a test over the
# limit that is not marked slow (`slow_mark=<ERE>` on the test's name; slow tests are left out of a task's run, so one
# over the limit is unmarked). On a busy computer a test's time among the others says little: a clock beside the gate
# says how many times slower than idle the computer was, the limit is that many times longer, and each still over it (the first 1000)
# is run alone first, by its alone= line below, up to three times: within the limit once, it is noted and the gate passes. More than
# eight are first timed eight at a time, and only one that isn't within the limit beside the others is run alone. The time alone
# is the command's "took <n>s" line, or else the whole command's. When a gate fails and `alone.<glob>=<command with {test}>` lines are set (the glob
# matches the JUnit report that named the test, so each runner gets its own command; `alone=` is the fallback for a
# report no glob matches), each failed test in its reports (the first five) is run alone, only to classify it:
# "flaky: <test> ..." when it passes alone, "fails alone too" when it does not, "couldn't run alone: <why>" when no
# command fits or the command found no test. The gate stays failed either way; a flaky test goes to the tester, never to a rerun.
# Before the gates: each `before=<command>` line runs once the lock is held, ahead of the first gate (not for a saved
# pass or docs-only run), its output printed as it is; it is not a gate, its failure is noted and the gates run anyway.
# Exit: 0 all passed, 1 a gate failed, 2 nothing to run (no gates, or all skipped), 3 another run holds the lock.
root=$(git rev-parse --show-toplevel 2>/dev/null || pwd)
conf="$root/.claude/workflow.conf"
skip='' logs='' tail_n=40 done_file='' done_task='' force='' wait='' since='' full='' every=''
need() { [ "$1" -ge "$2" ] || { echo "run-gates: $3 needs $(( $2 - 1 )) value(s)" >&2; exit 2; }; }
while [ $# -gt 0 ]; do
  case "$1" in
    --skip) need $# 2 "$1"; skip=$2; shift 2 ;;
    --force) force=1; shift ;;
    --wait) wait=3600; shift ;;
    --wait=*)
      wait=${1#--wait=}
      case "$wait" in ''|*[!0-9]*) echo "run-gates: --wait=<seconds> takes a whole number" >&2; exit 2 ;; esac
      shift ;;
    --log-dir) need $# 2 "$1"; logs=$2; shift 2 ;;
    --tail) need $# 2 "$1"; tail_n=$2; shift 2 ;;
    --done) need $# 3 "$1"; done_file=$2; done_task=$3; shift 3 ;;
    --since) need $# 2 "$1"; since=$2; shift 2 ;;
    --full) full=1; every=1; shift ;;
    --every) every=1; shift ;;
    *) echo "run-gates: unknown argument $1" >&2; exit 2 ;;
  esac
done

if [ -n "$done_file" ]; then
  [ -n "$done_task" ] || { echo "run-gates: --done needs a progress file and a task id" >&2; exit 2; }
  [ -f "$done_file" ] || { echo "run-gates: progress file $done_file not found" >&2; exit 2; }
fi

# gates[i] is the command; always[i] is 1 for a gate.always= line. ports holds the port= values. A run takes the
# gate= lines, or with --full the gate.full= lines when there are any, each beside the gate.always= lines in file order.
gates=() always=() ports=() mutation=() docs_gates=() before=() docs_only='' diff_base='feature/* main'
slow_limit='' slow_mark='' alone='' alone_globs=() alone_cmds=() junits=()
level=gate
[ -n "$full" ] && [ -f "$conf" ] && grep -q '^gate\.full=' "$conf" && level=gate.full
if [ -f "$conf" ]; then
  while IFS= read -r line; do
    case "$line" in
      gate=*) [ "$level" = gate ] && { gates+=("${line#gate=}"); always+=(0); } ;;
      gate.full=*) [ "$level" = gate.full ] && { gates+=("${line#gate.full=}"); always+=(0); } ;;
      gate.always=*) gates+=("${line#gate.always=}"); always+=(1) ;;
      port=*) ports+=("${line#port=}") ;;
      mutation=*) mutation+=("${line#mutation=}") ;;
      diff_base=*) diff_base=${line#diff_base=} ;;
      docs_only=*) docs_only=${line#docs_only=} ;;
      slow_limit=*) slow_limit=${line#slow_limit=} ;;
      slow_mark=*) slow_mark=${line#slow_mark=} ;;
      junit=*) junits+=("${line#junit=}") ;;
      alone.*=*) g=${line#alone.}; alone_globs+=("${g%%=*}"); alone_cmds+=("${g#*=}") ;;
      alone=*) alone=${line#alone=} ;;
      gate.docs=*) docs_gates+=("${line#gate.docs=}") ;;
      before=*) before+=("${line#before=}") ;;
    esac
  done < "$conf"
fi
if [ -n "$slow_limit" ] && ! [[ "$slow_limit" =~ ^[0-9]+(\.[0-9]+)?$ ]]; then
  echo "run-gates: slow_limit=$slow_limit in $conf is not a number of seconds" >&2; exit 2
fi
[ ${#gates[@]} -gt 0 ] || { echo "run-gates: no $level= lines in $conf" >&2; exit 2; }
# WORKFLOW_BASE, for every gate: where this branch's own changes start. diff_base= lists the branches a branch can
# start from, narrowest first, the trunk last ("feature/* main" by default): the base is the closest merge base of
# HEAD with any of them but its own branch, so a task branch gets its feature branch's fork point and a feature branch
# its trunk's. On the trunk itself it is what the trunk's remote holds, or with nothing ahead of that, main: commits made
# straight on a release branch are checked too. With no change since the base the range is empty (WORKFLOW_BASE is HEAD). When
# no branch resolves, a project with a mutation gate stops here: it must not pass on nothing.
head=$(git -C "$root" rev-parse -q --verify HEAD 2>/dev/null)
own=$(git -C "$root" symbolic-ref -q --short HEAD 2>/dev/null)
base_from() { # <patterns, trunk last>: the closest merge base with any of them but the own branch; HEAD on the trunk
  local trunk=${1##* } best='' held='' ref mb p patterns=()
  [ -n "$head" ] || return 0
  if [ "$own" = "$trunk" ]; then
    for ref in "refs/remotes/origin/$trunk" refs/heads/main refs/remotes/origin/main; do
      [ "$ref" != "refs/heads/$own" ] || continue
      mb=$(git -C "$root" merge-base HEAD "$ref" 2>/dev/null) || continue
      [ "$mb" = "$head" ] || { echo "$mb"; return 0; }
    done
    echo "$head"; return 0
  fi
  for p in $1; do patterns+=("refs/heads/$p"); done
  while IFS= read -r ref; do
    [ -n "$ref" ] && [ "$ref" != "$own" ] || continue
    # A branch that already holds HEAD isn't where it started; only when every one does has HEAD no changes of its own.
    git -C "$root" merge-base --is-ancestor HEAD "$ref" && { held=1; continue; }
    mb=$(git -C "$root" merge-base HEAD "$ref" 2>/dev/null) || continue
    if [ -z "$best" ] || git -C "$root" merge-base --is-ancestor "$best" "$mb"; then best=$mb; fi
  done < <(git -C "$root" for-each-ref --format='%(refname:short)' "${patterns[@]}")
  [ -z "$best" ] && [ -n "$held" ] && best=$head
  echo "$best"
}
# A merge HEAD checks only its merged-in task (HEAD^1 is the base) when the run is on a feature branch (a non-trunk
# diff_base pattern) or is a --done run, and the merged-in parent is not held by the trunk, the local branch or its
# remote-tracking ref (a merge of the trunk into the branch keeps the phase's own base, from base_from).
merged_first_parent() {
  local trunk=${diff_base##* } p ok='' ref
  [ -n "$done_file" ] && ok=1
  for p in $diff_base; do
    [ "$p" = "$trunk" ] && continue
    # shellcheck disable=SC2254
    case $own in $p) ok=1 ;; esac
  done
  [ -n "$ok" ] || return 1
  git -C "$root" rev-parse -q --verify "$head^2" >/dev/null 2>&1 || return 1
  for ref in "refs/heads/$trunk" "refs/remotes/origin/$trunk"; do
    git -C "$root" rev-parse -q --verify "$ref" >/dev/null 2>&1 || continue
    ! git -C "$root" merge-base --is-ancestor "$head^2" "$ref" || return 1
  done
  return 0
}
if [ -n "$since" ]; then
  WORKFLOW_BASE=$(git -C "$root" rev-parse -q --verify "$since^{commit}" 2>/dev/null) || {
    echo "run-gates: --since $since is not a commit" >&2; exit 2; }
elif [ -n "$head" ] && [ -z "$full" ] && merged_first_parent; then
  WORKFLOW_BASE=$(git -C "$root" rev-parse "$head^1")
else
  WORKFLOW_BASE=$(base_from "$diff_base")
fi
if [ -z "$WORKFLOW_BASE" ] && { [ ${#mutation[@]} -gt 0 ] || [ -n "$(git -C "$root" log -1 -E --grep='^Tests:[[:blank:]]*(T[0-9]|[^[:blank:]]+[[:blank:]]*$)' --format=%H HEAD 2>/dev/null)" ]; }; then
  echo "run-gates: WORKFLOW_BASE: no branch in diff_base=$diff_base to diff against from ${own:-this HEAD}; the test check and mutation gates can't check nothing (set diff_base= in $conf)" >&2
  exit 2
fi
export WORKFLOW_BASE
# Where the test stage ever ran (a commit with a `Tests:` line in HEAD's history), `wf test-check` is the first gate,
# never dropped by --skip: stubs or skips left, and changes to the tester's tests (guides/testing.md §7).
test_check=''
if [ -n "$(git -C "$root" log -1 -E --grep='^Tests:[[:blank:]]*(T[0-9]|[^[:blank:]]+[[:blank:]]*$)' --format=%H HEAD 2>/dev/null)" ]; then
  test_check=1
  gates=("$(printf '%q' "$(cd "$(dirname "$0")" && pwd)/wf") test-check --base \"\$WORKFLOW_BASE\"" "${gates[@]}")
  always=(1 "${always[@]}")
fi
# A mutation= line is a gate that runs last and is never dropped by --skip.
for m in ${mutation[@]+"${mutation[@]}"}; do gates+=("$m"); always+=(1); done
# The workflow's scripts, for a gate line that runs one (`wf`, the wrapper of the Go tool).
export WORKFLOW_SCRIPTS
WORKFLOW_SCRIPTS=$(cd "$(dirname "$0")" && pwd)
WORKFLOW_SLOT=${WORKFLOW_SLOT:-0}
# One to five digits, read as decimal, and each port's base + the slot at most 65535.
if ! [[ "$WORKFLOW_SLOT" =~ ^[0-9]{1,5}$ ]]; then
  echo "run-gates: WORKFLOW_SLOT must be a whole number of one to five digits, not '${WORKFLOW_SLOT:0:40}'" >&2
  exit 2
fi
WORKFLOW_SLOT=$((10#$WORKFLOW_SLOT))
export WORKFLOW_SLOT
for p in ${ports[@]+"${ports[@]}"}; do
  if ! [[ "$p" =~ ^([A-Za-z_][A-Za-z0-9_]*):([0-9]+)$ ]]; then
    echo "run-gates: port=$p in $conf is not <ENV VAR>:<base port> (port=VITE_PORT:1430)" >&2
    exit 2
  fi
  if [ $(( 10#${BASH_REMATCH[2]} + WORKFLOW_SLOT )) -gt 65535 ]; then
    echo "run-gates: WORKFLOW_SLOT $WORKFLOW_SLOT gives no port: $p's base + the slot must be at most 65535" >&2
    exit 2
  fi
  export "${BASH_REMATCH[1]}=$(( 10#${BASH_REMATCH[2]} + WORKFLOW_SLOT ))"
done

# The files the gates will check: the tree's hash, only when nothing is uncommitted or untracked.
clean_tree() { [ -z "$(git -C "$root" status --porcelain 2>/dev/null)" ] && git -C "$root" rev-parse -q --verify 'HEAD^{tree}' 2>/dev/null; }
# The gate list as the saved pass names it: an always gate is marked, so marking one is a change to the list. A list
# with no always gate hashes as it did before they existed, so its saved passes still count.
# test_check and a mutation gate read history from WORKFLOW_BASE, so their pass holds only for the same base.
# gates_list_id is the list alone: a docs-only run matches on it, since a base that moved (a done run after a merge)
# must not make a docs-only change re-run every gate and the mutation gate over the whole phase.
gates_list() {
  for i in "${!gates[@]}"; do
    if [ "${always[$i]}" = 1 ]; then printf 'always:%s\n' "${gates[$i]}"; else printf '%s\n' "${gates[$i]}"; fi
  done
}
gates_list_id=$(gates_list | git hash-object --stdin)
gates_id=$({
  gates_list
  reads_base=0
  # The patterns open with a parenthesis: bash 3.2 (macOS) ends $( ) at a case pattern's own closing one.
  for g in "${gates[@]}"; do case $g in (*WORKFLOW_BASE*) reads_base=1 ;; esac; done
  if [ ${#mutation[@]} -gt 0 ] || [ -n "$test_check" ] || [ "$reads_base" = 1 ]; then printf 'base:%s\n' "$WORKFLOW_BASE"; fi
} | git hash-object --stdin)
saved="$(git -C "$root" rev-parse --path-format=absolute --git-common-dir 2>/dev/null)/workflow-gates/passed"

write_done() { # <how the gates passed>
  [ -n "$done_file" ] || return 0
  if grep -qF -- " $done_task done: " "$done_file"; then
    echo "gates: $done_task already has a done line"
  else
    sha=$(git -C "$root" rev-parse --short HEAD 2>/dev/null || echo "no commit")
    printf -- '- %s %s done: gates passed at %s%s\n' "$(date '+%Y-%m-%d %H:%M')" "$done_task" "$sha" "$1" >> "$done_file"
  fi
}

# A saved pass for these files and gates ends the run here.
saved_pass() {
  tree=$(clean_tree)
  if [ -z "$force" ] && [ -n "$tree" ] && grep -qxF -- "$tree $gates_id" "$saved" 2>/dev/null; then
    echo "gates: all ${#gates[@]} passed on these files before (saved pass, tree ${tree:0:8}); --force runs them again"
    write_done " (saved pass)"
    exit 0
  fi
}
# docs_from: the saved pass's tree this one differs from only in docs_only paths (the most recent such pass), or empty.
docs_from=''
docs_since_pass() {
  docs_from=''
  [ -z "$force" ] && [ -n "$tree" ] && [ -n "$docs_only" ] && [ ${#docs_gates[@]} -gt 0 ] && [ -f "$saved" ] || return 0
  local old changed
  while read -r old; do
    # Both names of a rename, unquoted: a path moved out of the docs is a change outside them.
    changed=$(git -C "$root" -c core.quotePath=false diff --no-renames --name-only "$old" "$tree" 2>/dev/null) || continue
    [ -n "$changed" ] || continue
    if ! printf '%s\n' "$changed" | grep -Evq -- "$docs_only"; then docs_from=$old; return 0; fi
  done < <(awk -v id="list:$gates_list_id" '$2 == id { t[n++] = $1 } END { for (i = n - 1; i >= 0; i--) print t[i] }' "$saved")
}
saved_pass
docs_since_pass

# The lock: a symbolic link made in one step, its target naming the holder ("<pid> <date> <time> <process group>").
lock="$(git -C "$root" rev-parse --absolute-git-dir 2>/dev/null || echo "$root")/workflow-gates.lock"
me="$$ $(date '+%Y-%m-%d %H:%M:%S') $(ps -o pgid= -p $$ 2>/dev/null | tr -d ' ')"
holder_of() { local pid since; read -r pid since <<<"$1"; printf 'pid %s, since %s' "$pid" "${since% *}"; }
# take_over <the lock's target as read>: under a guard folder (mkdir is one step, so one run at a time), remove the
# lock only if it still names the holder that was read as gone, so a lock another run has just taken is never touched.
# A guard left by a run that died inside it is cleared after a minute. The gone run's process group is stopped when it
# led its own (its group id is its pid, and no other group can have that id while it has members); otherwise a warning.
take_over() {
  local seen="$1" guard="$lock.takeover" pid pgid
  if ! mkdir "$guard" 2>/dev/null; then
    [ -n "$(find "$guard" -maxdepth 0 -mmin +1 2>/dev/null)" ] && rmdir "$guard" 2>/dev/null
    return 0
  fi
  if { [ -L "$lock" ] || [ -e "$lock" ]; } && [ "$(readlink "$lock" 2>/dev/null)" = "$seen" ]; then
    rm -rf "$lock"
    read -r pid _ _ pgid <<<"$seen"
    if [ -z "$pid" ]; then
      echo "run-gates: taking over a lock that names no holder" >&2
    elif [ -n "$pgid" ] && [ "$pgid" = "$pid" ] && kill -0 -- "-$pgid" 2>/dev/null; then
      echo "run-gates: taking over the lock of pid $pid, which is gone; stopping what is left of its process group $pgid" >&2
      kill -- "-$pgid" 2>/dev/null
    else
      echo "run-gates: taking over the lock of pid $pid, which is gone; what its gates started (a server on a port) may still be running" >&2
    fi
  fi
  rmdir "$guard"
}
waited='' deadline=''
while :; do
  # `ln -s` into a folder makes the link inside it and succeeds: a folder at the lock's path names no holder.
  if [ -d "$lock" ] && [ ! -L "$lock" ]; then take_over ""; sleep 0.05; continue; fi
  ln -s "$me" "$lock" 2>/dev/null && break
  owner=$(readlink "$lock" 2>/dev/null)
  pid=${owner%% *}
  if ! kill -0 "$pid" 2>/dev/null; then
    # Gone between the link and the read, a lock that names no holder, or a holder that is gone.
    [ -e "$lock" ] || [ -L "$lock" ] || continue
    take_over "$owner"; sleep 0.05; continue
  fi
  if [ -z "$wait" ]; then
    echo "run-gates: gates are already running in this checkout ($(holder_of "$owner")); --wait waits for them" >&2
    exit 3
  fi
  if [ -z "$waited" ]; then
    echo "run-gates: waiting for the gates of $(holder_of "$owner")" >&2
    waited=1 deadline=$(( $(date +%s) + wait ))
  elif [ "$(date +%s)" -ge "$deadline" ]; then
    echo "run-gates: still held after ${wait}s by $(holder_of "$owner"); giving up" >&2
    exit 3
  fi
  sleep 0.5
done
trap '[ "$(readlink "$lock" 2>/dev/null)" = "$me" ] && rm -f "$lock"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
# The run waited for gates on these files: they may have saved a pass.
[ -z "$waited" ] || { saved_pass; docs_since_pass; }
# Only docs changed since a saved pass: the docs gates stand in for the rest, and none of them is skipped.
if [ -n "$docs_from" ]; then
  echo "gates: only docs changed since a saved pass (tree ${docs_from:0:8}); running the ${#docs_gates[@]} docs gate(s); --force runs them all"
  gates=("${docs_gates[@]}") always=()
  for _ in "${docs_gates[@]}"; do always+=(1); done
fi

if [ -z "$docs_from" ]; then
  for b in ${before[@]+"${before[@]}"}; do
    (cd "$root" && bash -c "$b") 2>&1 || echo "gates: before=$b exited $?; the gates run anyway"
  done
fi

load() { LC_ALL=C uptime | LC_ALL=C sed -nE 's/.*load averages?: *([0-9]+[.,][0-9]+).*/\1/p' | tr , .; }
load_start=$(load)
echo "gates: load ${load_start:-?} at start, $(getconf _NPROCESSORS_ONLN 2>/dev/null || echo '?') cores"
loads() { printf '(load %s at start, %s at end)' "${load_start:-?}" "$(load)"; }

[ -n "$logs" ] || logs="${TMPDIR:-/tmp}/workflow-gates/$(basename "$root")-$(date +%Y%m%d-%H%M%S)-$$"
mkdir -p "$logs"

# alone_command <report path>: the command that runs one failed test of that report alone: the first alone.<glob>=
# whose glob matches the path, else the plain alone= line; empty when neither fits.
alone_command() {
  local k
  for k in "${!alone_globs[@]}"; do
    # shellcheck disable=SC2053
    [[ $1 == ${alone_globs[$k]} ]] && { printf '%s' "${alone_cmds[$k]}"; return; }
  done
  printf '%s' "$alone"
}

# run_alone <report> <test> <log>: runs the test alone, by the command for its report. Sets alone_state: passed, failed,
# norun (no test ran; alone_why says why) or nocommand; alone_secs, the test's own time; alone_out, its output folder.
run_alone() {
  local cmd_alone status start none='no tests? (to run|found|matched)|no test files found|0 tests? (run|ran|executed)'
  # A log that shows a test result: its runner counted passed or failed tests.
  local ran='[0-9]+ (tests? )?(passed|failed)|test result:|Tests +[0-9]|Summary \['
  alone_state='' alone_why='' alone_secs='' alone_out=${3%.log}-out
  cmd_alone=$(alone_command "$1")
  [ -n "$cmd_alone" ] || { alone_state=nocommand; return; }
  # The name reaches the command through the environment, never through %q inside quotes (macOS bash turns "›" into
  # $'\342...'); {test}, {test_re}, {test_title_re} and {out} in the line become references to these, quoted to suit
  # their place.
  cmd_alone=$("$WORKFLOW_SCRIPTS/wf" alone render "$cmd_alone")
  mkdir -p "$alone_out"
  start=$(date +%s)
  (cd "$root" && ALONE_TEST="$2" ALONE_TEST_RE="$("$WORKFLOW_SCRIPTS/wf" alone regex "$2")" \
    ALONE_TEST_TITLE_RE="$("$WORKFLOW_SCRIPTS/wf" alone title "$2")" \
    ALONE_OUT="$alone_out" bash -c "$cmd_alone") > "$3" 2>&1 < /dev/null
  status=$?
  alone_secs=$(sed -nE 's/^took ([0-9]+(\.[0-9]+)?)s$/\1/p' "$3" | tail -1)
  [ -n "$alone_secs" ] || alone_secs=$(( $(date +%s) - start ))
  if grep -Eiq "$none" "$3" || { [ $status -ne 0 ] && ! grep -Eq "$ran" "$3"; }; then
    # The runner never started the test (an argument error, no match, a missing command).
    alone_state=norun
    alone_why=$(grep -Eio -m1 "$none" "$3" | head -1)
    [ -n "$alone_why" ] || alone_why=$(grep -Eim1 'error|invalid|unknown|unrecognized|not found|usage' "$3")
    [ -n "$alone_why" ] || alone_why=$(grep -m1 . "$3")
    [ -n "$alone_why" ] || alone_why='the command printed nothing'
  elif [ $status -eq 0 ]; then alone_state=passed
  else alone_state=failed; fi
}

can_run_alone() { [ -n "$alone" ] || [ ${#alone_globs[@]} -gt 0 ]; }

# classify_failures <marker> <gate number>: with alone= or alone.<glob>= set, run each test the gate's reports name as
# failed alone (five at most), only to say whether it fails by itself; the gate has failed and stays failed either way.
# A run that found no test says "couldn't run alone", never "fails alone".
classify_failures() {
  [ "$level" = gate ] && can_run_alone && [ ${#junits[@]} -gt 0 ] || return 0
  local names rep t k=0 log
  names=$(cd "$root" && "$WORKFLOW_SCRIPTS/wf" junit failed --with-report --newer-than "$1" "${junits[@]}" 2>/dev/null | head -5)
  while IFS=$'\t' read -r rep t; do
    [ -n "$t" ] || continue
    k=$((k + 1)); log=$(printf '%s/%02d-alone-%d.log' "$logs" "$2" "$k")
    run_alone "$rep" "$t" "$log"
    case $alone_state in
      nocommand) echo "couldn't run alone: $t — no alone.<glob>= or alone= line fits its report $rep" ;;
      norun) echo "couldn't run alone: $t — $alone_why (log $log)" ;;
      passed) echo "flaky: $t — to the tester (isolation or timing), not a rerun (log $log; rerun output $alone_out)" ;;
      failed) echo "fails alone too: $t (log $log; rerun output $alone_out; the failed run's own output folder is untouched when the line writes to {out})" ;;
    esac
  done <<<"$names"
}

# time_together <gate number> <names>: runs each of the tests once, slow_together at a time, and leaves the seconds of
# each that passed in <logs>/<gate>-slow-<n>.beside. Within the limit beside others is within it alone, when nothing is
# taken off for a busy computer: the others are part of what makes it busy.
slow_together=8
time_together() {
  local rep t secs k worker log whole
  for ((worker = 0; worker < slow_together; worker++)); do
    (
      k=0
      while IFS=$'\t' read -r rep t secs; do
        k=$((k + 1))
        [ $((k % slow_together)) -eq "$worker" ] && [ $k -le "${WORKFLOW_SLOW_ALONE:-1000}" ] || continue
        log=$(printf '%s/%02d-slow-%d' "$logs" "$1" "$k")
        run_alone "$rep" "$t" "$log-beside.log"
        [ "$alone_state" = passed ] || continue
        whole=$(sed -nE 's/^([0-9]+(\.[0-9]+)?)s passed, the computer was .*/\1/p' "$log-beside.log" | tail -1)
        echo "${whole:-$alone_secs}" > "$log.beside"
      done <<<"$2"
    ) &
  done
  wait
}

# judge_slow <marker> <gate number>: a task's gates leave the slow tests out, so a test over slow_limit in a report this
# gate wrote is one nobody marked, unless only the busy computer made it slow: its time alone decides. Prints a line for
# each; fails when one is over the limit alone too, or its time alone isn't known.
judge_slow() {
  local names rep t secs k=0 log bad=0 code best over beside
  over=$(awk -v l="$slow_limit" -v s="${slower:-1}" 'BEGIN { print l * (s > 1 ? s : 1) }')
  names=$(cd "$root" && "$WORKFLOW_SCRIPTS/wf" junit slow --with-report --limit "$over" \
    ${slow_mark:+--exempt "$slow_mark"} --newer-than "$1" "${junits[@]}" 2>&1); code=$?
  [ $code -ne 0 ] || return 0
  [ $code -eq 1 ] || { echo "$names"; return 1; }
  if can_run_alone && [ "$(grep -c . <<<"$names")" -gt "$slow_together" ]; then time_together "$2" "$names"; fi
  while IFS=$'\t' read -r rep t secs; do
    k=$((k + 1)); log=$(printf '%s/%02d-slow-%d.log' "$logs" "$2" "$k")
    if beside=$(cat "${log%.log}.beside" 2>/dev/null) && awk -v a="$beside" -v l="$slow_limit" 'BEGIN { exit !(a + 0 <= l + 0) }'; then
      echo "note: $t took ${secs}s among the others and ${beside}s beside $((slow_together - 1)) others; the computer was busy, the test isn't slow"
      continue
    fi
    if [ $k -gt "${WORKFLOW_SLOW_ALONE:-1000}" ] || ! can_run_alone; then
      echo "slow: $t took ${secs}s, over slow_limit=${slow_limit}s and not marked slow ($rep)"; bad=1; continue
    fi
    best=''
    for _ in 1 2 3; do
      run_alone "$rep" "$t" "$log"
      [ "$alone_state" = passed ] || break
      best=$(awk -v a="$alone_secs" -v b="$best" 'BEGIN { print (b == "" || a + 0 < b + 0) ? a : b }')
      awk -v a="$best" -v l="$slow_limit" 'BEGIN { exit !(a + 0 > l + 0) }' || break
    done
    alone_secs=$best
    if [ "$alone_state" != passed ]; then
      echo "slow: $t took ${secs}s, over slow_limit=${slow_limit}s and not marked slow; alone: ${alone_why:-$alone_state} (log $log)"; bad=1
    elif awk -v a="$alone_secs" -v l="$slow_limit" 'BEGIN { exit !(a + 0 > l + 0) }'; then
      echo "slow: $t took ${secs}s, ${alone_secs}s alone at best, over slow_limit=${slow_limit}s and not marked slow (log $log)"; bad=1
    else
      echo "note: $t took ${secs}s among the others and ${alone_secs}s alone; the computer was busy, the test isn't slow"
    fi
  done <<<"$names"
  return $bad
}

total=${#gates[@]} ran=0 skipped=0 i=0 failed=()
for j in "${!gates[@]}"; do
  cmd=${gates[$j]}
  i=$((i + 1))
  if [ -n "$skip" ] && [ "${always[$j]}" = 0 ] && echo "$cmd" | grep -Eq -- "$skip"; then
    printf 'skip %d/%d %s\n' "$i" "$total" "$cmd"; skipped=$((skipped + 1)); continue
  fi
  log=$(printf '%s/%02d.log' "$logs" "$i")
  start=$(date +%s)
  marker="$logs/.started"; : > "$marker"
  slower='' clock=''
  if [ "$level" = gate ] && [ -n "$slow_limit" ] && [ ${#junits[@]} -gt 0 ]; then
    rm -f "$logs/.ended"
    "$WORKFLOW_SCRIPTS/wf" slowdown "$logs/.ended" > "$logs/.slowdown" 2>/dev/null & clock=$!
  fi
  (cd "$root" && bash -c "$cmd") > "$log" 2>&1
  status=$?
  secs=$(( $(date +%s) - start ))
  if [ -n "$clock" ]; then
    : > "$logs/.ended"; wait "$clock"; slower=$(cat "$logs/.slowdown")
    # A gate shorter than the limit has no test over it, and says nothing about the computer.
    awk -v s="$secs" -v l="$slow_limit" 'BEGIN { exit !(s + 0 >= l + 0) }' || slower=1
  fi
  slow_out=''
  if [ $status -eq 0 ] && [ "$level" = gate ] && [ -n "$slow_limit" ] && [ ${#junits[@]} -gt 0 ]; then
    slow_out=$(judge_slow "$marker" "$i") || status=1
  fi
  if [ $status -ne 0 ] && [ -n "$slow_out" ]; then
    printf 'FAIL %d/%d %s (%ds, a test over slow_limit)\n%s\n' "$i" "$total" "$cmd" "$secs" "$slow_out"
    if [ -n "$every" ]; then failed+=("$i/$total"); continue; fi
    printf -- '---\ngates: failed at %d/%d; mark each slow test slow (guides/testing.md §8) so a task'"'"'s gates leave it out, or make it faster; later gates not run %s\n' "$i" "$total" "$(loads)"
    exit 1
  fi
  if [ $status -ne 0 ]; then
    printf 'FAIL %d/%d %s (%ds, exit %d)\nlog: %s\n--- last %d lines ---\n' "$i" "$total" "$cmd" "$secs" "$status" "$log" "$tail_n"
    tail -n "$tail_n" "$log"
    classify_failures "$marker" "$i"
    if [ -n "$every" ]; then failed+=("$i/$total"); continue; fi
    printf -- '---\ngates: failed at %d/%d; later gates not run %s\n' "$i" "$total" "$(loads)"
    exit 1
  fi
  printf 'ok   %d/%d %s (%ds)\n' "$i" "$total" "$cmd" "$secs"
  [ -z "$slow_out" ] || echo "$slow_out"
  ran=$((ran + 1))
done

if [ ${#failed[@]} -gt 0 ]; then
  printf -- '---\ngates: %d failed (%s), every gate ran %s\n' "${#failed[@]}" "${failed[*]}" "$(loads)"
  echo "logs: $logs" >&2
  exit 1
fi
[ $ran -gt 0 ] || { echo "run-gates: every gate was skipped, nothing was checked" >&2; exit 2; }
if [ $skipped -gt 0 ]; then echo "gates: all $ran passed, $skipped skipped $(loads)"; else echo "gates: all $ran passed $(loads)"; fi
echo "logs: $logs" >&2
if [ $skipped -gt 0 ]; then
  [ -z "$done_file" ] || echo "gates: done line not written for $done_task: $skipped gate(s) skipped; run them all"
  exit 0
fi
# Save the pass only when the gates left the files as they found them (a formatter that rewrote one did not check
# what is committed). Otherwise say why, naming the files: a gate's output (files left by a tool in the tree) would otherwise
# keep every pass from being saved, unseen.
if [ -n "$tree" ] && [ "$(clean_tree)" = "$tree" ]; then
  mkdir -p "$(dirname "$saved")" && printf '%s %s\n%s list:%s\n' "$tree" "$gates_id" "$tree" "$gates_list_id" >> "$saved"
else
  { echo "gates: pass not saved, the tree was not clean $([ -n "$tree" ] && echo after || echo before) the gates (ignore a gate's output, commit the rest):"
    git -C "$root" status --porcelain 2>/dev/null | head -5 | sed 's/^/  /'; } >&2
fi
how=''
[ "$level" = gate.full ] && how=' (full)'
if [ -n "$docs_from" ]; then write_done " (saved pass ${docs_from:0:8}, docs checked)$how"; else write_done "$how"; fi
exit 0
