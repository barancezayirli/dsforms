#!/bin/bash
# Fails when a package's tests cover less than its minimum: 90% for a package the sensitive= line of
# .claude/workflow.conf holds, 80% elsewhere. Tooling is left out. Run before a release.
#   scripts/cover.sh            runs every package's tests with coverage
#   scripts/cover.sh <file>     judges a saved `go test -cover` output instead
cd "$(dirname "$0")/.." || exit 1
module=$(go list -m) || exit 1
sensitive=$(.claude/workflow/scripts/wf sensitive-dirs) || exit 1
# One line: macOS's awk refuses a newline in a -v value. No package folder here has a space.
sensitive=${sensitive//$'\n'/ }
out=${1:-work/cover.txt}
if [ $# -eq 0 ]; then
  mkdir -p work
  go test -cover -count=1 -timeout 5m ./... > "$out" 2>&1 || { tail -n 40 "$out"; echo "cover: the tests failed"; exit 1; }
fi
awk -v module="$module" -v sensitive="$sensitive" '
  BEGIN { n = split(sensitive, s, " "); for (i = 1; i <= n; i++) high[s[i]] = 1 }
  {
    pkg = ""
    for (i = 1; i <= NF; i++) if (index($i, module) == 1) { pkg = $i; break }
    if (pkg == "" || !match($0, /coverage: [0-9.]+%/)) next
    pct = substr($0, RSTART + 10, RLENGTH - 11) + 0
    dir = pkg == module ? "." : substr(pkg, length(module) + 2)
    if (dir == "internal/astcheck" || dir == "internal/oldname" || dir == "internal/dirstate") next
    min = (dir in high) ? 90 : 80; seen++
    if (pct < min) { printf "under  %-32s %5.1f%%  (minimum %d%%)\n", dir, pct, min; bad = 1 }
    else printf "ok     %-32s %5.1f%%\n", dir, pct
  }
  END { if (!seen) { print "cover: no package reported coverage"; exit 1 } exit bad }' "$out"
