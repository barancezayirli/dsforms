#!/usr/bin/env perl
# PreToolUse hook (Bash and mcp__github__*): what reaches GitHub. Merging to main, and releasing, are the maintainer's.
# The command is read by ShellCommands.pm, as the shell reads it, so text that only quotes a refused command (a commit
# message, a heredoc, an echo) is not refused. Refused:
# - merging a pull request or turning on its auto-merge, by any route: a merge to main tags a version and publishes it;
# - pushing to main or master, and pushing a tag (a v* tag publishes the image); making a release or starting a workflow;
# - writing files or branches of the repository past git (GitHub tools, `gh api` contents, git/refs and merges routes),
#   which no local hook or gate would see;
# - opening a pull request that isn't a draft, with gh, a GitHub tool or `gh api .../pulls`;
# - a forced push, and a push that deletes a branch.
# A push must be readable: a branch that can't be read, or HEAD right after a switch, is refused.
# It catches an agent's slip. Known limits: ShellCommands.pm's, and gh or git aliases set beforehand. Input that can't be
# read is refused.
use strict;
use warnings;
use JSON::PP;
use FindBin;
use lib $FindBin::Bin;
use ShellCommands;

sub refuse { print STDERR "Blocked: $_[0]\nMerging to main and releasing are the maintainer's. Phases merge into the release branch with git merge; everything else reaches GitHub as a pushed branch and a draft pull request.\n"; exit 2 }

my $raw   = do { local $/; <STDIN> } // '';
my $input = eval { decode_json($raw) } or refuse("the tool call couldn't be read");
my $tool  = $input->{tool_name}  // '';
my $args  = $input->{tool_input} // {};

if ($tool =~ /^mcp__github__(.+)$/) {
  my $t = $1;
  refuse("merging a pull request is the maintainer's ($t)") if $t =~ /^(merge_pull_request|enable_pr_auto_merge)$/;
  refuse("$t writes to the repository past git and the gates; commit and push a branch")
    if $t =~ /^(push_files|create_or_update_file|delete_file|create_branch|update_pull_request_branch|create_repository|fork_repository)$/;
  refuse("a pull request is opened as a draft (draft: true)") if $t eq 'create_pull_request' && !$args->{draft};
  exit 0;
}
exit 0 unless $tool eq 'Bash';

my $switched = 0;  # an earlier command changed the branch
$ShellCommands::too_deep = sub { refuse("the command is nested too deep to read") };
ShellCommands::each_command($args->{command} // '', sub {
  my ($c) = @_;
  gh(@{ $c->{args} })   if $c->{name} eq 'gh';
  git($c)               if $c->{name} eq 'git';
  curl(@{ $c->{args} }) if $c->{name} =~ /^(curl|wget)$/;
});
exit 0;

# A route that merges, or writes to the repository past git.
sub api_route {
  my ($text) = @_;
  $text =~ s/%([0-9A-Fa-f]{2})/chr hex $1/ge;
  refuse("auto-merge is refused") if $text =~ m{pulls/[^/\s]+/ccr/auto_merge(\W|$)};
  refuse("merging a pull request is the maintainer's") if $text =~ m{pulls/[^/\s]+/merge(\W|$)};
  refuse("releasing is the maintainer's") if $text =~ m{/(releases|dispatches)(\W|$)};
  refuse("this writes to the repository past git and the gates; commit and push a branch")
    if $text =~ m{/(contents|git/(refs|commits|trees|blobs)|merges|merge-upstream|branches/\S+/(protection|rename)|rulesets)(/|\W|$)};
}

