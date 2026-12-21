#!/usr/bin/env perl
# Used by guard-main.sh when it hands a command to another checkout. Reads the command on stdin and exits 0 when it
# reaches this project (ROOT) outside what the other checkout (TOP) owns, 1 when it doesn't. Two checks, either one
# keeps the call in this project:
# - Words, read as the shell reads them: they end at unquoted whitespace and ; & | ( ) < > `, quoted and unquoted
#   pieces next to each other join (`/pro''ject`, `/"pro"ject`), and a backslash takes the next character as it is.
#   Each word is tried whole, after its first `=` (`of=/x`, `--target-directory=/x`) and after a leading short
#   option (`-C/x`). A relative one is read from BASE, the folder the command moved into. Each is resolved: `.` and
#   `..` folded, and the longest part that exists has its symlinks resolved.
# - A fallback on the raw text: ROOT anywhere in it, unless the text there goes on into TOP (a worktree inside the
#   project). It fails closed: a look-alike such as `/a/project-old` keeps the call here too.
# A path inside both belongs to the deeper of the two: a worktree inside the project owns its files, a repository
# that contains the project doesn't own the project's.
use strict;
use warnings;
use Cwd qw(abs_path getcwd);

sub canon {
  my @parts;
  for (split m{/}, shift) {
    next if $_ eq '' || $_ eq '.';
    if ($_ eq '..') { pop @parts } else { push @parts, $_ }
  }
  for (my $i = @parts; $i > 0; $i--) {
    my $head = '/' . join('/', @parts[0 .. $i - 1]);
    next unless -e $head;
    my $real = abs_path($head);
    last unless defined $real;
    return $i < @parts ? $real . '/' . join('/', @parts[$i .. $#parts]) : $real;
  }
  return '/' . join('/', @parts);
}

sub within { my ($p, $d) = @_; return $p eq $d || index($p, "$d/") == 0 }

# The shell's words: quotes and backslashes removed, adjacent pieces joined.
sub words {
  my ($text) = @_;
  my (@words, $word, $in_word);
  my @chars = split //, $text;
  for (my $i = 0; $i < @chars; $i++) {
    my $c = $chars[$i];
    if ($c eq "'") {
      $in_word = 1;
      $word .= $chars[$i] while ++$i < @chars && $chars[$i] ne "'";
    } elsif ($c eq '"') {
      $in_word = 1;
      while (++$i < @chars && $chars[$i] ne '"') {
        $i++ if $chars[$i] eq '\\' && $i + 1 < @chars && $chars[$i + 1] =~ /["\\\$`]/;
        $word .= $chars[$i];
      }
    } elsif ($c eq '\\') {
      $in_word = 1;
      $word .= $chars[++$i] if $i + 1 < @chars;
    } elsif ($c =~ /[\s;&|()<>`]/) {
      push @words, $word if $in_word;
      ($word, $in_word) = ('', 0);
    } else {
      $in_word = 1;
      $word .= $c;
    }
  }
  push @words, $word if $in_word;
  return @words;
}

my $root = canon($ENV{ROOT});
my $top  = canon($ENV{TOP});
my $base = $ENV{BASE} // '.';
$base = getcwd() . "/$base" unless $base =~ m{^/};
my $top_owns_inner = length($top) > length($root) && within($top, $root);

local $/;
my $command = <STDIN> // '';
# The command arrives as its JSON string with only \" decoded: `\\` there is one backslash.
$command =~ s/\\\\/\\/g;

for my $word (words($command)) {
  my @tries = ($word);
  push @tries, $1 if $word =~ /^[^=]*=(.+)$/;
  push @tries, $1 if $word =~ /^-[A-Za-z](.+)$/;
  for my $try (@tries) {
    my $path = canon($try =~ m{^/} ? $try : "$base/$try");
    next unless within($path, $root);
    next if $top_owns_inner && within($path, $top);
    exit 0;
  }
}

# The fallback, on the raw text, for ROOT as given and as resolved.
for my $r ($ENV{ROOT}, $root) {
  my $at = -1;
  while (($at = index($command, $r, $at + 1)) >= 0) {
    my $rest = substr($command, $at);
    next if $top_owns_inner && (index($rest, $ENV{TOP}) == 0 || index($rest, $top) == 0);
    exit 0;
  }
}
exit 1;
