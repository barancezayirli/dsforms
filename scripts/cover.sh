#!/bin/bash
# Fails when less of a package than its minimum is run by the tests: 90% for a package the sensitive= line of
# .claude/workflow.conf holds, 80% elsewhere and for main.go's. A line counts whichever package's test runs it (owner,
# 2026-12-29), so only the tests of all packages together can be judged. What the tooling= line holds is left out. A
# package that no test runs counts as 0, and every other has to be there with a figure, or with "[no statements]".
#   scripts/cover.sh                     runs every package's tests, and judges what they ran. Before a release
#   scripts/cover.sh --counts <folder>   judges what tests ran that wrote their counts there
#   scripts/cover.sh <file>              judges a saved `go tool covdata percent`
#   scripts/cover.sh --own <file>        shows a saved `go test -cover` of some packages, and judges none
#   scripts/cover.sh --ran <file>        refuses a run, saved by `go test -cover -json`, with a package whose tests never ran
#   scripts/cover.sh --packages          the packages that are judged, as `go test -coverpkg` wants them
cd "$(dirname "$0")/.." || exit 1
module=$(go list -m) || exit 1
# A TestMain that ends the process by itself passes, whatever its tests are: go test then says "ok" with no figure. Where
# no test was chosen it says one, and of a package that has none it does not say "ok".
ran() {
  jq -rn --arg module "$module" '
    reduce (inputs | select(.Test == null and .Action == "output")) as $one ({}; .[$one.Package // ""] += $one.Output)
    | to_entries[] | "ok  \t\(.key)\t" as $closing
    | select(any(.value | split("\n")[]; contains($closing) and (contains("\tcoverage: ") | not)))
    | "under  \(if .key == $module then "." else .key | ltrimstr($module + "/") end)  passed, and none of its tests ran"' "$1" |
    { ! grep .; }
  [ "${PIPESTATUS[*]}" = "0 0" ]
}
if [ "$1" = --ran ]; then ran "$2"; exit; fi
all=$(go list ./...) || exit 1
# The pattern goes by the environment: awk reads the backslashes of a -v value itself.
packages=$(TOOLING=$(sed -n 's/^tooling=//p' .claude/workflow.conf) awk -v module="$module" '
  { dir = $0 == module ? "." : substr($0, length(module) + 2) }
  ENVIRON["TOOLING"] == "" || (dir "/") !~ ENVIRON["TOOLING"]' <<< "$all")
[ -n "$packages" ] || { echo "cover: there is no package to judge" >&2; exit 1; }
if [ "$1" = --packages ]; then
  echo "${packages//$'\n'/,}"
  exit
fi
sensitive=$(.claude/workflow/scripts/wf sensitive-dirs) || exit 1
own='' counts='' out=work/cover.txt
case $1 in
  --own) own=1 out=$2 given=$2 want=2 ;;
  --counts) counts=$2 given=$2 want=2 ;;
  *) out=${1:-$out} given=$1 want=1 ;;
esac
if [ $# -gt 0 ]; then
  if [ $# -ne $want ] || [ ! -s "$given" ]; then echo "cover: it needs one file or folder that has something in it"; exit 1; fi
else
  counts=work/counts
  rm -rf "$counts" && mkdir -p "$counts" || exit 1
  go test -cover -coverpkg="${packages//$'\n'/,}" -count=1 -timeout 30m -json ./... -args -test.gocoverdir="$PWD/$counts" > work/cover.jsonl
  status=$?
  scripts/test-log.sh work/cover.jsonl || exit 1
  [ $status -eq 0 ] || { echo "cover: the tests failed"; exit 1; }
  ran work/cover.jsonl || exit 1
fi
if [ -n "$counts" ]; then
  mkdir -p work && go tool covdata percent -i="$counts" > "$out" || exit 1
fi
# covdata says only the name of a package without a statement, and goes on in that line with the next one. Output that was
# cut off can end in a name too, so whether there is none is asked of Go.
blank=$'\t'
empty=$(grep -oE "$module[^[:space:]]*$blank$blank($blank|\$)" "$out" | tr -d '\t' | while read -r pkg; do
  go list -f '{{range .GoFiles}}{{$.Dir}}/{{.}}{{"\n"}}{{end}}' "$pkg" | {
    while read -r file; do go tool cover -mode=set "$file" || echo 'NumStmt: 1, // unknown'; done
  } | awk '/^\tNumStmt: / { on = 1; next } on && /^\t}/ { on = 0 } /unknown$/ || (on && $1 + 0 > 0) { some = 1 } { any = 1 } END { exit some || !any }' && echo "$pkg"
done)
PACKAGES=$packages EMPTY=$empty SENSITIVE=$sensitive awk -v module="$module" -v own="$own" '
  function folder(pkg) { return pkg == module ? "." : substr(pkg, length(module) + 2) }
  function least(dir) { return (dir != "." && dir in high) ? 90 : 80 }
  BEGIN {
    n = split(ENVIRON["SENSITIVE"], s, "\n"); for (i = 1; i <= n; i++) high[s[i]] = 1
    many = split(ENVIRON["PACKAGES"], all, "\n"); for (i = 1; i <= many; i++) judged[folder(all[i])] = 1
    n = split(ENVIRON["EMPTY"], e, "\n"); for (i = 1; i <= n; i++) empty[e[i]] = 1
    if (own) print "cover: what each package has of its own tests alone. The minimum counts the tests of every package, so it is not judged here:"
  }
  function says(pkg, text, dir, figure, pct) {
    any = 1
    dir = folder(pkg)
    if (!(dir in judged)) return
    if (text ~ /coverage: \[no statements\]$/ || (text == "" && pkg in empty)) { measured[dir] = 1; return }
    if (text !~ /coverage: [0-9.]+% of statements$/) { if (own) printf "own    %-32s no figure\n", dir; return }
    measured[dir] = 1
    split(text, figure, /coverage: |%/)
    pct = figure[2] + 0
    if (own) printf "own    %-32s %5.1f%%  (minimum of all together %d%%)\n", dir, pct, least(dir)
    else if (pct < least(dir)) { printf "under  %-32s %5.1f%%  (minimum %d%%)\n", dir, pct, least(dir); bad = 1 }
    else printf "ok     %-32s %5.1f%%\n", dir, pct
  }
  /^(FAIL|--- FAIL)/ { failed = 1 }
  # So says go test -coverpkg, of all those packages together: no figure of any.
  /of statements in / { any = 1; next }
  {
    pkg = text = ""
    for (i = 1; i <= NF; i++) {
      if ($i != module && index($i, module "/") != 1) { text = text " " $i; continue }
      if (pkg != "") says(pkg, text)
      pkg = $i; text = ""
    }
    if (pkg != "") says(pkg, text)
  }
  END {
    if (failed) { print "cover: the output holds a failure"; exit 1 }
    if (!any) { print "cover: no package reported coverage"; exit 1 }
    if (own) exit 0
    for (i = 1; i <= many; i++) {
      dir = folder(all[i])
      if (!(dir in measured)) { printf "under  %-32s no figure in the output\n", dir; bad = 1 }
    }
    exit bad
  }' "$out"
