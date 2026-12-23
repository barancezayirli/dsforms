#!/usr/bin/env perl
# Used by guard-main.sh. Reads a Bash tool call's JSON on stdin and prints each folder its commands work in, one per
# line, without repeats: "." is the session's folder, "?" one that can't be read. cd itself works nowhere; `git -C`
# works in its folder, and a file it redirects to is in the folder the command runs in. A folder a command only may run
# in is printed too. Prints "?" for what it can't read, and when it found no command at all.
use strict;
use warnings;
use JSON::PP;
use FindBin;
use lib $FindBin::Bin;
use ShellCommands;

my %seen;
sub say_dir {
  my ($dir) = @_;
  my $d = !defined $dir || $dir =~ /\n/ ? '?' : $dir eq '' ? '.' : $dir;
  print "$d\n" unless $seen{$d}++;
}
$ShellCommands::unreadable = sub { say_dir(undef); exit 0 };

my $raw   = do { local $/; <STDIN> } // '';
my $input = eval { decode_json($raw) };
unless ($input) { say_dir(undef); exit 0 }
ShellCommands::each_command($input->{tool_input}{command} // '', sub {
  my ($c) = @_;
  if ($c->{name} eq 'git') {
    my ($dir, undef, undef, undef, $maybe) = ShellCommands::git_dir($c);
    say_dir($_) for $dir, @$maybe;
    return unless grep { !m{^(/dev/(null|std\w+)|-|\d+)$} } @{ $c->{redirects} };
  }
  say_dir($_) for $c->{dir}, @{ $c->{maybe} };
});
say_dir(undef) unless %seen;
exit 0;
