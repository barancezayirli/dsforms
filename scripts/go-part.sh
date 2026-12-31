#!/bin/bash
# One part of the Go tests on GitHub (.github/workflows/test.yml), with a readable log, and what each package and the
# longest tests took. What it ran is counted in $RUNNER_TEMP/counts, for the job "cover": the lines of every package
# that is judged, whichever package the test is of.
#   scripts/go-part.sh [-run <pattern>] [-skip <pattern>]
cd "$(dirname "$0")/.." || exit 1
mkdir -p "$RUNNER_TEMP/counts" || exit 1
packages=$(scripts/cover.sh --packages) || exit 1
# -race because AGENTS.md §7 requires it: posts, emails, webhooks and a restore all run beside each other. -count=1
# defeats the test cache: a cached pass says the code was green at some point, not that it is green now. -timeout is per
# package, and longer for the long tests (PART_TIMEOUT): a hung test fails here with its stack long before the job's own limit would end it.
go test -race -cover -coverpkg="$packages" -count=1 -timeout "${PART_TIMEOUT:-15m}" -json "$@" ./... -args -test.gocoverdir="$RUNNER_TEMP/counts" > "$RUNNER_TEMP/go.jsonl"
status=$?
scripts/test-log.sh --times "$RUNNER_TEMP/go.jsonl" || exit 1
[ $status -eq 0 ] || exit $status
exec scripts/cover.sh --ran "$RUNNER_TEMP/go.jsonl"
