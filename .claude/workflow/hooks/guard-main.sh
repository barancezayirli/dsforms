#!/usr/bin/env bash
# PreToolUse hook: block source changes while on main, in a project that opts in.
# A project opts in with `guard_dirs=` in `.claude/workflow.conf`; anywhere else the hook does nothing.
# Docs, ADRs, plans and .claude/ stay editable on main so planning can happen there.
# Guards: Edit/Write/MultiEdit/NotebookEdit by path, and Bash by a heuristic on the command: a redirection whose target
# is a source path; a writing command (cp, mv, rm, tee, chmod, git rm, git checkout <ref> <path>, dd of=, curl -o,
# find -delete, tar x, …) or an in-place editor (sed -i, perl -pi) together with a source path; a scaffolding, package,
# formatting or fixing command (go get, npm install, gofmt -w, make fmt, …).
# Commit, PR and issue messages (-m, --body, --title) are left out first, so a docs commit on main may name a crate.
# Known limits, since this is a seatbelt and working on a task branch is the rule: a script that writes files itself
# (python -c, node -e, or one fed by a heredoc); a relative write after `cd internal`; a path built by quoting or by a
# variable not set in the same command (`int''ernal`, `$d/a`). A command that works in another checkout (`cd`,
# `git -C`; a worktree, a clone, another repository), and an edit of a file in one, are judged in that checkout, by its branch and its own workflow.conf (a worktree of this repository keeps this session's);
# a command that changes source without naming it (git apply of a patch in /tmp, git reset --hard, git stash).  A
# writing word next to a source path blocks even when the path is only read (`cp internal/x /tmp`): a false block is cheap, a missed write isn't. `guard-main.test.sh` has the cases.

set -uo pipefail
# Bytes, not characters: a payload sed can't decode must not make it match nothing.
export LC_ALL=C

input="$(cat)"

repo_root="$(git rev-parse --show-toplevel 2>/dev/null || true)"
[ -z "$repo_root" ] && exit 0

# Which paths must not change on main comes from the project's `.claude/workflow.conf`: `guard_dirs=` is an ERE
# alternation of folders (internal|static|…), `guard_files=` one of root build files (go\.mod|Makefile|…), and
# `guard_branch_hint=` the branch name to suggest. A file name ends at a word's end, so
# `docs/go.mod.md` is a doc. A project without `guard_dirs=` is not guarded.
# A worktree judged on behalf of a session in the same repository uses that session's conf (GUARD_MAIN_CONF, set by
# judge_in below), which may hold changes the worktree's copy doesn't have yet.
conf="${GUARD_MAIN_CONF:-$repo_root/.claude/workflow.conf}"
guard_dirs="$(sed -n 's/^guard_dirs=//p' "$conf" 2>/dev/null | head -n1)"
guard_files="$(sed -n 's/^guard_files=//p' "$conf" 2>/dev/null | head -n1)"
hint="$(sed -n 's/^guard_branch_hint=//p' "$conf" 2>/dev/null | head -n1)"
[ -z "$guard_dirs" ] && exit 0
[ -n "$guard_files" ] || guard_files='$^'
[ -n "$hint" ] || hint="a work branch"

# The first argument names the branch, for guard-main.test.sh only: Claude Code runs the hook with none.
branch="${1:-$(git -C "$repo_root" branch --show-current 2>/dev/null || true)}"

