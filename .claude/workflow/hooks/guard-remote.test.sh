#!/bin/bash
# Tests for guard-remote.sh. Run: bash .claude/workflow/hooks/guard-remote.test.sh
hook="$(cd "$(dirname "$0")" && pwd)/guard-remote.sh"
fail=0; n=0
on="$(mktemp -d)"; git -C "$on" init -q -b main; mkdir -p "$on/.claude"; : > "$on/.claude/workflow.conf"
git -C "$on" -c user.name=t -c user.email=t@t commit -q --allow-empty -m init
work="$(mktemp -d)"; git -C "$work" init -q -b feature/phase-0; mkdir -p "$work/.claude"; : > "$work/.claude/workflow.conf"
off="$(mktemp -d)"; git -C "$off" init -q
trap 'rm -rf "$on" "$work" "$off"' EXIT

judge() { # <want> <where> <label> <json>
  n=$((n+1)); local got
  got=$(cd "$2" && printf '%s' "$4" | "$hook" >/dev/null 2>&1; echo $?)
  [ "$got" = "$1" ] || { echo "FAIL want=$1 got=$got :: $3"; fail=1; }
}
sh_call() { jq -n --arg c "$1" '{tool_name:"Bash",tool_input:{command:$c}}'; }
tool() { local a=${2:-}; [ -n "$a" ] || a='{}'; jq -n --arg t "mcp__github__$1" --argjson a "$a" '{tool_name:$t,tool_input:$a}'; }

# Refused everywhere.
while IFS= read -r c; do
  judge 2 "$work" "$c" "$(sh_call "$c")"
done <<'C'
gh pr merge 4 --merge
cd /x && gh pr merge
GH_TOKEN=x gh pr merge 4
/usr/bin/gh pr merge 4
gh api -X PUT repos/o/r/pulls/4/merge -f merge_method=squash
gh api -X PUT repos/o/r/pulls/4/merge -f merge_method=rebase
gh api -X PUT repos/o/r/pulls/4/merge -F merge_method=squash
gh api -X PUT repos/o/r/pulls/4/merge --input body.json
gh api -X PUT repos/o/r/pulls/4/merge
gh api -X PUT repos/o/r/pulls/4/merge -f merge_method=merge
gh api repos/o/r/pulls/4/merge -f merge_method=merge
gh api -X POST repos/o/r/pulls/4/merge -f merge_method=merge
gh api --method PUT "repos/o/r/pulls/4/merge" -f merge_method=squash
gh api -XPUT repos/o/r/pulls/4/ccr/auto_merge
gh api graphql -f query='mutation { mergePullRequest(input: {}) { clientMutationId } }'
gh api -X PUT repos/o/r/contents/internal/a.go -f message=x
gh api repos/o/r/git/refs -f ref=refs/heads/x -f sha=y
gh api repos/o/r/merges -f base=main -f head=x
gh api -X DELETE repos/o/r/rulesets/3
gh api repos/o/r/pulls -f title=x -f head=y -f base=main
gh pr create --title x --body y
git push --force
git push -f origin feature/phase-0
git push --force-with-lease origin feature/phase-0
git push origin +feature/phase-0
git push origin --delete feature/phase-0
git push origin :feature/phase-0
git -C /tmp push --mirror
if true; then git push -f; fi
gh -R o/r pr merge 4
gh --repo o/r pr merge 4
gh pr -R o/r merge 4
gh pr --repo=o/r merge 4
env -i gh pr merge 4
env -u X GH_HOST=y gh pr merge 4
sudo -u me gh pr merge 4
timeout -k 5 30 gh pr merge 4
timeout 1.5 gh pr merge 4
nohup nice -n 5 gh pr merge 4
echo 4 | xargs -n1 gh pr merge
echo 4 | xargs -I{} gh pr merge {}
find . -name x -exec gh pr merge 4 \;
bash -c "gh pr merge 4"
sh -ec 'cd x && gh pr merge 4'
eval "gh pr merge 4"
eval gh pr merge 4
x="$(gh pr merge 4)"
echo "a $(git push -f) b"
echo "`gh pr merge 4`"
diff <(gh pr merge 4) /dev/null
gh pr merge 4 > out.txt
2>/dev/null gh pr merge 4
gh api -iX PUT repos/o/r/pulls/4/merge -f merge_method=squash
gh api repos/o/r/pulls/4/%6derge -X PUT -f merge_method=squash
gh api "repos/o/r/pulls/?x=1" -f title=x
gh api repos/o/r/pulls -F draft=true -F draft=false -f title=x
gh api graphql --input q.json
gh api graphql -F query=@q.graphql
curl -X PUT https://api.github.com/repos/o/r/pulls/4/merge
curl -d '{}' https://api.github.com/repos/o/r/git/refs
git push --forc origin x
git push --force-with origin x
git push --delet origin x
git push --mirr
git push --prune origin
git push -ud origin x
git push 2>/dev/null --force
git push > log.txt -f origin x
git push origin x 2>&1 --force
git push &> log.txt --force
git -c alias.p=push p -f
git -c push.default=matching push
git send-pack origin x
C

