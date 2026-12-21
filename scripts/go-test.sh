#!/bin/bash
# go test -race on the given packages, with a readable log on stdout and the JSON lines in work/test/go.jsonl.
#   scripts/go-test.sh [-skip <pattern>] <package>…
cd "$(dirname "$0")/.." || exit 1
mkdir -p work/test
# internal/handler takes longer than go test's own 10-minute limit under -race.
go test -race -count=1 -timeout 40m -json "$@" > work/test/go.jsonl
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
exit $status