# A call that works in another checkout (a git worktree of this repository, a clone, or another repository) is
# judged there, as if the session ran in it: its own branch and its own `.claude/workflow.conf` decide, so a worktree
# on a branch passes, a repository that isn't guarded passes, and one that is guarded is held to its own rules.
# `other_top <dir>` prints that checkout's top folder, and nothing when <dir> is this checkout, isn't in a repository,
# or doesn't exist yet (its nearest existing parent decides).
self="$(cd "$(dirname "$0")" && pwd)/$(basename "$0")"
. "$(dirname "$self")/lib-target-dir.sh"
other_top() {
  local dir="$1" top
  while [ -n "$dir" ] && [ ! -d "$dir" ]; do dir="$(dirname "$dir")"; done
  top="$(git -C "$dir" rev-parse --show-toplevel 2>/dev/null)" || return 0
  [ "$top" = "$repo_root" ] || printf '%s' "$top"
}
common_dir() { (cd "$1" && cd "$(git rev-parse --git-common-dir)" && pwd -P) 2>/dev/null; }
# judge_in <top> [<command> <folder it works in>] hands the call to that checkout. A refusal there ends the hook. It
# returns 0 when the call still reaches this project, which then judges it here too with its own rules, and 1 when it
# doesn't. It reaches this project:
# - from a separate repository nested inside this one (its files are this project's paths too);
# - with a word that resolves to a path in this project the other checkout doesn't own (`cd /other && rm -rf
#   /this/server/x`, `../this/server`, a symlink to it). `reaches-project.pl` splits and resolves the words; `~`,
#   `$HOME` and `${HOME}` are the home folder.
# A worktree of this repository is handed off with this session's conf. A checkout that was handed a call judges it as
# its own and hands nothing on (GUARD_MAIN_HANDED).
judge_in() {
  local top="$1" cmd="${2:-}" base="${3:-.}" same="" rest code reaches=1
  if [ "$(common_dir "$top")" = "$(common_dir "$repo_root")" ]; then
    same="$conf"
  else
    case "$top/" in "$repo_root"/*) reaches=0 ;; esac
  fi
  if [ -n "$cmd" ]; then
    # The replacements are plain variables: bash 3.2 (macOS) keeps quotes in a replacement as text.
    local tilde='~/' home_slash="$HOME/" braced='${HOME}' bare='$HOME'
    rest="${cmd//"$tilde"/$home_slash}"
    rest="${rest//"$braced"/$HOME}"
    rest="${rest//"$bare"/$HOME}"
    if TOP="$top" ROOT="$repo_root" BASE="$base" perl "$(dirname "$self")/reaches-project.pl" <<<"$rest"; then
      reaches=0
    fi
  fi
  printf '%s' "$input" | (cd "$top" && GUARD_MAIN_CONF="$same" GUARD_MAIN_HANDED=1 "$self")
  code=$?
  [ $code -eq 0 ] || exit $code
  return $reaches
}
# A rebase in progress leaves HEAD detached: it counts as being on the branch being rebased (its `head-name`), so the
# work goes on. A detached linked worktree (a reviewer's throwaway `git worktree add --detach` for a mutation probe)
# isn't main and passes as a branch does. A detached main checkout otherwise is judged as main is: git commands that get
# back on a branch (switch, checkout of a branch, rebase/merge/cherry-pick --abort/--continue/--skip, status, log,
# diff, show, worktree) name no source path and pass, while source changes are refused with how to get back.
# A checkout that isn't guarded (a branch, a detached linked worktree) is `free`: its own changes pass, but a call that
# works in another checkout is still handed there first, so `cd <main checkout> && rm internal/x` from it is judged on main.
on_what="" back="" free=""
if [ -z "$branch" ]; then
  git_dir="$(git -C "$repo_root" rev-parse --absolute-git-dir 2>/dev/null)"
  [ "$(cd "$git_dir" 2>/dev/null && pwd -P)" = "$(common_dir "$repo_root")" ] || free=1
  [ -n "$free" ] || for state in rebase-merge rebase-apply; do
    if [ -f "$git_dir/$state/head-name" ]; then
      branch="$(sed -n 's#^refs/heads/##p' "$git_dir/$state/head-name" | head -n1)"
      break
    fi
  done
  if [ -z "$branch" ] && [ -z "$free" ]; then
    on_what="on a detached HEAD"
    back=" Get back on a branch first: git switch <branch>."
  fi
fi
[ -n "$on_what" ] || on_what="on '$branch'"
if [ "$branch" != "main" ] && [ "$branch" != "master" ] && [ -z "$back" ]; then
  free=1
fi

source_re='(^|/|[[:space:]""'"'"'"=])('"$guard_dirs"')(/|[[:space:]""'"'"'"]|$)|(^|/|[[:space:]""'"'"'"=])('"$guard_files"')([^[:alnum:]_.-]|$)'

tool_name="$(printf '%s' "$input" | sed -n 's/.*"tool_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n1)"

if [ "$tool_name" = "Bash" ]; then
  # The command's JSON string alone (to its closing quote, past escaped ones), its line breaks and tabs as separators.
  # A line break keeps a mark (nl) until the heredocs are read, so a `;` typed on one line isn't taken for one.
  nl="$(printf '\001')"
  command="$(printf '%s' "$input" \
    | sed -nE 's/.*"command"[[:space:]]*:[[:space:]]*"(([^"\\]|\\.)*)".*/\1/p' | head -n1 \
    | sed -E -e "s/\\\\n/;$nl/g" -e 's/\\t/ /g' -e 's/\\"/"/g')"
  # A command that can't be read is refused rather than let through.
  if [ -z "$command" ] && printf '%s' "$input" | grep -q '"command"'; then
    [ -z "$free" ] || exit 0
    echo "Blocked: the command couldn't be read $on_what, so it wasn't checked. Run it on $hint.$back" >&2
    exit 2
  fi
  # Messages are words about the change, not the change: left out before the checks.
  command="$(printf '%s' "$command" \
    | sed -E -e 's/(-m|--message|--body|--title)[[:space:]]*"([^"\\]|\\.)*"//g' \
             -e "s/(-m|--message|--body|--title)[[:space:]]*'[^']*'//g")"
  # A heredoc's body is data for its command, not commands: left out, so file text that names `chmod` or `internal/`
  # isn't read as a write. The command line keeps its redirection, so `cat > internal/a.go <<EOF` is still judged.
  # Its body starts on the next line, and a `<<` in quotes or a comment starts none (a quoted string that runs a
  # command, "$(cat <<EOF", is read inside).
  command="$(printf '%s' "$command" \
    | perl -pe 's/("(?:(?!\$\(|`)[^"])*"|\x27[^\x27]*\x27|(?<![^\s;])#[^\x01]*)|<<-?\s*(["\x27]?)([A-Za-z_][A-Za-z0-9_]*)\2([^\x01]*)\x01(?:.*?;\x01)??\s*\3(?=\s*(?:;\x01|$))/defined $1 ? $1 : $4/ge; s/\x01/ /g')"
  # Variables set by plain `NAME=value` statements in this command are filled in, so `W=/x; cd "$W"` is read as
  # `cd "/x"` (lib-target-dir.sh, shared with red-first.sh). Nothing else is expanded: a path built any other way stays
  # a known limit.
  command="$(printf '%s' "$command" | fill_vars)"
  # A URL is an address, not a path in this project: the writing-word checks below read a copy without them, so
  # `curl https://example.com/internal/x -o /tmp/x` isn't read as a write into `internal/`. A download's target stays
  # outside the URL, so `curl -o internal/a.go https://…` is still judged. Only a known scheme with a host is a URL, and
  # never one with `..` in it: as a file path, `https://x.com/../../internal/a` is `internal/a`. Redirection targets are
  # judged on the full command.
  url_free="$(printf '%s' "$command" | perl -pe 's{(?<![^\s"\x27=(])((?:https?|ftp|git|ssh)://[A-Za-z0-9][A-Za-z0-9.-]*\.[A-Za-z]{2,}(?::[0-9]+)?(?:/[^\s"\x27;&|()<>`]*)?)}{ index($1, "..") >= 0 ? $1 : "" }ge')"
  # The command is judged in each checkout one of its commands works in (command-dirs.pl: cd, pushd, popd, `git -C`,
  # subshells), and here when any works here or in a folder that can't be read.
  here="${GUARD_MAIN_HANDED:-}"
  [ -n "$here" ] || while IFS= read -r into; do
    [ -n "$into" ] || continue
    if [ "$into" = "?" ]; then here=1; continue; fi
    top="$(other_top "$into")"
    if [ -z "$top" ]; then here=1; continue; fi
    # Judged there; judge_in says whether the call still reaches this project.
    if judge_in "$top" "$command" "$into"; then here=1; fi
  done < <(printf '%s' "$input" | perl "$(dirname "$self")/command-dirs.pl" || echo "?")
  [ -n "$here" ] || exit 0
  [ -z "$free" ] || exit 0
  # Where a command starts: the start, after ; & | ( { ! ` or $( , after then, do, else, xargs, time, nohup, command,
  # env, exec or sudo, and after any VAR=value prefixes.
  starts='(^|[;&|({!`]|\$\(|(then|do|else|xargs|time|nohup|command|env|exec|sudo)[[:space:]]+)[[:space:]]*([A-Za-z_][A-Za-z0-9_]*=[^[:space:]]*[[:space:]]+)*'
  # A subcommand as a whole word, after any flags ("npm --prefix web install").
  sub='[^;&|]*[[:space:]]'
  end='([[:space:]]|$)'
  packages="go[[:space:]]+(get|generate|fix|fmt|mod[[:space:]]+(init|tidy|edit|vendor)|work[[:space:]]+(init|use|edit|sync))${end}|(gofumpt|gofmt|goimports|shfmt)${sub}-[[:alpha:]]*w${end}|pnpm${sub}(create|add|remove|install|i|up|update|dlx)${end}|npm${sub}(install|i|ci|init|create)${end}|npx([[:space:]]+-[^[:space:]]+)*[[:space:]]+(create-|degit)|make[[:space:]]+fmt${end}"
  # A formatter or generator that only checks (gofmt -d) changes nothing: judged per
  # command (between ; & |).
  checked="$(printf '%s' "$command" | tr ';&|' '\n\n\n' | grep -vE -- '[[:space:]](-fail|--diff|-d|--check|-diff)([[:space:]]|$)' || true)"
  if printf '%s' "$checked" | grep -Eq "${starts}(${packages})"; then
    echo "Blocked: scaffolding, package, generating or formatting command $on_what. Create $hint first.$back" >&2
    exit 2
  fi
  blocked="Blocked: shell write into source paths $on_what. Create $hint first.$back"
  # A redirection writes its target, judged alone: `->` and `=>` aren't redirections, `>&N` and `>&-` are streams, and
  # /dev/null and /dev/std* aren't files. Covers > >> >| >& &> &>> and N>, with or without spaces, quoted or not.
  targets="$(printf '%s' "$command" \
    | sed -E 's/[-=]>//g' \
    | grep -oE '&?[0-9]*>(>|&)?\|?[[:space:]]*[^[:space:]&|;<>()]+' \
    | sed -E -e 's/^&?[0-9]*>(>|&)?\|?[[:space:]]*//' -e "s/^[\"']//" \
    | grep -vE '^(/dev/(null|std(in|out|err))|[0-9]+|-)$' || true)"
  if [ -n "$targets" ] && printf '%s\n' "$targets" | grep -Eq "$source_re"; then
    echo "$blocked" >&2
    exit 2
  fi
  # A writing command anywhere as a word (so `x-mcp` isn't `cp`), an in-place editor, a download to a file, an
  # archive extracted, or a file-level git write, with a source path in the command.
  writes='(^|[^[:alnum:]_.-])(cp|mv|rm|rmdir|tee|sponge|mkdir|touch|chmod|ln|install|patch|dd|ditto|rsync|truncate|unzip)([[:space:]]|$)|[[:space:]]of=|[[:space:]]-delete([[:space:]]|$)|(sed|perl)[[:space:]]+([^;&|]*[[:space:]])?(-[[:alnum:]]*i|--in-place)|curl[^;&|]*[[:space:]](-[[:alnum:]]*o|--output)|wget[^;&|]*[[:space:]]-O|tar[[:space:]]+-?[[:alpha:]]*x|git[[:space:]]+(rm|mv|restore|clean|apply)[[:space:]]'
  if printf '%s' "$command" | grep -Eq "$writes" && printf '%s' "$url_free" | grep -Eq "$source_re"; then
    echo "$blocked" >&2
    exit 2
  fi
  # git checkout writes files when it names them: judged per command, so `git checkout main && ls internal/` passes.
  if printf '%s' "$url_free" | tr ';&|' '\n\n\n' | grep -E 'git[[:space:]]+checkout[[:space:]]' | grep -Eq "$source_re"; then
    echo "$blocked" >&2
    exit 2
  fi
  exit 0
fi

file_path="$(printf '%s' "$input" | sed -nE 's/.*"(file_path|notebook_path)"[[:space:]]*:[[:space:]]*"([^"]*)".*/\2/p' | head -n1)"
[ -z "$file_path" ] && exit 0

# A file in another checkout is judged there.
top="$(other_top "$(dirname "$file_path")")"
if [ -n "$top" ]; then judge_in "$top" || exit 0; fi
[ -z "$free" ] || exit 0

rel="${file_path#"$repo_root"/}"
# Case-insensitive: APFS writes `Internal/a.go` into `internal/`.
if printf '%s' "$rel" | grep -Eiq "$source_re"; then
  echo "Blocked: editing source $on_what. AGENTS.md requires $hint. Create one first.$back" >&2
  exit 2
fi

exit 0
