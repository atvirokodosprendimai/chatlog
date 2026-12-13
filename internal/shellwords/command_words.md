# Shell words in words (written before the code)

This file says what `Words` and `Commands` give, in plain words. The hook notes' `match command` (internal/hookon,
hookon_words.md, "match command") and the first-use help (internal/hookon/firsttools_words.md) read them.

## Why

A guard note refuses a shell command by its words: `sleep`, `pkill`, a `tail` at the end of a pipe. Matched against the
raw command, it also refuses text that only names those words: `echo 'sleep later'`, a commit message whose body says
"the head of the list", a file written through a heredoc whose body mentions `pkill`. A guard that fires on text that
only names a thing teaches agents to route around it. The note needs the words the shell will run, not the words it
will only carry.

## Words(WordsIn{Command}) -> WordsOut{Words}

A pure function: a string in, a string out, no shell, no environment, no file. What it gives:

1. Words outside quotes are kept as they are, with the spaces, newlines and operators (`;`, `&`, `|`, `(`, `)`, `<`,
   `>`) between them, so a pattern such as `(^|[;&|]\s*)tail\b` reads them as the shell will.
2. A word that is wholly quoted (`'...'`, `"..."`, or several quoted parts glued with nothing unquoted between them,
   `"a"'b'`) is text: it is left out, and one space stands in its place, unless it is in command position.
   Command position is the first word of a simple command: at the start, after `;`, `&`, `|`, `&&`, `||`, `(`, `)`, a
   newline, a backquote or `$(`, and after the keywords `if`, `then`, `elif`, `else`, `while`, `until`, `do`, `{`, `!`,
   `coproc`, and after `function NAME`; assignments (`X=...`, `X[i]=...`) are skipped, and so is a runner (timeout, sudo,
   env, nice, nohup, exec, command, time, setsid, stdbuf, ionice, systemd-run) with the words after it that start with
   `-` or `+`, are a number or duration (`9`, `5s`) or are `--`, and the value word of a runner option that takes one
   (timeout `-s -k`, sudo `-u -g -C -h -p`, nice `-n`, ionice `-c -n`, env `-u -C`, stdbuf `-i -o -e`: `sudo -u x 'sleep'`
   gives `sleep`). A redirection's words (`> f`, `2>&1`, a heredoc's WORD) are never in it. The word in command
   position is the command name: it is kept with every quoted part joined, so `'sleep' 1` and `"pkill" -f x` give
   `sleep 1` and `pkill -f x`.
3. A word that mixes quoted and unquoted parts is joined as the shell joins it, `s'l'eep` is `sleep`, except that a
   quoted part holding whitespace or an operator character (`;`, `&`, `|`, `<`, `>`, `(`, `)`, a backquote) is left
   out (`--message="tail call"` gives `--message=`, `--grep='a|b'` gives `--grep=`): such a part is an argument's text,
   a quoted part without them may be a piece of a command name.
