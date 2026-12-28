#!/bin/bash
# go test -race -cover on the given packages, with a readable log on stdout and the JSON lines in work/test/go.jsonl.
# Once they pass, each of them is judged against its coverage minimum (cover.sh), as GitHub does for all.
#   scripts/go-test.sh [-skip <pattern>] <package>…
cd "$(dirname "$0")/.." || exit 1
mkdir -p work/test
# -timeout is per package, for what hangs outside a test: what a test waits for ends by itself
# (support.Hangs). Not a measure of speed: GitHub runs the packages in fifty-three parts with fifteen minutes
# each, here they run whole and beside other work.
go test -race -cover -count=1 -timeout 30m -json "$@" > work/test/go.jsonl
status=$?
scripts/test-log.sh work/test/go.jsonl || exit 1
[ $status -eq 0 ] || exit $status
# The closing line of every package, also of one that says no figure: cover.sh refuses that one.
jq -r '.Package as $p | select(.Action == "output" and .Test == null) | .Output | select(test("^(ok  |[?]   )?\t") and contains($p))' \
  work/test/go.jsonl > work/test/cover.txt || exit 1
scripts/cover.sh --only work/test/cover.txt
