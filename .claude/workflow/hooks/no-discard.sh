#!/bin/bash
# PreToolUse(Bash) hook: hands the call to no-discard.pl, which judges each git command in the repository it works in.
# With no perl, or when that fails, the call is refused.
command -v perl >/dev/null 2>&1 || { echo "Blocked: no-discard needs perl, which isn't installed" >&2; exit 2; }
perl "$(dirname "${BASH_SOURCE[0]}")/no-discard.pl"
code=$?
[ $code -eq 0 ] && exit 0
[ $code -eq 2 ] || echo "Blocked: no-discard failed (exit $code), so the call wasn't checked" >&2
exit 2