# Passes everywhere.
while IFS= read -r c; do
  judge 0 "$work" "$c" "$(sh_call "$c")"
done <<'C'
gh release view v1.0.0
gh workflow list
git push -u origin release/formward
git push
git push -u origin feature/phase-0
git push origin phase-0/t3-store
git push origin HEAD
git push origin HEAD:phase-0/t3-store
git push origin feature/phase-0 2>&1 | tail -2
git commit -m "gh pr merge is refused; git push --force too"
echo "gh pr merge 4"
grep -rn 'git push --force' .claude
gh pr view 4
gh api repos/o/r/pulls/4
gh api repos/o/r/contents/README.md
gh api repos/o/r/pulls -f title=x -f head=y -f base=main -F draft=true
gh api -X PATCH repos/o/r/pulls/4 -f state=closed
gh pr create --draft --title x --body y
gh -R o/r pr view 4
gh api repos/o/r/pulls/4/files
command -v gh
which gh git
git push --dry-run origin x
git push -q origin x > /tmp/push.log 2>&1
git push origin x &> /tmp/push.log
git commit -m "$(cat <<'EOF'
say that gh pr merge is refused
EOF
)"
echo 'x=$(gh pr merge 4)'
curl -s https://api.github.com/repos/o/r
curl -X POST https://example.com/x -d 1
find . -name git
git log --oneline main
git fetch origin main
C
judge 0 "$work" "a heredoc that quotes a merge" "$(sh_call 'cat > notes.md <<EOF
gh pr merge 4
git push --force
EOF')"
judge 2 "$work" "a merge after a heredoc" "$(sh_call 'cat > notes.md <<EOF
x
EOF
gh pr merge 4')"
judge 2 "$work" "a substitution in an unquoted heredoc" "$(sh_call 'cat > notes.md <<EOF
$(gh pr merge 4)
EOF')"
judge 2 "$work" "backquotes in an unquoted heredoc" "$(sh_call 'cat <<-EOF
	`git push -f`
	EOF')"
judge 0 "$work" "a substitution in a quoted heredoc" "$(sh_call "cat > notes.md <<'EOF'
\$(gh pr merge 4)
EOF")"
judge 2 "$work" "a heredoc mark inside quotes" "$(sh_call 'echo "<<EOF"
gh pr merge 4
EOF')"
judge 2 "$work" "a heredoc mark in a comment" "$(sh_call 'true # <<EOF
gh pr merge 4
EOF')"
judge 2 "$work" "a here-string is not a heredoc" "$(sh_call 'cat <<<EOF
gh pr merge 4
EOF')"
judge 2 "$work" "a shift is not a heredoc" "$(sh_call 'echo $((1<<EOF))
gh pr merge 4
EOF')"
judge 2 "$work" "a shift in a (( )) command" "$(sh_call '((x=1<<EOF))
gh pr merge 4
EOF')"
judge 2 "$work" "a heredoc that never ends" "$(sh_call 'cat <<EOF
gh pr merge 4')"
judge 2 "$work" "a heredoc fed to a shell" "$(sh_call "bash <<'EOF'
gh pr merge 4
EOF")"
judge 2 "$work" "a command after two heredocs" "$(sh_call 'cat <<A <<B
x
A
y
B
gh pr merge 4')"
judge 0 "$work" "two heredocs that quote a merge" "$(sh_call 'cat <<A <<B
gh pr merge 4
A
gh pr merge 5
B')"
judge 0 "$work" "a message heredoc with an apostrophe and a bracket" "$(sh_call "git commit -m \"\$(cat <<'EOF'
don't merge :) gh pr merge 4
EOF
)\" && git push origin x")"
judge 2 "$work" "a push to a branch held in a variable set here" "$(sh_call 'B=main; git push origin $B')"
judge 0 "$work" "a push to another branch held in a variable set here" "$(sh_call 'B=phase-0/t1; git push origin "$B"')"
judge 2 "$work" "a merge on a continued line" "$(sh_call 'gh pr \
  merge 4')"

