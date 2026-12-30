#!/bin/bash
# go test -race -cover on the given packages, with a readable log on stdout and the JSON lines in work/test/go.jsonl.
# A line counts for coverage whichever package's test runs it, so only a run of all packages is judged against the
# minimums (cover.sh), as GitHub does. Of some packages it says what their own tests cover, and fails for none of it.
#   scripts/go-test.sh ./...
#   scripts/go-test.sh [-skip <pattern>] <package>…
cd "$(dirname "$0")/.." || exit 1
mkdir -p work/test
flags=(-race -cover) counts=
if [ "$*" = ./... ]; then
  counts=work/test/counts
  rm -rf "$counts" && mkdir "$counts" || exit 1
  packages=$(scripts/cover.sh --packages) || exit 1
  flags+=("-coverpkg=$packages")
  set -- ./... -args -test.gocoverdir="$PWD/$counts"
fi
# -timeout is per package, for what hangs outside a test: what a test waits for ends by itself
# (support.Hangs). Not a measure of speed: GitHub runs the packages in many parts with fifteen minutes
# each, here they run whole and beside other work.
go test "${flags[@]}" -count=1 -timeout 30m -json "$@" > work/test/go.jsonl
status=$?
scripts/test-log.sh work/test/go.jsonl || exit 1
[ $status -eq 0 ] || exit $status
scripts/cover.sh --ran work/test/go.jsonl || exit 1
[ -z "$counts" ] || exec scripts/cover.sh --counts "$counts"
# The closing line of every package, also of one that says no figure.
jq -r '.Package as $p | select(.Action == "output" and .Test == null) | .Output | select(test("^(ok  |[?]   )?\t") and contains($p))' \
  work/test/go.jsonl > work/test/cover.txt || exit 1
scripts/cover.sh --own work/test/cover.txt
