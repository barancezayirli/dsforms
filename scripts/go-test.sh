#!/bin/bash
# go test -race -cover on the given packages, with a readable log on stdout and the JSON lines in work/test/go.jsonl.
# Once they pass, each of them is judged against its coverage minimum (cover.sh), as GitHub does for all.
#   scripts/go-test.sh [-skip <pattern>] <package>…
cd "$(dirname "$0")/.." || exit 1
mkdir -p work/test
# -timeout is per package, for what hangs outside a test: what a test waits for ends by itself
# (support.Hangs). Not a measure of speed: GitHub runs the packages in twenty-three parts with fifteen minutes
# each, here they run whole and beside other work.
go test -race -cover -count=1 -timeout 30m -json "$@" > work/test/go.jsonl
status=$?
# A build error reaches stderr or a build-output line; a failed test's own output is printed for that test alone.
jq -rs '
  (map(select(.Action == "build-output") | .Output) | add // ""),
  # A package that failed with no failed test (a TestMain, a panic at start, a timeout): its own output says why.
  ([.[] | select(.Action == "fail" and .Test != null) | .Package] as $tested
   | ([.[] | select(.Action == "fail" and .Test == null) | .Package] - $tested) as $whole
   | map(select(.Action == "output" and (.Package as $p | any($whole[]; . == $p))) | .Output) | add // ""),
  ([.[] | select(.Action == "fail" and .Test != null) | [.Package, .Test]] as $bad
   | map(select(.Action == "output" and ([.Package, .Test] as $t | $bad | index([$t]) != null)) | .Output) | add // ""),
  (.[] | select(.Test == null and (.Action == "pass" or .Action == "fail")) | "\(.Action)\t\(.Package)\t\(.Elapsed)s")
' work/test/go.jsonl || exit 1
[ $status -eq 0 ] || exit $status
# The closing line of every package, also of one that says no figure: cover.sh refuses that one.
jq -r '.Package as $p | select(.Action == "output" and .Test == null) | .Output | select(test("^(ok  |[?]   )?\t") and contains($p))' \
  work/test/go.jsonl > work/test/cover.txt || exit 1
scripts/cover.sh --only work/test/cover.txt