4. Escapes outside quotes: `\x` is the character `x` (`\s\l\e\e\p` is `sleep`), and an escaped operator character or
   whitespace is a byte of the word, never an operator: it shows as `_` (`a\;b` gives `a_b`); a backslash before a
   newline joins the two lines (the backslash and the newline go, inside `"..."` too; between words it is no word and takes no command
   position). Inside `"..."`, `\"`, `\\`, `` \` `` and `\$` are the
   character after the backslash; any other backslash stays.
   An ANSI-C quote `$'...'` is a quoted part whose backslash escapes are read (`\'` is `'`, `\\` is `\`, `\t` a tab,
   `\xHH` and `\NNN` (octal) a byte, `\uHHHH` and `\UHHHHHHHH` a character, any other `\x` is `x`); the `$` goes, so
   `sl$'e'ep` and `$'\x73leep'` are `sleep`. `$"..."` is a double-quoted part.
5. A quote that never closes makes the rest of the input quoted: text. A `$(` or a backquote that never closes is text,
   and so is every later one in the same reading (each is scanned for its end once; only one that never closes is
   remembered so). The end of a `$(` is found by one scan that skips quotes, double quotes with the `$(` in them,
   backquotes, comments and heredoc bodies (whole, at the line end, whatever they hold), and in which a pattern's `)`
   closes nothing between `case ... in` and its `esac` (a `case` word with no `in` after it is a plain word, so
   `echo case; x)` still closes). A `$(` that closed is never remembered as one that did not.
6. A `#` that starts a word outside quotes begins a comment: up to the end of its line is text.
7. A heredoc: `<<WORD`, `<<-WORD`, `<<'WORD'`, `<<"WORD"` (spaces allowed after `<<` or `<<-`; `<<<` is a here-string,
   not a heredoc) outside quotes. The line that holds it stays (the redirection's words are words); the lines after
   that line, up to and including the first line equal to WORD (for `<<-`, after leading tabs are dropped), are its body:
   text, left out. Two heredocs on one line take their bodies in order. A body that never ends is text to the end. The
   lines after the end line are commands again. A line ends at a newline only: a carriage return is a character of the
   line, as in the shell, so with `<<X` an end line `X` followed by a carriage return does not end the body.
   Arithmetic, `$((...))`, `$[...]`, an array index `name[...]=` and `((...))`, is kept as it is: a `<<` in it is a
   shift, not a heredoc. `((` is arithmetic only when its `))` exists and what lies between holds no quote, `;`, `&` or
   `|`; else it is two subshells, `( (`.
8. Commands inside text still run, so they are words:
   - `$(...)` and `` `...` `` inside `"..."` or in the body of a heredoc whose WORD is unquoted, and `` `...` `` outside
     quotes: the inner command's words (Words of it) stand in the place of the quoted word, the backquote or the
     body, between spaces (`` x=`pkill y` `` gives `x=` and ` pkill y `); a `$(...)` outside quotes is kept as it is;
   - the argument of a shell's `-c` (a command name whose base name is sh, bash, zsh, dash, ksh or ash, then its
     option words, each starting with `-` or `+`, up to a `-` word of letters holding `c`, as `-c`, `-lc`, `-ec`;
     `-o`, `+o`, `-O`, `+O`, `--rcfile`, `--init-file` take the next word as their value, and a `--word` such as
     `--norc` never holds the `c`): the next word's value, quoted or not, is a command: its command words stand in its
     place. The first word that is no option is a script: nothing after it is read, unless `-s` came before it (the
     script is then stdin, the words its arguments). A shell that is only an argument (`echo sh -c '...'`) is not read;
   - the words after an `eval` command name: their values joined by a space are a command, read the same way
     (`grep -n eval 'x'` reads nothing);
   - what a shell command name with no `-c` and no script is fed: the body of each heredoc of its simple command,
     whatever its WORD's quoting, and the word of each here-string (`bash <<'EOF'` with a body `sleep 1`, `bash <<<
     'sleep 1'`) are commands: their command words stand in their place; so are, when a single `|` (at the end of a
     line too: it feeds the next line's command) pipes a command into
     it, that command's heredoc bodies and here-strings (`cat <<EOF | sh`) and, for an `echo` or `printf`, its
     arguments after its options, joined by a space (`echo 'sleep 1' | bash`). `bash run.sh <<'EOF'`, `bash -c '...'
     <<'EOF'` and `echo '...' | cat` leave the text, as `cat <<'EOF'` does.
   One reading goes at most 4 levels deep; a deeper one is left as text: its raw text stays in the words where the
   reading would have stood (a `-c` argument's or `eval`'s value, a `$(...)`'s inside as written), so a pattern can
   still find a word in it.
9. Nothing else is expanded: a variable (`$x`), an alias, a function, a script a command runs, the command of `ssh HOST
   '...'`, `xargs`, `find -exec` and the like are what they are in the text. A guard sees the command line, not what it
   becomes.

## Commands(WordsIn{Command}) -> CommandsOut{Commands}

The same reading as Words, one implementation: each simple command it keeps a command name for (item 2), in the order
it reads them, the ones inside `-c`, `eval`, `$(...)`, backquotes and heredocs fed to a shell included, as
`Command{Name, Words}`: the command name as written with its quoted parts joined (`./mytool`, `'mytool'` gives
`mytool`), and the simple command's words from the name on, as values, with the redirections and their targets left
out (`mytool --help 2>&1` and `mytool --help > f` give `mytool --help`). Quoted text and heredoc bodies are no
commands; an argument is never a command name. `command -v NAME` and `command -V NAME` look NAME up without running it:
no command; `command NAME ...` is a runner, NAME the command name. A function definition `NAME() {` or `NAME () {` is
no command of NAME (its body's commands are). The first-use help (firsttools_words.md) reads its uses from it.

## PROMISE

- Every text that items 2, 3, 5, 6 and 7 leave out is not in the words: a pattern over the words cannot fire on it.
- A word the shell would run as a command, written plainly or split by quotes and escapes (items 3, 4) or carried in a
  `-c` argument, `eval`, `$(...)` or a backquote (item 8), is in the words.

## DEFERRED, on purpose

- Expansions (item 9): `x=sleep; $x 5` passes a `\bsleep\b` note. A guard catches the habit at the action, not an agent
  that hides from it; that is the guard's own rule ("never encode or split words to get past it").
- A quoted part with whitespace in a mixed word is left out even when it is a command name with a space in it (no real
  command is).
- ssh's remote command is text: a guard note that should read it matches it with `match input`.
- Other commands that take a command as text are not read: `su -c`, `watch`, `ssh`, `xargs`, `find -exec`, `parallel`.
  Neither is a command after a wrapper that is not a runner (`tool run -- bash -c '...'`): only the runners of item 2
  lead to a command name.
- A case arm's pattern (`a|'x')`) is read as command position after its `|` or `)`: a quoted pattern word there is kept
  (a false positive: a guard may fire on a pattern, never miss a command).
- A quoted `'if'` or `'X=1'` in command position is taken as the keyword or the assignment it reads as: that only
  moves command position on to the next word, so it widens what is read, never narrows it.

## Cost

Each text is read at most 1 + 4 levels deep (item 8), and each reading scans its text a bounded number of times: the
end of each `$(` and backquote is scanned for once, and one that never closes is remembered. So the words of n bytes
cost about 2^4 x n, and their length stays within 16 x n (a test asserts it on long and nested inputs).
