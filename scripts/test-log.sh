#!/bin/bash
# What a run of go test -json said, for whoever reads it: why it failed, and how each package went.
#   scripts/test-log.sh [--times] <file>
# With --times also what took long, for the cut of the parts on GitHub (.github/workflows/test.yml), and what the slow
# tests say of the files and the memory they saw.
times=
[ "$1" = --times ] && { times=1; shift; }
module=$(sed -n 's/^module //p' "$(dirname "$0")/../go.mod")
# A build error reaches stderr or a build-output line; a failed test's own output is printed for that test alone.
jq -rs --arg module "$module" --argjson most 400 '
  def name: .Package + " " + (.Test // "");
  def breaks: .Action == "output" and (.Output | test("^(panic|fatal error): "));
  def goes_on: .Action == "run" or (.Action == "output" and (.Output | test("^(=== | *--- (PASS|FAIL|SKIP): )")));
  # A package that broke off, from its panic on. Go books that under whichever test wrote last, also one that has ended
  # long before. A test may write such a line too, so it is the first after which no test begins or ends.
  (to_entries | map(.value + {at: .key})) as $all
  | ($all | map(select(.Action == "fail" and .Test == null) | {(.Package): true}) | add // {}) as $failed
  | ($all | map(select($failed[.Package // ""] and (breaks or goes_on))) | group_by(.Package)
     | map((map(select(goes_on) | .at) | max // -1) as $last | map(select(breaks)) | select(length > 0)
         | {(.[0].Package): (map(.at) | map(select(. > $last))[0] // last)}) | add // {}) as $broke
  | def broken: $broke[.Package // ""] as $from | $from != null and .at >= $from;
  # Tests that ended, and those that were still running as the time was up or the program broke off.
  ($all | map(select(.Test != null and (.Action == "pass" or .Action == "fail" or .Action == "skip")) | {(name): .Action}) | add // {}) as $ended
  | ($all | map(select(.Action == "run") | select($ended[name] == null) | {(name): .Test}) | add // {}) as $open
  | ([$all[] | select(.Action == "fail" and .Test != null) | .Package] + [$all[] | select(.Action == "run") | select($open[name]) | .Package] | unique) as $told
  | ([$all[] | select(.Action == "fail" and .Test == null) | .Package] - $told) as $whole
  | ($all | map(select(.Action == "build-output") | .Output) | add // ""),
  # A package that failed with no test to blame (a TestMain, a panic at start): its own output says why.
  ($all | map(select(.Action == "output" and (.Package as $p | any($whole[]; . == $p)) and (broken | not)) | .Output) | add // ""),
  ($all | map(select(.Action == "output" and .Test != null) | select($ended[name] == "fail" and (broken | not)) | .Output) | add // ""),
  # What the race detector says, whichever test it is booked under: every test that ran at that moment fails for it, and
  # the words may stand under one that passed.
  (reduce ($all[] | select(.Action == "output")) as $line ({in: {}, said: ""};
     ($line.Package // "") as $p | ($line.Output | test("^WARNING: DATA RACE")) as $begins
     | if $begins or .in[$p] then .said += $line.Output else . end
     | if $begins then .in[$p] = true elif ($line.Output | test("^={18}$")) then .in[$p] = false else . end) | .said),
  # What broke it off: the panic, then the stacks that go through our own code, then the others.
  ($all | map(select(.Action == "output" and broken)) | group_by(.Package)[]
   | (map(.Output | select(test("^(FAIL|exit status [0-9]+)\\b") | not)) | add | rtrimstr("\n")) as $said
   | ($said | split("\n\ngoroutine ")) as [$panic]
   | ($said | split("\n\ngoroutine ")[1:] | map("goroutine " + .)) as $stacks
   | def ours: contains($module + ".") or contains($module + "/");
     ([$panic] + ($stacks | map(select(ours))) + ($stacks | map(select(ours | not))) | join("\n\n") | split("\n")) as $lines
   | "\(.[0].Package) broke off:", $lines[:$most][],
     (if ($lines | length) > $most then "… and \(($lines | length) - $most) more lines, which are left out here" else empty end), ""),
  ($open | if length > 0 then "still running at the end:", (to_entries[] | "  " + .key) else empty end),
  ($all[] | select(.Test == null and (.Action == "pass" or .Action == "fail")) | "\(.Action)\t\(.Package)\t\(.Elapsed)s")
' "$1" || exit 1
[ -n "$times" ] || exit 0
# A test with others in it takes what those take together: they run beside each other, some four at once.
jq -c 'select(.Test != null and (.Action == "pass" or .Action == "fail")) | [.Package, .Test, .Elapsed]' "$1" | jq -rs --arg module "$module" '
  (reduce .[] as [$p, $t, $s] ({}; ($t | split("/")) as $at | reduce range(1; $at | length) as $n (.; .[$p + " " + ($at[:$n] | join("/"))] = 1))) as $has
  | group_by([.[0], (.[1] | split("/")[0])])
  | map({p: .[0][0], t: (.[0][1] | split("/")[0]), n: (length - 1),
         s: ([(map(select($has[.[0] + " " + .[1]] == null) | .[2]) | add), (map(.[2]) | max)] | max)})
  | sort_by(-.s)
  | "", "what took three seconds or more, with all that is in it:",
    (.[] | select(.s >= 3) | "\(.s * 10 | round / 10)s\t\(.p | ltrimstr($module) | ltrimstr("/") | if . == "" then "." else . end)\t\(.t)" + if .n > 0 then "\t\(.n) in it" else "" end),
    "all of them: \(map(.s) | add // 0 | round)s"
' || exit 1
jq -r 'select(.Action == "output" and ((.Test // "") | startswith("TestSlow_"))) | select(.Output | test("^ +\\w+_test\\.go:[0-9]+: ")) | (.Test | split("/")[0]) + .Output' "$1" | tr -d '\r'
