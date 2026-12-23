#!/usr/bin/env perl
# PreToolUse(Bash) hook: refuse a git command that throws away uncommitted work in the files, in a repository with
# .claude/workflow.conf (or one that can't be read). Refused: `git checkout [<ref>] [--] <path>`, `git checkout -p`,
# `git restore` (but `--staged` alone), `git stash` (but `list` and `show`), `git reset --hard|--merge|--keep`,
# `git clean -f`, a forced or discarding checkout or switch, and `git worktree remove --force`. Making or moving to a
# branch is not refused. The command is read by ShellCommands.pm (its known limits apply), so quoted text is not.
# To undo a deliberate break, edit the file back and check `git diff <file>` is empty.
use strict;
use warnings;
use JSON::PP;
use FindBin;
use lib $FindBin::Bin;
use ShellCommands;

sub refuse {
  my ($what) = @_;
  print STDERR "Blocked: this throws away uncommitted work in the files:\n  $what\n"
    . "To undo a change you made on purpose, edit the file back and check `git diff <file>` is empty.\n"
    . "To try code without touching this checkout, use a git worktree of your own.\n";
  exit 2;
}
$ShellCommands::unreadable = sub { refuse("a command that can't be read; write it more simply") };

my $raw   = do { local $/; <STDIN> } // '';
my $input = eval { decode_json($raw) } or refuse("the tool call couldn't be read");
ShellCommands::each_command($input->{tool_input}{command} // '', sub {
  my ($c) = @_;
  return unless $c->{name} eq 'git';
  my ($dir, $sub, $args, undef, $maybe) = ShellCommands::git_dir($c);
  for my $d ($dir, @$maybe) {
    refuse("git $sub @$args") if discards($d, $sub, @$args) && guarded($d);
  }
});
exit 0;

sub guarded {
  my ($dir) = @_;
  return 1 unless defined $dir;
  my $d = $dir eq '' ? '.' : $dir;
  return 1 unless -d $d;
  my $top = qx{git -C \Q$d\E rev-parse --show-toplevel 2>/dev/null} // '';
  chomp $top;
  return $top ne '' && -f "$top/.claude/workflow.conf";
}

# short <letter> <words>: whether a cluster of short options holds the letter.
sub short { my ($letter, @w) = @_; return scalar grep { /^-[A-Za-z]*\Q$letter\E/ } @w }
sub long { my ($names, @w) = @_; return scalar grep { ShellCommands::long_option($_, @$names) } @w }

sub discards {
  my ($dir, $sub, @w) = @_;
  if ($sub eq 'checkout') {
    return 1 if grep { $_ eq '--' || $_ eq '.' || $_ eq './' } @w;
    return 1 if short('p', @w) || short('f', @w) || short('m', @w);
    return 1 if long([qw(patch force merge ours theirs pathspec-from-file)], @w);
    return 0 if short('b', @w) || short('B', @w) || short('t', @w) || long([qw(orphan track)], @w);
    my @plain = grep { !/^-/ } @w;
    return 1 if @plain > 1;
    return 0 unless @plain;
    my $d = defined $dir && $dir ne '' ? $dir : '.';
    return 0 unless -e ($plain[0] =~ m{^/} ? $plain[0] : "$d/$plain[0]");
    return system("git -C \Q$d\E rev-parse -q --verify \Q$plain[0]\E^{commit} >/dev/null 2>&1") != 0;
  }
  return short('f', @w) || short('m', @w) || long([qw(force discard-changes merge)], @w) if $sub eq 'switch';
  if ($sub eq 'restore') {
    return 1 unless short('S', @w) || long(['staged'], @w);
    return short('W', @w) || long(['worktree'], @w);
  }
  return ($w[0] // '') !~ /^(list|show)$/ if $sub eq 'stash';
  return long([qw(hard merge keep)], @w) if $sub eq 'reset';
  return short('f', @w) || long(['force'], @w) if $sub eq 'clean';
  return ($w[0] // '') eq 'remove' && (short('f', @w) || long(['force'], @w)) if $sub eq 'worktree';
  return 0;
}
