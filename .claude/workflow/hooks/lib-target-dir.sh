# Sourced by guard-main.sh and red-first.sh: which folder a Bash command works in, read one way for
# both hooks. Nothing here runs the command or expands anything but what is listed.

# fill_vars: the command on stdin, printed with the variables that plain `NAME=value` statements earlier in it set
# filled in ($NAME and ${NAME}), so `W=/x; cd "$W"` reads as `cd "/x"`. Nothing else is expanded: a path built any
# other way stays as written.
fill_vars() {
  perl -0777 -pe '
    my %v; my $out = "";
    for my $part (split /(;|&&|\|\||\n)/) {
      $part =~ s/\$\{?([A-Za-z_][A-Za-z0-9_]*)\}?/exists $v{$1} ? $v{$1} : "\$$1"/ge;
      if ($part =~ /^\s*([A-Za-z_][A-Za-z0-9_]*)=(\x27[^\x27]*\x27|"[^"]*"|\S+)\s*$/) {
        my ($name, $value) = ($1, $2);
        $value =~ s/^["\x27]|["\x27]$//g;
        $v{$name} = $value;
      }
      $out .= $part;
    }
    $_ = $out;'
}

# expand_home <folder>: `~`, `$HOME` and `${HOME}` at its start are the home folder.
expand_home() {
  case "$1" in
    "~") printf '%s' "$HOME" ;;
    "~/"*) printf '%s' "$HOME/${1#"~/"}" ;;
    '$HOME'|'${HOME}') printf '%s' "$HOME" ;;
    '$HOME/'*) printf '%s' "$HOME/${1#'$HOME/'}" ;;
    '${HOME}/'*) printf '%s' "$HOME/${1#'${HOME}/'}" ;;
    *) printf '%s' "$1" ;;
  esac
}

# A folder word: double-quoted, single-quoted or bare.
_target_word='(?:"([^"]+)"|\x27([^\x27]+)\x27|([^\s;&|"\x27]+))'

# leading_dir <command>: the folder a command starts by moving into, `cd <dir>` or `git -C <dir>`, after any leading
# `NAME=value` statements (they only set variables); home expanded. Empty when it starts with neither.
leading_dir() {
  local dir
  dir=$(printf '%s' "$1" | W="$_target_word" perl -0777 -ne '
    1 while s/^\s*[A-Za-z_][A-Za-z0-9_]*=(?:\x27[^\x27]*\x27|"[^"]*"|[^\s;&|]*)\s*(?:;|&&|\n)//;
    print $1 // $2 // $3 if /^\s*(?:cd\s+|git\s+-C\s*)$ENV{W}/;')
  expand_home "$dir"
}

# git_c_dir <subcommand> <command>: the folder of the first `git -C <dir> <subcommand>` anywhere in the command, as a
# command of its own (at the start, or after ; & | ( or a line break); home expanded. Empty when there is none.
git_c_dir() {
  local dir
  dir=$(printf '%s' "$2" | W="$_target_word" SUB="$1" perl -0777 -ne '
    print $1 // $2 // $3 if /(?:^|[;&|(\n])\s*git\s+-C\s*$ENV{W}\s+\Q$ENV{SUB}\E(?:\s|$)/;')
  expand_home "$dir"
}
