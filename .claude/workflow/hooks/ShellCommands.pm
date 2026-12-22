package ShellCommands;
# Reads a Bash tool call's command as the shell does, for the hooks that judge it (guard-remote, no-discard, guard-main):
# one reader, so what one hook sees every hook sees.
#
#   ShellCommands::each_command($text, sub { my ($c) = @_; … });
#
# The sub gets each simple command in order: {name} without its folder ('' when it only assigns, moves or redirects),
# {args}, {dir} the folder it runs in ('' is the session's, undef when it can't be read), {maybe} the other folders it
# may run in, {redirects} the files it redirects to or from, {git_env} when GIT_DIR, GIT_CONFIG_* or their like is set for it.
#
# Read as commands: pipes, lists, subshells, $(…) and backquotes (quoted, or in a heredoc that expands), `bash -c '…'`,
# a heredoc fed to a shell, eval, what env, sudo, timeout, xargs, find and their like run, and a git, gh or
# shell command among the words of any program but the $TEXT ones. Read as data: quoted text, comments, and heredoc bodies. cd, pushd and popd move {dir}; a subshell's moves end with it. A move that may not happen or not
# last (after && or ||, in a pipeline, the background, a block or a function, or to a folder that isn't there) leaves
# the folders it came from in {maybe}. `NAME=value` on its own sets a
# variable that later words of the same call use; any other `$` stays in the word, so a caller can see it wasn't read.
# Known limits: text piped to a shell (`echo … | bash`), a heredoc inside a `((…) )`, a script file, a command name built from a variable, an alias or function, and a heredoc in a shape the
# shell itself would warn about (its end is missing: its lines are read as commands).
use strict;
use warnings;