# Flags before the endpoint, other ways to release or to write main, and tags by any name.
git -C "$work" -c user.name=t -c user.email=t@t commit -q --allow-empty -m c; git -C "$work" tag vlocal; git -C "$work" tag nightly; git -C "$work" branch v2-redesign
for c in "gh api -X POST graphql -f query='mutation { mergePullRequest(input: {}) { x } }'" \
         "gh api -H 'Accept: x' graphql -f query='mutation { mergePullRequest(input: {}) { x } }'" \
         'gh api -iX PUT repos/o/r/pulls/4/merge' 'gh api -X PUT "$URL"' 'gh api -X POST repos/o/r/actions/runs/1/rerun' \
         'gh run rerun 5' 'gh repo sync o/r -b main' 'gh release delete-asset v1 a' 'gh workflow enable x' \
         'git tag vnext && git push origin vnext' 'git tag -a other -m x; git push origin other' 'git push origin v-next' \
         'git push origin vlocal' 'git push origin nightly' 'git push origin nightly:refs/heads/x' 'gh pr create -t draft -b y'; do
  judge 2 "$work" "$c" "$(sh_call "$c")"
done
for c in "gh api https://api.github.com/graphql -f query='mutation { mergePullRequest(input: {}) { x } }'" "gh api 'graphql?x=1' -f query='mutation { mergePullRequest(input: {}) { x } }'" \
         "gh api graphql/ -f query='mutation { mergePullRequest(input: {}) { x } }'" "gh api 'graph%71l' -f query='mutation { mergePullRequest(input: {}) { x } }'" \
         'gh api -X POST https://api.github.com/repos/o/r/pulls/ -f title=x' 'git config --rename-section x remote.origin' 'git config rename-section user push' \
         'git config --remove-section remote' 'git config --edit' 'git config -e' \
         'gh pr create -t --draft -b y' 'gh pr create --title -d' 'gh pr create -b -dx' 'gh pr create --draft=false' 'gh pr create -td'; do
  judge 2 "$work" "$c" "$(sh_call "$c")"
done
for c in 'gh pr create -d=false' 'gh pr create -h=false' 'gh api -X PUT "repos/o/r/pulls/4/$V"' 'gh api -X POST "repos/$X" -f a=b' \
         'GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=remote.origin.push GIT_CONFIG_VALUE_0=x:main git push' \
         "export GIT_CONFIG_PARAMETERS=\"'push.default=matching'\"; git push origin feature/x"; do
  judge 2 "$work" "$c" "$(sh_call "$c")"
done
judge 2 "$work" "a substitution split over two lines of a heredoc" "$(sh_call 'cat <<EOF
$\
(gh pr merge 4)
EOF')"
# Backslashes at the end of a heredoc's line: an odd number joins the next line to it, an even one doesn't.
judge 2 "$work" "a substitution after two backslashes" "$(sh_call 'cat <<EOF
x \\
$(gh pr merge 4)
EOF')"
judge 2 "$work" "a substitution split after three backslashes" "$(sh_call 'cat <<EOF
x \\$\
(gh pr merge 4)
EOF')"
judge 2 "$work" "a backquote after two backslashes" "$(sh_call 'cat <<EOF
x \\
`gh pr merge 4`
EOF')"
judge 2 "$work" "an end mark joined to the line before it ends no heredoc" "$(sh_call "cat <<EOF
x \\
EOF
cat <<'X'
EOF
gh pr merge 4
X")"
judge 0 "$work" "an end mark after two backslashes ends it" "$(sh_call "cat <<EOF
x \\\\
EOF
cat <<'X'
EOF
gh pr merge 4
X")"
judge 2 "$work" "an end mark after a line of one backslash" "$(sh_call "cat <<EOF
a
\\
EOF
gh pr merge 4
EOF")"
judge 2 "$work" "an end mark split over two lines" "$(sh_call "cat <<EOF
a
EO\\
F
gh pr merge 4
EOF")"
judge 2 "$work" "an end mark split over two lines, after a tab" "$(sh_call "cat <<-EOF
a
	EO\\
