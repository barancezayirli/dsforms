#!/bin/bash
# Tests for no-discard.sh: which git commands it refuses in a project with .claude/workflow.conf, and that it does
# nothing elsewhere. Run: no-discard.test.sh
hook="$(cd "$(dirname "$0")" && pwd)/no-discard.sh"
fail=0
on="$(mktemp -d)"; git -C "$on" init -q; mkdir -p "$on/.claude"; : > "$on/.claude/workflow.conf"
: > "$on/hooks.sh"; git -C "$on" -c user.name=t -c user.email=t@t commit -q --allow-empty -m init; git -C "$on" branch -q main 2>/dev/null
off="$(mktemp -d)"; git -C "$off" init -q

run() { # <dir> <command> -> exit code
  (cd "$1" && jq -n --arg c "$2" '{tool_input:{command:$c}}' | "$hook" >/dev/null 2>&1); echo $?
}
check() { # <want> <dir> <command>
  got=$(run "$2" "$3")
  [ "$got" = "$1" ] || { echo "FAIL want=$1 got=$got :: $3"; fail=1; }
}

for c in 'git checkout -- internal/a.go' 'git checkout HEAD -- internal/a.go' 'git checkout -p' 'git checkout .' \
         'git restore internal/a.go' 'git restore --worktree --staged a.go' 'git stash' 'git stash push -m x' \
         'git stash pop' 'git stash drop' 'git reset --hard' 'git reset --hard HEAD~1' 'git clean -fd' \
         'git clean --force' 'make fmt && git checkout -- a.go' 'git -C /x checkout -- a.go' \
         'echo hi; git stash' 'git checkout hooks.sh' '/usr/bin/git checkout -- a.go' 'git --no-pager stash' \
         'git --git-dir=.git checkout -- a.go' 'git checkout -f main' 'git switch --discard-changes main' \
         'git switch -f main' 'git reset --merge' 'git reset --keep HEAD~1' \
         'git stash && git status' 'git status && git stash; git log' 'git stash "$(git rev-parse HEAD)"' \
         'git reset --hard "$(git merge-base HEAD main)"' 'git checkout -- x "$(git log -1)"' 'echo "$(git stash)"' \
         'git reset --har' 'git clean --forc' 'env -i git stash' 'timeout 5 git reset --hard' 'bash -c "git stash"' \
         'git stash # git list' 'git stash > git status' 'git -c x.y=z stash' '(git stash)' 'if true; then git stash; fi' \
         'git checkout HEAD hooks.sh' 'git checkout --theirs a.go' 'git restore -SW a.go' 'git worktree remove --force ../x'; do
  check 2 "$on" "$c"
done
for c in 'git status' 'git checkout -b phase-0/t4' 'git checkout main' 'git switch -c fix/x' 'git switch main' \
         'git restore --staged a.go' 'git stash list' 'git stash show -p' 'git reset HEAD~1' 'git reset --soft HEAD~1' \
         'git clean -n' 'git diff -- a.go' 'git log -- a.go' 'echo "git checkout -- is refused"' \
         'git commit -m "say git stash is refused"' 'grep -rn "git reset --hard" .claude' 'git branch stash' 'git show stash' \
         'git worktree remove ../x' 'git clean -nd' 'git checkout -q main' 'git checkout -b x main'; do
  check 0 "$on" "$c"
done
check 2 "$off" "cd $on && git stash"
check 2 "$off" "git -C $on stash"
check 0 "$on" "cd $off && git stash"
check 2 "$on" "cd $off && true; cd - && git stash"
check 2 "$off" 'cd "$D" && git stash'
check 2 "$on" "cd $off | cat; git stash"
check 2 "$on" "false && cd $off; git stash"
check 2 "$on" "cd $off & git stash"
check 2 "$on" "f() { cd $off; }; git stash"
check 2 "$on" "cd /no/such/folder; git stash"
check 0 "$on" "cd $off; git stash"
check 2 "$off" "GIT_DIR=$on/.git git stash"
check 2 "$off" "GIT_WORK_TREE=$on git reset --hard"
check 2 "$off" "export GIT_DIR=$on/.git; git stash"
check 2 "$off" "GIT_DIR=$on/.git; export GIT_DIR; git stash"
check 2 "$off" "env GIT_DIR=$on/.git git stash"
check 2 "$off" "env -u X GIT_COMMON_DIR=$on/.git git stash"
check 0 "$off" "GIT_PAGER=cat git stash"
check 2 "$on" 'cat <<EOF | bash
git stash
EOF'
check 2 "$on" 'bash -s <<EOF
git stash
EOF'
check 2 "$on" '<<EOF bash
git stash
EOF'
check 2 "$on" 'cat <<EOF | sudo -u me sh
git stash
EOF'
check 2 "$on" 'cat <<EOF |
git stash
EOF
bash'
check 2 "$on" 'bash <<< "git stash"'
check 2 "$on" "echo \$'it\\'s'; git stash"
check 2 "$on" "echo \$(echo \$'it\\'s )'; git stash)"
check 2 "$on" "git \$'sta\\x73h'"
check 0 "$on" "echo \$'it\\'s; git stash'"
check 2 "$on" 'function g { git stash; }; g'
check 2 "$on" 'cat <((git stash); (true))'
check 2 "$on" 'cat <<EOF
$("git" "stash")
EOF'
check 2 "$on" "true | while true; pushd $off; do break; done; git stash"
check 0 "$on" 'cat <<EOF
"$(git status)" its $(git log) \$(git stash)
EOF'
check 2 "$on" '((git stash); true)'
check 2 "$on" '((git stash) )'
check 2 "$on" '((git stash); (true))'
check 2 "$on" '((true); (git stash))'
check 2 "$on" 'x=$((git stash); (true))'
check 2 "$on" 'x=$((git stash) )'
check 2 "$on" 'echo "$((git stash); (true))"'
check 2 "$on" '((x=1; git stash'
check 2 "$on" '((x = (1+2)*3)); git stash'
check 2 "$on" 'echo $(( (1+2) * $(git stash; echo 3) ))'
check 0 "$on" '((x = (1+2) << 3)); git status'
check 0 "$on" 'echo $(( (1+2) * 3 )) "$((4*(5+6)))" && git status'
check 0 "$on" 'cat <<EOF | tee notes.md
git stash
EOF'
check 0 "$on" 'cat <<< "git stash"'
check 0 "$off" 'git checkout -- a.go\'
check 0 "$off" 'git stash'

rm -rf "$on" "$off"
[ $fail -eq 0 ] && echo "no-discard: all cases pass"
exit $fail
