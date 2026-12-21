#!/usr/bin/env perl
# Used by guard-main.sh. Reads a Bash tool call's JSON on stdin and prints its command on one line, line breaks as "; "
# and tabs as spaces, without the heredoc bodies that are only data. ShellCommands.pm says which those are, as the shell
# reads them. Prints nothing when the call can't be read.
use strict;
use warnings;
use JSON::PP;
use FindBin;
use lib $FindBin::Bin;
use ShellCommands;

my $raw   = do { local $/; <STDIN> } // '';
my $input = eval { decode_json($raw) } or exit 0;
my $text  = $input->{tool_input}{command} // '';
my @data;
$ShellCommands::on_data  = sub { push @data, $_[0] };
$ShellCommands::too_deep = sub { die "nested too deep to read\n" };
# What can't be read keeps every line, so all of it is judged.
@data = () unless eval { ShellCommands::each_command($text, sub { }); 1 };
# A body is taken out once for each heredoc that holds it: the same lines as a command elsewhere leave one of the two
# behind, and it is judged.
for my $body (grep { $_ ne '' } @data) {
  my $at = index $text, "\n$body";
  substr($text, $at + 1, length $body) = '' if $at >= 0;
}
$text =~ s/\n/; /g;
$text =~ s/\t/ /g;
binmode STDOUT, ':utf8';
print $text;
