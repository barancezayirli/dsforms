#!/bin/bash
# Fails when a package's tests cover less than its minimum: 90% for a package the sensitive= line of
# .claude/workflow.conf holds, 80% elsewhere and for main.go's. What the tooling= line holds is left out.
# A package without tests counts as 0, and every package of the module has to be in the output with a
# figure, or with "[no statements]". Run before a release.
#   scripts/cover.sh            runs every package's tests with coverage
#   scripts/cover.sh <file>     judges a saved `go test -cover` output instead
#   scripts/cover.sh --only <file>   the same for the packages it names, and asks for no other
cd "$(dirname "$0")/.." || exit 1
module=$(go list -m) || exit 1
sensitive=$(.claude/workflow/scripts/wf sensitive-dirs) || exit 1
# One line: macOS's awk refuses a newline in a -v value. No package folder here has a space.
sensitive=${sensitive//$'\n'/ }
tooling=$(sed -n 's/^tooling=//p' .claude/workflow.conf)
packages=$(go list ./...) || exit 1
if [ "$1" = --only ]; then
  shift
  [ $# -eq 1 ] && [ -s "$1" ] || { echo "cover: --only needs a file with something in it"; exit 1; }
  packages=$(awk -v module="$module" '{ for (i = 1; i <= NF; i++) if ($i == module || index($i, module "/") == 1) { print $i; next } }' "$1" | sort -u)
fi
out=${1:-work/cover.txt}
if [ $# -eq 0 ]; then
  mkdir -p work
  go test -cover -count=1 -timeout 10m ./... > "$out" 2>&1 || { tail -n 40 "$out"; echo "cover: the tests failed"; exit 1; }
fi
# The pattern goes by the environment: awk reads the backslashes of a -v value itself.
TOOLING=$tooling PACKAGES=$packages awk -v module="$module" -v sensitive="$sensitive" '
  function folder(pkg) { return pkg == module ? "." : substr(pkg, length(module) + 2) }
  function tool(dir) { return ENVIRON["TOOLING"] != "" && (dir "/") ~ ENVIRON["TOOLING"] }
  BEGIN { n = split(sensitive, s, " "); for (i = 1; i <= n; i++) high[s[i]] = 1 }
  /^(FAIL|--- FAIL)/ { failed = 1 }
  {
    pkg = ""
    for (i = 1; i <= NF; i++) if (index($i, module) == 1) { pkg = $i; break }
    if (pkg == "") next
    dir = folder(pkg)
    if (index($0, "coverage: [no statements]")) { measured[dir] = 1; next }
    if (!match($0, /coverage: [0-9.]+%/)) next
    measured[dir] = 1
    pct = substr($0, RSTART + 10, RLENGTH - 11) + 0
    if (tool(dir)) next
    min = (dir != "." && dir in high) ? 90 : 80; seen++
    if (pct < min) { printf "under  %-32s %5.1f%%  (minimum %d%%)\n", dir, pct, min; bad = 1 }
    else printf "ok     %-32s %5.1f%%\n", dir, pct
  }
  END {
    if (failed) { print "cover: the output holds a failure"; exit 1 }
    n = split(ENVIRON["PACKAGES"], all, "\n")
    for (i = 1; i <= n; i++) {
      dir = folder(all[i])
      if (!(dir in measured) && !tool(dir)) { printf "under  %-32s no figure in the output\n", dir; bad = 1 }
    }
    for (dir in measured) any = 1
    if (!any) { print "cover: no package reported coverage"; exit 1 }
    exit bad
  }' "$out"
