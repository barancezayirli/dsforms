#!/bin/bash
# PreToolUse(Bash|mcp__github__.*) hook: hands every call to guard-remote.pl. Only this repository's settings wire it, so
# it judges wherever the session has moved to; it looks for no project file that could be missing. With no perl the call
# is refused: this guard never passes what it couldn't read.
command -v perl >/dev/null 2>&1 || { echo "Blocked: guard-remote needs perl, which isn't installed" >&2; exit 2; }
perl "$(dirname "${BASH_SOURCE[0]}")/guard-remote.pl"
code=$?
[ $code -eq 0 ] && exit 0
[ $code -eq 2 ] || echo "Blocked: guard-remote failed (exit $code), so the call wasn't checked" >&2
exit 2