sub gh {
  my (@w, @plain);
  while (@_) { # -R and --hostname take a value, and can stand anywhere
    my $o = shift;
    if ($o =~ /^(-R|--repo|--hostname)$/) { shift; next }
    next if $o =~ /^(-R.+|--(repo|hostname)=.*)$/;
    push @w, $o;
  }
  @plain = grep { !/^-/ } @w;
  my ($group, $verb) = ($plain[0] // '', $plain[1] // '');
  refuse("merging a pull request is the maintainer's") if $group eq 'pr' && $verb eq 'merge';
  refuse("releasing is the maintainer's")
    if $group eq 'release' && $verb =~ /^(create|new|edit|upload|delete)$/ || $group eq 'workflow' && $verb eq 'run';
  refuse("a pull request is opened as a draft (--draft)")
    if $group eq 'pr' && $verb =~ /^(create|new)$/ && !grep { /^(--draft(=true)?|-d)$/ } @w;
  refuse("gh aliases hide what runs") if $group eq 'alias' && $verb =~ /^(set|import)$/;
  return unless $group eq 'api';
  my ($method, $fields, @draft) = ('', 0);
  for my $i (0 .. $#w) {
    my ($o, $next) = ($w[$i], $w[$i + 1] // '');
    if ($o =~ /^-[a-z]*X(.*)$/s) { $method = uc($1 ne '' ? $1 : $next) }
    elsif ($o eq '--method') { $method = uc $next }
    elsif ($o =~ /^--method=(.*)$/s) { $method = uc $1 }
    elsif ($o =~ /^(-f|-F|--field|--raw-field)$/) { $fields = 1; push @draft, $1 if $next =~ /^draft=(.*)$/s }
    elsif ($o =~ /^(?:-[fF]|--(?:raw-)?field=)(.+)$/s) { $fields = 1; my $v = $1; push @draft, $1 if $v =~ /^draft=(.*)$/s }
    elsif ($o =~ /^--input(=|$)/) { $fields = 1 }
  }
  $method ||= $fields ? 'POST' : 'GET';
  my $all = join ' ', @w;
  if ($verb eq 'graphql') {
    refuse("merging by GraphQL is refused") if $all =~ /mergePullRequest|enablePullRequestAutoMerge|mergeBranch|createCommitOnBranch|updateRef|createRef/;
    refuse("a GraphQL query read from a file can't be checked") if $all =~ /=@|--input/;
  }
  return if $method eq 'GET';
  api_route($all);
  refuse("a pull request is opened as a draft (-F draft=true)")
    if $method eq 'POST' && $all =~ m{/pulls/?(\?\S*)?(\s|$)} && (!@draft || grep { $_ ne 'true' } @draft);
}

sub curl {
  my $all = join ' ', @_;
  return unless $all =~ m{api\.github\.com}i;
  refuse("a write to GitHub's API goes through gh api, which is checked")
    if $all =~ /(^|\s)(-[a-zA-Z]*X\s*(?!GET\b|HEAD\b)\S|--(request|method)[ =](?!GET\b|HEAD\b)\S|-[a-zA-Z]*[dFT](\s|\S)|--(data|json|form|upload-file|post|body)\S*)/;
}

sub current_branch {
  my ($dir) = @_;
  return '' unless defined $dir;
  my $d = $dir eq '' ? '.' : $dir;
  my $b = qx{git -C \Q$d\E branch --show-current 2>/dev/null} // '';
  chomp $b;
  return $b;
}

sub git {
  my ($c) = @_;
  my ($dir, $sub, $args, $settings, $maybe) = ShellCommands::git_dir($c);
  my @w = @$args;
  refuse("git settings that change what a push does") if grep { /^(alias|push|remote|url|branch)\./i } @$settings;
  if ($sub =~ /^(switch|checkout|symbolic-ref)$/) { $switched = 1; return }
  refuse("git send-pack; use git push") if $sub eq 'send-pack';
  refuse("a git alias hides what runs") if $sub eq 'config' && grep { /^alias\./i } @w;
  return unless $sub eq 'push';
  my ($delete, @plain) = (0);
  while (@w) {
    my $o = shift @w;
    if ($o =~ /^--(.+)$/s) {
      (my $long = $1) =~ s/=.*//s;
      refuse("a forced push") if ShellCommands::long_option($o, qw(force force-with-lease force-if-includes mirror));
      refuse("a push that deletes a branch") if ShellCommands::long_option($o, qw(delete prune));
      refuse("a push of every branch (it would reach main)") if ShellCommands::long_option($o, qw(all branches));
      refuse("a push of tags (a v* tag publishes a release)") if ShellCommands::long_option($o, qw(tags follow-tags));
      shift @w if $o !~ /=/ && $long =~ /^(push-option|repo|receive-pack|exec|recurse-submodules)$/;
    }
    elsif ($o =~ /^-(.+)$/) {
      my $flags = $1;
      if ($flags =~ /^([a-np-zA-Z]*)o(.*)$/) { $flags = $1; shift @w if $2 eq '' }
      refuse("a forced push") if $flags =~ /f/;
      refuse("a push that deletes a branch") if $flags =~ /d/;
    }
    else { push @plain, $o }
  }
  my (undef, @refs) = @plain;
  refuse("a push that deletes a branch") if grep { /^:/ } @refs;
  refuse("a forced push") if grep { /^\+/ } @refs;
  my $here = sub {
    refuse("a push right after a switch; push in its own command, or name the branch") if $switched;
    my $b = @$maybe ? '' : current_branch($dir);
    refuse("a push whose branch can't be read; name it: git push origin <branch>") if $b eq '';
    return $b;
  };
  if (!@refs) {
    my $b = $here->();
    my $d = $dir eq '' ? '.' : $dir;
    my $to = qx{git -C \Q$d\E rev-parse --abbrev-ref '\@{push}' 2>/dev/null} // '';
    @refs = ($b, $to =~ m{^[^/]+/(.+?)\s*$} ? $1 : ());
  }
  refuse("a push of a tag (a v* tag publishes a release)") if (grep { m{(^|:)(refs/)?tags/|(^|:)v\d} } @refs) || ($refs[0] // '') eq 'tag';
  for (@refs) {
    my $to = /:(.*)$/s ? $1 : $_;
    refuse("a push whose branch can't be read; name it: git push origin <branch>") if $to =~ /[\$*]/;
    $to = $here->() if $to =~ /^(HEAD|@)$/;
    $to =~ s{^(refs/)?heads/}{};
    refuse("a push to $to is the maintainer's; push a feature, task or release branch") if $to =~ /^(main|master)$/i;
  }
}