my $SHELLS   = qr/^(bash|sh|zsh|dash|ksh)$/;
# Programs whose words are text to print, search or look up, or that are judged by their own name: a "git" among their
# words is not run. Any other program may run what it is given (flock, script, ssh, one not made yet), so its words are read.
my $TEXT     = qr/^(git|gh|curl|wget|echo|printf|say|test|\[|\[\[|grep|egrep|fgrep|rg|ag|ack|sed|awk|gawk|perl|jq|yq|cat|head|tail|less|ls|cp|mv|rm|mkdir|touch|chmod|which|whereis|type|hash|man|brew|apt|apt-get|for|case|select|read|local|declare|typeset|export|readonly|unset|alias)$/;
my $WRAPPERS = qr/^(command|builtin|exec|env|sudo|doas|nohup|nice|timeout|gtimeout|stdbuf|setsid|xargs|parallel|find|watch|caffeinate|time)$/;

my $GIT_ENV = qr/^(?:GIT_DIR|GIT_WORK_TREE|GIT_COMMON_DIR|GIT_CONFIG\w*)\b/;

sub each_command {
  my ($text, $on) = @_;
  my $state = { on => $on, dir => '', maybe => [], old => undef, stack => [], vars => {}, git_env => 0, block => 0 };
  _run($state, $text, 0);
}

# unreadable: the caller's way to refuse what can't be read: nested too deep, or read differently by each shell.
# on_data: called with each heredoc body that is only data: fed to no shell, and expanding to no command.
# Only for one that stands in the call's text as it is, not for one inside a word that is itself run.
our $on_data;
our $unreadable = sub { die "can't be read\n" };

sub base_name { my ($n) = @_; $n =~ s{.*/}{}; return $n }

sub join_dir {
  my ($from, $to) = @_;
  return undef if !defined $to || $to =~ /[\$*?`]/;
  my $home = $ENV{HOME} // '';
  $to =~ s{^~(?=/|$)}{$home};
  return $to if $to =~ m{^/};
  return undef if $to =~ /^~/ || !defined $from;
  return $from eq '' ? $to : "$from/$to";
}

sub _run {
  my ($s, $text, $depth) = @_;
  $unreadable->() if $depth > 12;
  _parse($s, $text, $depth);
}

sub _copy { my ($s) = @_; return { %$s, maybe => [@{ $s->{maybe} }], stack => [@{ $s->{stack} }], vars => { %{ $s->{vars} } } } }

# _tell: one command to the caller's sub, from where it runs.
sub _tell {
  my ($s, $name, $args, $redirects, $git_env) = @_;
  $s->{on}->({
    name => $name, args => [@$args], dir => $s->{dir}, maybe => [@{ $s->{maybe} }], redirects => $redirects,
    git_env => $s->{git_env} || $git_env || 0,
  });
}

# Whether a command runs what it is fed: a shell among its words, or `source` of its own input.
sub _reads_commands {
  my (@w) = @_;
  return 1 if grep { base_name($_) =~ $SHELLS } @w;
  return scalar grep { $w[$_] =~ /^(source|\.)$/ && $w[$_ + 1] =~ m{^/(dev|proc/self)/(stdin|fd/\d+)$} } 0 .. $#w - 1;
}

# A nested run whose cd and variables don't reach the caller's.
sub _run_apart {
  my ($s, $text, $depth, $git_env) = @_;
  my $inner = _copy($s);
  $inner->{git_env} ||= $git_env || 0;
  _run($inner, $text, $depth);
}

sub _parse {
  my ($s, $text, $depth, $data) = @_; # $data: the text only expands (a heredoc), so just its substitutions run
  my @c = split //, $text;
  my $n = @c;
  my (@words, $word, @redirects, @heredocs, @subshells);
  my ($redirect, $arith) = (0, 0);
  my $before = '';      # the operator before the command being read
  my $line_shell = 0;   # a shell is run somewhere on this line: its heredocs may feed it
  my $line_git   = 0;   # and git settings are given to a command on it
  my @strings;          # here-strings of the command being read

  my $end_word = sub {
    if (defined $word) {
      if ($redirect) { push @{ $redirect eq 'string' ? \@strings : \@redirects }, $word; $redirect = 0 }
      else { push @words, $word }
    }
    undef $word;
  };
  my $end_command = sub {
    my ($after) = @_; # the operator that ends it
    $end_word->();
    $redirect = 0;
    if (@words || @redirects) {
      $line_shell ||= _reads_commands(@words);
      my $git = grep { $_ =~ $GIT_ENV } @words;
      $line_git ||= $git;
      if (@strings && _reads_commands(@words)) { _run_apart($s, $_, $depth + 1, $git) for @strings }
      _judge($s, [@words], [@redirects], $depth, $before, $after // '');
    }
    @words = @redirects = @strings = ();
    $before = $after // '';
  };

  # inside(<index of the opening character>, <closing character>): the text up to the close, and its index. Quotes and
  # heredocs in it keep their own brackets.
  my $inside = sub {
    my ($i, $close) = @_;
    my ($level, $quote, @pending) = (1, '');
    my $start = $i + 1;
    while (++$i < $n) {
      my $ch = $c[$i];
      if ($ch eq '\\' && $quote ne "'") { $i++; next }
      if ($quote) { $quote = '' if $ch eq $quote; next }
      if ($close eq '`') { last if $ch eq '`'; next }
      if ($ch eq '$' && ($c[$i + 1] // '') eq "'") { (undef, $i) = _ansi_quoted(\@c, $i + 1) }
      elsif ($ch =~ /["']/) { $quote = $ch }
      elsif ($ch eq '(') { $level++ }
      elsif ($ch eq ')') { last if --$level == 0 }
      elsif ($ch eq '<' && ($c[$i + 1] // '') eq '<') {
        if (($c[$i + 2] // '') eq '<') { $i += 2; next }
        my ($doc, $end) = _heredoc_mark(\@c, $i);
        if ($doc) { push @pending, $doc; $i = $end }
      }
      elsif ($ch eq "\n" && @pending) {
        for my $doc (@pending) { my (undef, $end) = _heredoc_body(\@c, $i, $doc); $i = $end if defined $end }
        @pending = ();
      }
    }
    my $end = $i < $n ? $i : $n;
    return (join('', @c[$start .. $end - 1]), $end);
  };
  # A substitution that starts at $i is judged; returns where it ends, or -1.
  my $substitute = sub {
    my ($i) = @_;
    my ($inner, $end);
    if ($c[$i] eq '$' && ($c[$i + 1] // '') eq '(') {
      ($inner, $end) = $inside->($i + 1, ')');
      if (_arithmetic("$inner)")) { # only what it substitutes runs
        _substitutions($s, substr($inner, 1, -1), $depth);
        $word = ($word // '') . '$(())';
        return $end;
      }
    }
    elsif ($c[$i] eq '`') { ($inner, $end) = $inside->($i, '`'); $inner =~ s/\\([`\\\$])/$1/g }
    else { return -1 }
    _run_apart($s, $inner, $depth + 1);
    $word = ($word // '') . '$()';
    return $end;
  };
  # A variable at $i: its value when this call set it, else as written. Returns where it ends, or -1.
  my $variable = sub {
    my ($i) = @_;
    return -1 unless $c[$i] eq '$';
    my $rest = join '', @c[$i .. ($i + 80 < $n ? $i + 80 : $n - 1)];
    return -1 unless $rest =~ /^\$(?:\{([A-Za-z_]\w*)\}|([A-Za-z_]\w*))/;
    my $name = $1 // $2;
    my $whole = $&;
    my $value = exists $s->{vars}{$name} ? $s->{vars}{$name} : $name eq 'HOME' ? $ENV{HOME} : undef;
    $word = ($word // '') . ($value // $whole);
    return $i + length($whole) - 1;
  };

  if ($data) {
    for (my $i = 0; $i < $n; $i++) {
      if ($c[$i] eq '\\') { $i++; next }
      my $end = $substitute->($i);
      $i = $end if $end >= 0;
    }
    return;
  }
  for (my $i = 0; $i < $n; $i++) {
    my $ch   = $c[$i];
    my $next = $c[$i + 1] // '';
    my $end;
    if    (($end = $substitute->($i)) >= 0) { $i = $end }
    elsif (($end = $variable->($i)) >= 0)   { $i = $end }
    elsif ($ch eq '$' && $next eq "'") { my ($value, $close) = _ansi_quoted(\@c, $i + 1); $word = ($word // '') . $value; $i = $close }
    elsif ($ch eq "'") { $word //= ''; $word .= $c[$i] while ++$i < $n && $c[$i] ne "'" }
    elsif ($ch eq '"') {
      $word //= '';
      while (++$i < $n && $c[$i] ne '"') {
        if    (($end = $substitute->($i)) >= 0) { $i = $end }
        elsif (($end = $variable->($i)) >= 0)   { $i = $end }
        else {
          if ($c[$i] eq '\\' && $i + 1 < $n) { $i++; next if $c[$i] eq "\n" }
          $word .= $c[$i];
        }
      }
    }
    elsif ($ch eq '\\') { if ($next eq "\n") { $i++ } elsif ($i + 1 < $n) { $word = ($word // '') . $c[++$i] } }
    elsif ($arith) {
      $arith++ if $ch eq '(';
      if ($ch eq ')' && --$arith == 0) { $i++; undef $word; @words = (); $before = '' }
    }
    elsif ($ch eq '(' && $next eq '(' && !defined $word && !@words && _arithmetic(join '', @c[$i + 1 .. $n - 1])) { $arith = 1; $i++ }
    elsif ($ch eq '<' && $next eq '<' && ($c[$i + 2] // '') ne '<') {
      my ($doc, $mark_end) = _heredoc_mark(\@c, $i);
      if ($doc) {
        undef $word if defined $word && $word =~ /^\d+$/;
        $end_word->();
        push @heredocs, $doc;
        $i = $mark_end;
      }
      else { $i++ }
    }
    elsif ($ch =~ /[<>]/ && $next eq '(') { # process substitution: its command follows, in a subshell
      $end_command->('<(');
      push @subshells, [$s->{dir}, [@{ $s->{maybe} }], $s->{old}, [@{ $s->{stack} }], $s->{block}];
      $i++;
    }
    elsif ($ch eq '<' && $next eq '<') { $end_word->(); $i += 2; $redirect = 'string' } # <<<
    elsif ($ch =~ /[<>]/ || $ch eq '&' && $next eq '>') {
      undef $word if defined $word && $word =~ /^\d+$/; # the stream's number
      $end_word->();
      $i++ while $i + 1 < $n && $c[$i + 1] =~ /[<>&|]/;
      $redirect = 1;
    }
    elsif ($ch eq '#' && !defined $word) { $i++ while $i + 1 < $n && $c[$i + 1] ne "\n" }
    elsif ($ch eq "\n") {
      my $continues = $before eq '|' && !defined $word && !@words; # `cmd <<EOF |` at the line's end
      $end_command->("\n") unless $continues;
      for my $doc (@heredocs) {
        my ($body, $body_end) = _heredoc_body(\@c, $i, $doc);
        next unless defined $body_end; # no end: its lines are read as commands
        $i = $body_end;
        my $joined = _join_lines($body);
        # After `|` at the line's end, what reads it is still to come, and so are its git settings.
        if ($line_shell || $continues) { _run_apart($s, $body, $depth + 1, $line_git || $continues) }
        elsif (!$doc->{quoted} && $joined =~ /\$\(|`/) { _substitutions($s, $joined, $depth) }
        elsif ($on_data)               { $on_data->($body) }
      }
      @heredocs   = ();
      $line_shell = $line_git = 0;
    }
    elsif ($ch eq '(') {
      $end_command->('(');
      push @subshells, [$s->{dir}, [@{ $s->{maybe} }], $s->{old}, [@{ $s->{stack} }], $s->{block}];
      $s->{block}++ if $next eq ')'; # `f()`: what follows is a function's body
    }
    elsif ($ch eq ')') {
      $end_command->(')');
      if (my $was = pop @subshells) {
        my $block = $s->{block};
        ($s->{dir}, $s->{maybe}, $s->{old}, $s->{stack}, $s->{block}) = @$was;
        $s->{block} = $block if ($c[$i - 1] // '') eq '(';
      }
    }
    elsif ($ch =~ /[;&|]/) {
      my $op = $ch;
      if ($next eq $ch || $ch eq '|' && $next eq '&') { $op = $ch . $next; $i++ }
      $end_command->($op eq '|&' ? '|' : $op);
    }
    elsif ($ch =~ /\s/) { $end_word->() }
    else { $word = ($word // '') . $ch }
  }
  $end_command->('');
}

# _arithmetic(<text from the second bracket of `((`>): whether that bracket's own close is followed at once by another,
# which makes it `((…))`. Otherwise the two open nested subshells, `((a); b)`, and what is in them runs.
sub _arithmetic {
  my ($text) = @_;
  return 0 unless $text =~ /^\(/;
  my ($level, $quote) = (0, '');
  while ($text =~ /(\\.|["'()])/gs) {
    my $t = $1;
    next if length $t > 1;
    if ($quote) { $quote = '' if $t eq $quote; next }
    if    ($t =~ /["']/) { $quote = $t }
    elsif ($t eq '(')    { $level++ }
    elsif (--$level == 0) { return substr($text, pos $text, 1) eq ')' }
  }
  return 0;
}

# The $'…' whose quote is at $i: its text, with its escapes read, and the index of its closing quote.
sub _ansi_quoted {
  my ($c, $i) = @_;
  my $n = @$c;
  my $raw = '';
  while (++$i < $n && $c->[$i] ne "'") {
    $raw .= $c->[$i];
    $raw .= $c->[++$i] if $c->[$i] eq '\\' && $i + 1 < $n;
  }
  my %plain = (n => "\n", t => "\t", r => "\r", a => "\a", b => "\b", e => "\e", E => "\e", f => "\f");
  $raw =~ s/\\(?:x([0-9A-Fa-f]{1,2})|u([0-9A-Fa-f]{1,4})|U([0-9A-Fa-f]{1,8})|([0-7]{1,3})|(.))/
    defined $1 ? chr hex $1 : defined $2 ? chr hex $2 : defined $3 ? chr hex $3 : defined $4 ? chr oct $4 : $plain{$5} \/\/ $5/gse;
  return ($raw, $i);
}

# The heredoc mark at $i (`<<EOF`, `<<-'EOF'`): its end word, and the index of its last character.
sub _heredoc_mark {
  my ($c, $i) = @_;
  my $n = @$c;
  $i += 2;
  my $dash = 0;
  if (($c->[$i] // '') eq '-') { $dash = 1; $i++ }
  $i++ while $i < $n && $c->[$i] =~ /[ \t]/;
  my ($word, $quoted) = ('', 0);
  while ($i < $n && $c->[$i] !~ /[\s;&|<>()]/) {
    my $ch = $c->[$i];
    if ($ch =~ /["']/) {
      $quoted = 1;
      while (++$i < $n && $c->[$i] ne $ch) { $word .= $c->[$i] }
    }
    elsif ($ch eq '\\') { $quoted = 1; $word .= $c->[++$i] // '' }
    else { $word .= $ch }
    $i++;
  }
  return (undef, $i) if $word eq '' && !$quoted;
  return ({ word => $word, quoted => $quoted, dash => $dash }, $i - 1);
}

# The heredoc's body after the line break at $i, and the index of the line break that ends its last line (the text's
# end when there is none). Nothing when its end word never comes.
# The lines of an unquoted heredoc as the shell reads them: one that ends in a backslash goes on in the next, unless that
# backslash is itself escaped.
sub _join_lines {
  my ($text) = @_;
  $text =~ s/\\(\n|.)/$1 eq "\n" ? '' : "\\$1"/ge;
  return $text;
}

sub _heredoc_body {
  my ($c, $i, $doc) = @_;
  my $n = @$c;
  my ($body, $at, $before) = ('', $i + 1, ''); # $before: the lines that go on in the one being read
  while ($at <= $n - 1) {
    my $to = $at;
    $to++ while $to < $n && $c->[$to] ne "\n";
    my $line = $at <= $to - 1 ? join('', @$c[$at .. $to - 1]) : '';
    (my $bare = $line) =~ s/^\t+//;
    if ($before eq '') { return ($body, $to < $n ? $to : $n - 1) if ($doc->{dash} ? $bare : $line) eq $doc->{word} }
    else {
      # An end mark after a line that goes on, or split by one: bash and zsh don't agree on where such a heredoc ends.
      (my $whole = _join_lines("$before$line")) =~ s/\t//g;
      $unreadable->() if $bare eq $doc->{word} || $whole eq $doc->{word};
    }
    $before = !$doc->{quoted} && _join_lines("$line\n") !~ /\n\z/ ? "$before$line\n" : '';
    $body .= "$line\n";
    $at = $to + 1;
  }
  return;
}

# Judges what a text that expands would run: its $(…) and backquotes. Its quotes are plain text.
sub _substitutions {
  my ($s, $text, $depth) = @_;
  $unreadable->() if $depth > 12;
  _parse(_copy($s), $text, $depth + 1, 1) if $text =~ /\$\(|`/;
}

sub _judge {
  my ($s, $words, $redirects, $depth, $before, $after) = @_;
  local $on_data; # a command held in a word (bash -c, eval) was unquoted: its text isn't the call's
  my @w = @$words;
  # Nothing but assignments: they hold for the rest of the call.
  if (@w && !grep { !/^[A-Za-z_]\w*=/s } @w) {
    for (@w) {
      $s->{git_env} = 1 if $_ =~ $GIT_ENV;
      /^([A-Za-z_]\w*)=(.*)$/s and $s->{vars}{$1} = $2;
    }
    _tell($s, '', [], $redirects) if @$redirects;
    return;
  }
  my ($git_env, $condition) = (0, 0);
  while (@w && $w[0] =~ /^(?:[A-Za-z_]\w*(?:\[[^\]]*\])?\+?=.*|\{|\}|!|if|then|do|done|else|elif|fi|while|until|coproc|esac|function)$/s) {
    my $lead = shift @w;
    if ($lead eq 'function') { shift @w; next } # its name; the `{` after it opens the block
    $git_env = 1 if $lead =~ $GIT_ENV;
    $condition = 1 if $lead =~ /^(if|elif|while|until|!|coproc)$/;
    $s->{block}++ if $lead =~ /^(if|while|until|\{)$/;
    $s->{block}-- if $lead =~ /^(fi|done|esac|\})$/ && $s->{block} > 0;
  }
  if (!@w) { _tell($s, '', [], $redirects) if @$redirects; return }
  my $name = base_name(shift @w);
  $s->{block}++ if $name =~ /^(case|for|select)$/;
  if ($name =~ /^(for|select|read|local|declare|typeset|export|readonly|unset)$/) {
    for (@w) {
      $s->{git_env} = 1 if $name ne 'unset' && $_ =~ $GIT_ENV;
      if ($name !~ /^(for|select|read|unset)$/ && /^([A-Za-z_]\w*)=(.*)$/s) { $s->{vars}{$1} = $2 }
      elsif (/^([A-Za-z_]\w*)$/) { delete $s->{vars}{$1} unless $name =~ /^(export|readonly)$/ }
      last if $name =~ /^(for|select)$/;
    }
  }
  if ($name =~ $WRAPPERS) {
    # Whatever its own options, the command it runs is one of its words, or a word that holds one (env -S, sh -c).
    _tell($s, $name, \@w, $redirects, $git_env);
    my $inner = _copy($s);
    $inner->{dir} = _wrapper_dir($s, $name, @w) if $name =~ /^(env|sudo)$/;
    $inner->{git_env} ||= $git_env || grep { $_ =~ $GIT_ENV } @w;
    for my $i (0 .. $#w) {
      if ($w[$i] =~ /\s/) { _run(_copy($inner), $w[$i], $depth + 1) }
      elsif (base_name($w[$i]) =~ /^(gh|git|curl|wget|eval)$/ || base_name($w[$i]) =~ $SHELLS) {
        $unreadable->() if $depth > 12;
        _judge(_copy($inner), [@w[$i .. $#w]], [], $depth + 1, $before, $after);
      }
    }
    return;
  }
  if ($name =~ $SHELLS) {
    for my $i (0 .. $#w) {
      next unless $w[$i] =~ /^-[a-z]*c[a-z]*$/ && defined $w[$i + 1];
      my $inner = _copy($s);
      $inner->{git_env} ||= $git_env;
      _run($inner, $w[$i + 1], $depth + 1);
    }
  }
  elsif ($name eq 'eval') {
    _tell($s, '', [], $redirects) if @$redirects;
    # What the text itself sets stays (1); what stands in front of eval ends with it.
    my $was = $s->{git_env};
    $s->{git_env} ||= 'eval' if $git_env;
    _run($s, join(' ', @w), $depth + 1);
    $s->{git_env} = $was if $s->{git_env} eq 'eval';
    return;
  }
  elsif ($name =~ /^(cd|pushd|popd)$/) {
    _tell($s, '', [], $redirects) if @$redirects;
    _move($s, $name, (grep { $_ eq '-' || !/^-/ } @w)[0], $condition || $s->{block} || $before =~ /^(&&|\|\||\|)$/ || $after =~ /^(\||&)$/);
    return;
  }
  _tell($s, $name, \@w, $redirects, $git_env);
  return if $name =~ $TEXT || $name =~ $SHELLS;
  for my $i (0 .. $#w) {
    my $inner = _copy($s);
    $inner->{git_env} ||= $git_env;
    if ($w[$i] =~ /^-[a-z]*c$/ && ($w[$i + 1] // '') =~ /\s/) { _run($inner, $w[$i + 1], $depth + 1) }
    elsif (base_name($w[$i]) =~ /^(gh|git|eval)$/ || base_name($w[$i]) =~ $SHELLS) {
      $unreadable->() if $depth > 12;
      _judge($inner, [@w[$i .. $#w]], [], $depth + 1, $before, $after);
    }
  }
}

# cd, pushd or popd. An uncertain one leaves every folder the call may have been in as a folder it may still be in.
sub _move {
  my ($s, $name, $to, $uncertain) = @_;
  my $was = $s->{dir};
  my @were = ($was, @{ $s->{maybe} });
  my @now;
  if ($name eq 'popd') { @now = @{ $s->{stack} } ? pop @{ $s->{stack} } : undef }
  elsif (defined $to && $to eq '-') { @now = $s->{old} }
  elsif (!defined $to) { @now = $name eq 'cd' ? $ENV{HOME} : undef }
  else { @now = map { join_dir($_, $to) } ($to =~ m{^[/~]} ? $was : @were) }
  push @{ $s->{stack} }, $was if $name eq 'pushd';
  # A folder that isn't there yet may be made by this call, or the move fails and the call stays.
  $uncertain ||= grep { defined $_ && $_ ne '' && !-d $_ } @now;
  my %seen;
  my @all = grep { !$seen{ $_ // "\0" }++ } (@now, $uncertain ? @were : ());
  $s->{dir}   = shift @all;
  $s->{maybe} = [@all];
  $s->{old}   = $was;
}

# env -C <dir> and sudo -D <dir> run the command in another folder.
sub _wrapper_dir {
  my ($s, $name, @w) = @_;
  my $short = $name eq 'env' ? 'C' : 'D';
  for my $i (0 .. $#w) {
    return join_dir($s->{dir}, $w[$i + 1]) if $w[$i] eq "-$short" || $w[$i] eq '--chdir';
    return join_dir($s->{dir}, $1) if $w[$i] =~ /^(?:-$short|--chdir=)(.+)$/s;
  }
  return $s->{dir};
}

# git_dir <command>: the folder a git command works in, its subcommand, that one's arguments, its -c settings, and the
# other folders it may work in.
sub git_dir {
  my ($c) = @_;
  my @w = @{ $c->{args} };
  my $dir = $c->{dir};
  my (@settings, $moved, $elsewhere);
  while (@w && $w[0] =~ /^-/) {
    my $o = shift @w;
    if ($o eq '-C' || $o =~ /^-C(.+)$/s) {
      my $to = defined $1 && $o ne '-C' ? $1 : shift(@w) // '.';
      $dir   = join_dir($dir, $to);
      $moved = join_dir($moved // '', $to);
    }
    elsif ($o =~ /^(-c|--config-env)$/) { push @settings, shift(@w) // '' }
    elsif ($o =~ /^--(git-dir|work-tree|namespace)(=|$)/) { shift @w unless $o =~ /=/; $elsewhere = 1 }
  }
  # The other folders it may work in: none when -C names one by its full path.
  my @maybe = @{ $c->{maybe} // [] };
  if (defined $moved) { @maybe = $moved =~ m{^[/~]} ? () : map { join_dir($_, $moved) } @maybe }
  ($dir, @maybe) = (undef, $dir, @maybe) if ($elsewhere || $c->{git_env}) && defined $dir; # it may work there still
  return ($dir, shift(@w) // '', \@w, \@settings, \@maybe);
}

# long_option <word> <full name>…: whether the word is one of the options, or a beginning of it that git would take.
sub long_option {
  my ($word, @names) = @_;
  return 0 unless $word =~ /^--([a-z][a-z-]*)/;
  my $long = $1;
  return scalar grep { index($_, $long) == 0 } @names;
}

1;