F
gh pr merge 4
EOF")"
judge 0 "$work" "a split end mark in a quoted heredoc is text" "$(sh_call "cat <<'EOF'
EO\\
F
gh pr merge 4
EOF")"
for c in "source /dev/stdin <<<'gh pr merge 4'" ". /dev/stdin <<'EOF'
gh pr merge 4
EOF"; do
  judge 2 "$work" "$c" "$(sh_call "$c")"
done
judge 0 "$work" "a dot that is a folder" "$(sh_call "grep x . <<'EOF'
gh pr merge 4
EOF")"
# Git settings in front of whatever runs the push.
gitenv='GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=remote.origin.push GIT_CONFIG_VALUE_0=x:main'
for c in "$gitenv eval 'git push origin feature/x'" "$gitenv eval git push origin feature/x" "$gitenv bash <<<'git push origin feature/x'" \
         "$gitenv bash <<'EOF'
git push origin feature/x
EOF" "cat <<'EOF' | $gitenv bash
git push origin feature/x
EOF" "$gitenv source /dev/stdin <<<'git push origin feature/x'" "eval 'export GIT_DIR=/x'; git push origin feature/x" \
         "$gitenv eval \"GIT_CONFIG_COUNT=0 eval true; git push origin feature/x\"" "cat <<'EOF' |
git push origin feature/x
EOF
$gitenv bash"; do
  judge 2 "$work" "$c" "$(sh_call "$c")"
done
for c in "$gitenv eval 'true'; git push origin feature/x" "$gitenv true; git push origin feature/x"; do
  judge 0 "$work" "$c" "$(sh_call "$c")"
done
for c in 'gh pr create -d=true' 'gh api "repos/$X/pulls/4"' 'gh api -X POST "repos/{owner}/{repo}/issues/5/comments" -f body=x' 'GIT_CONFIG_COUNT=0 git status'; do
  judge 0 "$work" "$c" "$(sh_call "$c")"
done
for c in 'gh pr create --help' 'gh pr create -t x -b y --draft' 'gh pr create -fd' 'gh pr create -tx -d' 'git config user.name push' \
         'gh api https://api.github.com/repos/o/r/pulls/4'; do
  judge 0 "$work" "$c" "$(sh_call "$c")"
done
for c in 'git push -u origin v2-redesign' 'git push origin HEAD:refs/heads/v3-idea' 'gh pr create -dt x -b y' 'gh release view v1' 'gh run view 5' 'gh run list' \
         'gh api repos/o/r/issues/5/comments -f body="see the /releases page, /contents/x and pulls/3/merge"' \
         "gh api graphql -f query='query { viewer { login } }'" 'gh api -H "Accept: x" repos/o/r/releases'; do
  judge 0 "$work" "$c" "$(sh_call "$c")"
done
# Settings and text that only look like the above.
for c in 'git config --get remote.origin.url' 'git config get branch.x.merge' 'git config --get-regexp "^remote[.]"' 'git config user.name x' \
         'git config branch.x.merge' 'git remote add o2 u' 'echo git push origin main' 'grep -rn "git push origin main" docs' 'rg -c "gh pr merge" .' \
         'which git gh' 'brew install gh' 'flock /tmp/l git push origin feature/x'; do
  judge 0 "$work" "$c" "$(sh_call "$c")"
done
# A setting made earlier decides what a push without a branch does, and whether tags go along.
for kv in 'remote.origin.push HEAD:refs/heads/main' 'remote.origin.mirror true' 'push.default matching' 'push.default upstream'; do
  git -C "$work" config ${kv% *} "${kv#* }"
  judge 2 "$work" "a bare push with ${kv% *} set" "$(sh_call 'git push')"
  judge 0 "$work" "a named push with ${kv% *} set" "$(sh_call 'git push origin feature/x')"
  git -C "$work" config --unset ${kv% *}
done
git -C "$work" config push.followTags true
judge 2 "$work" "any push with push.followTags set" "$(sh_call 'git push origin feature/x')"
git -C "$work" config --unset push.followTags

# main and tags: the maintainer's.
for c in 'git push origin heads/main' 'git push origin HEAD:heads/main' 'git push origin "refs/heads/*:refs/heads/*"' 'git push --al' \
         'git push --branch' 'git push origin 2>/dev/null main' 'git push origin > log main' 'env -i git push origin main' \
         'git switch main && git push' 'git checkout main; git push origin HEAD' 'git push origin $B' 'cd $D && git push' 'git push origin main' 'git push origin HEAD:main' 'git push origin x:refs/heads/main' 'git push --all' 'git push origin master' 'git push --tags' 'git push --follow-tags origin x' 'git push origin v2.0.0' 'git push origin tag v2.0.0' 'git push origin HEAD:refs/tags/v2.0.0' 'gh release create v2.0.0' 'gh workflow run docker-publish.yml' \
         'git config remote.origin.push HEAD:main' 'git config --add remote.origin.push HEAD:main' 'git config --file .git/config remote.origin.mirror true' \
         'git config set branch.x.merge refs/heads/main' 'git config --local push.default matching' 'git config url.a.pushInsteadOf b' \
         'git config include.path /tmp/x' 'git remote add --mirror=push o2 u' 'flock /tmp/l git push origin main' 'script -q /dev/null git push origin main' \
         'busybox sh -c "git push origin main"' 'su me -c "git push origin main"' 'some-new-wrapper --opt gh pr merge 4' 'gh api -X POST repos/o/r/actions/workflows/1/dispatches -f ref=main'; do
  judge 2 "$work" "$c" "$(sh_call "$c")"
done
judge 2 "$on" "a bare push on main" "$(sh_call 'git push')"
judge 2 "$work" "a bare push after a cd that may not happen" "$(sh_call "true && cd $work; git push")"
judge 2 "$work" "a bare push with another git folder" "$(sh_call "GIT_DIR=$on/.git git push")"
judge 2 "$work" "a merge piped to a shell in a heredoc" "$(sh_call 'cat <<EOF | bash
gh pr merge 4
EOF')"
judge 2 "$on" "HEAD on main" "$(sh_call 'git push origin HEAD')"
judge 2 "$work" "a bare push in a checkout on main" "$(sh_call "git -C $on push")"

# GitHub tools.
for t in merge_pull_request enable_pr_auto_merge push_files create_or_update_file delete_file create_branch fork_repository; do
  judge 2 "$work" "$t" "$(tool $t)"
done
judge 2 "$work" "a pull request that isn't a draft" "$(tool create_pull_request '{"title":"x"}')"
judge 0 "$work" "a draft pull request" "$(tool create_pull_request '{"title":"x","draft":true}')"
for t in get_me pull_request_read list_commits update_pull_request add_issue_comment; do judge 0 "$work" "$t" "$(tool $t)"; done

judge 2 "$work" "input that can't be read" 'not json'
# Wired by this repository's settings alone, so it judges every call, wherever the session has moved to.
judge 2 "$off" "from another repository" "$(sh_call 'gh pr merge 4')"
judge 2 / "from outside any repository" "$(sh_call 'gh pr merge 4')"
judge 2 / "a GitHub tool from outside any repository" "$(tool merge_pull_request)"
git -C "$work" remote add origin "$on"; git -C "$work" fetch -q; git -C "$work" -c user.name=t -c user.email=t@t commit -q --allow-empty -m x
git -C "$work" branch -q --set-upstream-to=origin/main; git -C "$work" config push.default upstream
judge 2 "$work" "a bare push whose upstream is main" "$(sh_call 'git push')"

[ $fail -eq 0 ] && echo "guard-remote: all $n passed"
exit $fail
