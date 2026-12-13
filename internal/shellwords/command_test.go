// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package shellwords

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// shNest wraps a command in n sh -c, each one quoting the one inside.
func shNest(cmd string, n int) string {
	for range n {
		cmd = "sh -c " + strconv.Quote(cmd)
	}
	return cmd
}

// nest wraps a command in n evals, each one quoting the one inside.
func nest(cmd string, n int) string {
	for range n {
		cmd = "eval '" + strings.ReplaceAll(cmd, "'", `'\''`) + "'"
	}
	return cmd
}

// Words keeps the words the shell runs and leaves out the words it only carries (command_words.md): one WordsIn in,
// one WordsOut out, per case.
func TestWords(t *testing.T) {
	for _, c := range []struct {
		name string
		in   WordsIn
		want WordsOut
	}{
		{"plain", WordsIn{Command: "sleep 5"}, WordsOut{Words: "sleep 5"}},
		{"after an operator", WordsIn{Command: "x && sleep 2"}, WordsOut{Words: "x && sleep 2"}},
		{"operators and redirections kept", WordsIn{Command: "a | b; c > f 2>&1"}, WordsOut{Words: "a | b; c > f 2>&1"}},
		{"lines kept", WordsIn{Command: "go test ./x\npwd"}, WordsOut{Words: "go test ./x\npwd"}},
		{"single-quoted text", WordsIn{Command: "echo 'sleep later'"}, WordsOut{Words: "echo  "}},
		{"double-quoted text", WordsIn{Command: "echo \"tail -f\""}, WordsOut{Words: "echo  "}},
		{"glued quoted parts", WordsIn{Command: "echo \"sle\"'ep'"}, WordsOut{Words: "echo  "}},
		{"multi-line message", WordsIn{Command: "git commit -m \"title\n\nthe head of the list\""}, WordsOut{Words: "git commit -m  "}},
		{"escaped quote inside double quotes", WordsIn{Command: "echo \"a \\\"sleep\\\" b\""}, WordsOut{Words: "echo  "}},
		{"quotes inside a word", WordsIn{Command: "s'l'eep 1"}, WordsOut{Words: "sleep 1"}},
		{"escapes", WordsIn{Command: "\\s\\l\\e\\e\\p 1"}, WordsOut{Words: "sleep 1"}},
		{"quoted part with a space", WordsIn{Command: "git commit --message=\"tail call\""}, WordsOut{Words: "git commit --message="}},
		{"quoted part without a space", WordsIn{Command: "x --flag=\"tail\""}, WordsOut{Words: "x --flag=tail"}},
		{"line continuation", WordsIn{Command: "sl\\\neep 1"}, WordsOut{Words: "sleep 1"}},
		{"continued line", WordsIn{Command: "echo a \\\n&& sleep 1"}, WordsOut{Words: "echo a && sleep 1"}},
		{"unterminated single quote", WordsIn{Command: "echo 'x; sleep 1"}, WordsOut{Words: "echo  "}},
		{"unterminated double quote", WordsIn{Command: "echo \"x; sleep 1"}, WordsOut{Words: "echo  "}},
		{"comment", WordsIn{Command: "echo x # sleep"}, WordsOut{Words: "echo x "}},
		{"comment ends at the line", WordsIn{Command: "echo x # sleep\npwd"}, WordsOut{Words: "echo x \npwd"}},
		{"heredoc body dropped, next line kept", WordsIn{Command: "cat > f <<'X'\npkill y\nX\nsleep 1"}, WordsOut{Words: "cat > f <<  \nsleep 1"}},
		{"heredoc with a space after <<", WordsIn{Command: "cat << X\npkill y\nX\nsleep 1"}, WordsOut{Words: "cat << X\nsleep 1"}},
		{"heredoc double-quoted word", WordsIn{Command: "cat <<\"X\"\npkill y\nX\nsleep 1"}, WordsOut{Words: "cat <<  \nsleep 1"}},
		{"heredoc <<- with a tabbed end", WordsIn{Command: "cat <<-X\n\tpkill y\n\tX\nsleep 1"}, WordsOut{Words: "cat <<- X\nsleep 1"}},
		{"two heredocs on one line", WordsIn{Command: "cat <<A <<'B'\npkill a\nA\npkill b\nB\nsleep 1"}, WordsOut{Words: "cat << A <<  \nsleep 1"}},
		{"heredoc that never ends", WordsIn{Command: "cat <<X\npkill y\nsleep 1"}, WordsOut{Words: "cat << X\n"}},
		{"unquoted heredoc body command", WordsIn{Command: "cat <<X\nnote $(sleep 1)\nX"}, WordsOut{Words: "cat << X\n sleep 1 "}},
		{"unquoted heredoc body backquote", WordsIn{Command: "cat <<X\nnote `sleep 1`\nX"}, WordsOut{Words: "cat << X\n sleep 1 "}},
		{"quoted heredoc body command", WordsIn{Command: "cat <<'X'\nnote $(sleep 1)\nX"}, WordsOut{Words: "cat <<  \n"}},
		{"here-string", WordsIn{Command: "cat <<< 'sleep'"}, WordsOut{Words: "cat <<<  "}},
		{"command inside double quotes", WordsIn{Command: "echo \"$(sleep 2)\""}, WordsOut{Words: "echo   sleep 2 "}},
		{"backquote inside double quotes", WordsIn{Command: "echo \"`sleep 2`\""}, WordsOut{Words: "echo   sleep 2 "}},
		{"command beside text inside double quotes", WordsIn{Command: "echo \"note $(sleep 2) more\""}, WordsOut{Words: "echo   sleep 2 "}},
		{"bash -lc", WordsIn{Command: "bash -lc 'go test ./x'"}, WordsOut{Words: "bash -lc  go test ./x "}},
		{"sh -e -c", WordsIn{Command: "sh -e -c \"pkill z\""}, WordsOut{Words: "sh -e -c  pkill z "}},
		{"shell by path", WordsIn{Command: "/bin/bash -c 'sleep 1'"}, WordsOut{Words: "/bin/bash -c  sleep 1 "}},
		{"eval", WordsIn{Command: "eval 'sleep 3'"}, WordsOut{Words: "eval  sleep 3 "}},
		{"eval of several words", WordsIn{Command: "eval 'x' '&&' 'sleep 3'"}, WordsOut{Words: "eval  x && sleep 3   "}},
		{"not a shell", WordsIn{Command: "echo -c 'sleep 1'"}, WordsOut{Words: "echo -c  "}},
		{"a shell running a script", WordsIn{Command: "bash run.sh 'sleep 1'"}, WordsOut{Words: "bash run.sh  "}},
		{"four levels read", WordsIn{Command: nest("sleep 9", 4)}, WordsOut{Words: "eval  eval  eval  eval  sleep 9    "}},
		{"five levels: the fifth is left as text, its raw words kept", WordsIn{Command: nest("sleep 9", 5)}, WordsOut{Words: "eval  eval  eval  eval  eval  sleep 9     "}},
		{"five nested sh -c: the fifth kept as raw text", WordsIn{Command: shNest("sleep 1", 5)}, WordsOut{Words: "sh -c  sh -c  sh -c  sh -c  sh -c  sleep 1     "}},
		{"a case word with no in is a plain word", WordsIn{Command: "echo \"$(echo case; pkill x)\""}, WordsOut{Words: "echo   echo case; pkill x "}},
		{"a $( that closed is not remembered as unclosed", WordsIn{Command: "echo \"$(case x)\" \"$(pkill y)\""}, WordsOut{Words: "echo   case x    pkill y "}},
		{"a pipe at the end of a line feeds the next line", WordsIn{Command: "echo 'sleep 1' |\nbash"}, WordsOut{Words: "echo  sleep 1  |\nbash"}},
		{"arithmetic shift is no heredoc", WordsIn{Command: "echo $((1<<2))\nsleep 1"}, WordsOut{Words: "echo $((1<<2))\nsleep 1"}},
		{"arithmetic command shift is no heredoc", WordsIn{Command: "(( x = 1<<2 ))\nsleep 1"}, WordsOut{Words: "(( x = 1<<2 ))\nsleep 1"}},
		{"ANSI-C quote with an escaped quote", WordsIn{Command: "echo $'it\\'s'; sleep 1"}, WordsOut{Words: "echo  ; sleep 1"}},
		{"ANSI-C quoted command name", WordsIn{Command: "$'sleep' 1"}, WordsOut{Words: "sleep 1"}},
		{"ANSI-C quote inside a word", WordsIn{Command: "sl$'e'ep 1"}, WordsOut{Words: "sleep 1"}},
		{"ANSI-C quoted text", WordsIn{Command: "echo $'a\\tsleep'"}, WordsOut{Words: "echo  "}},
		{"quoted command name", WordsIn{Command: "'sleep' 1"}, WordsOut{Words: "sleep 1"}},
		{"double-quoted command name", WordsIn{Command: "\"pkill\" -f x"}, WordsOut{Words: "pkill -f x"}},
		{"quoted command name after an operator", WordsIn{Command: "x; 'sleep' 1"}, WordsOut{Words: "x; sleep 1"}},
		{"quoted command name after a runner", WordsIn{Command: "timeout 5 'sleep' 1"}, WordsOut{Words: "timeout 5 sleep 1"}},
		{"quoted command name after runners and assignments", WordsIn{Command: "env -i X=1 nice -n 5 'sleep' 1"}, WordsOut{Words: "env -i X=1 nice -n 5 sleep 1"}},
		{"quoted command name after an assignment", WordsIn{Command: "FOO=1 'sleep' 1"}, WordsOut{Words: "FOO=1 sleep 1"}},
		{"quoted command name after then", WordsIn{Command: "if true; then 'sleep' 1; fi"}, WordsOut{Words: "if true; then sleep 1; fi"}},
		{"quoted argument stays text", WordsIn{Command: "grep 'sleep' f"}, WordsOut{Words: "grep   f"}},
		{"eval as an argument", WordsIn{Command: "grep -n eval 'tail' f"}, WordsOut{Words: "grep -n eval   f"}},
		{"shell as an argument", WordsIn{Command: "echo sh -c 'sleep 1'"}, WordsOut{Words: "echo sh -c  "}},
		{"shell after timeout", WordsIn{Command: "timeout 5 bash -c 'sleep 1'"}, WordsOut{Words: "timeout 5 bash -c  sleep 1 "}},
		{"shell after sudo", WordsIn{Command: "sudo bash -c 'pkill x'"}, WordsOut{Words: "sudo bash -c  pkill x "}},
		{"shell after a runner chain", WordsIn{Command: "timeout 180 systemd-run --user --scope -q -- bash -lc 'pkill x'"}, WordsOut{Words: "timeout 180 systemd-run --user --scope -q -- bash -lc  pkill x "}},
		{"shell -o before -c", WordsIn{Command: "bash -o pipefail -c 'sleep 1'"}, WordsOut{Words: "bash -o pipefail -c  sleep 1 "}},
		{"shell -O before -c", WordsIn{Command: "bash -O extglob -c 'sleep 1'"}, WordsOut{Words: "bash -O extglob -c  sleep 1 "}},
		{"shell --norc before -c", WordsIn{Command: "bash --norc -c 'sleep 1'"}, WordsOut{Words: "bash --norc -c  sleep 1 "}},
		{"shell +x before -c", WordsIn{Command: "bash +x -c 'sleep 1'"}, WordsOut{Words: "bash +x -c  sleep 1 "}},
		{"shell fed a heredoc", WordsIn{Command: "bash <<'EOF'\nsleep 1\nEOF"}, WordsOut{Words: "bash <<  \n sleep 1\n "}},
		{"shell with a redirection fed a heredoc", WordsIn{Command: "bash 2>&1 <<'EOF'\nsleep 1\nEOF"}, WordsOut{Words: "bash 2>&1 <<  \n sleep 1\n "}},
		{"shell fed a here-string", WordsIn{Command: "bash <<< 'sleep 1'"}, WordsOut{Words: "bash <<<  sleep 1 "}},
		{"shell running a script fed a heredoc", WordsIn{Command: "bash run.sh <<'EOF'\nsleep 1\nEOF"}, WordsOut{Words: "bash run.sh <<  \n"}},
		{"shell -c fed a heredoc", WordsIn{Command: "bash -c 'true' <<'EOF'\nsleep 1\nEOF"}, WordsOut{Words: "bash -c  true  <<  \n"}},
		{"operator in a quoted part", WordsIn{Command: "git log --grep='a|head'"}, WordsOut{Words: "git log --grep="}},
		{"semicolon in a quoted assignment", WordsIn{Command: "FOO='x;sleep' env"}, WordsOut{Words: "FOO= env"}},
		{"backquote outside quotes", WordsIn{Command: "`sleep 1`"}, WordsOut{Words: " sleep 1 "}},
		{"backquote in an assignment", WordsIn{Command: "x=`pkill y`"}, WordsOut{Words: "x= pkill y "}},
		{"escaped semicolon", WordsIn{Command: "echo a\\;sleep"}, WordsOut{Words: "echo a_sleep"}},
		{"escaped space", WordsIn{Command: "echo a\\ sleep"}, WordsOut{Words: "echo a_sleep"}},
		{"CRLF end line does not end a heredoc", WordsIn{Command: "cat <<X\npkill y\r\nX\r\nsleep 1"}, WordsOut{Words: "cat << X\n"}},
		{"a line continuation keeps command position", WordsIn{Command: "true &&  \\\n  'sleep' 1"}, WordsOut{Words: "true &&    sleep 1"}},
		{"(( with a quote in it is two subshells", WordsIn{Command: "(('sleep' 1) &)"}, WordsOut{Words: "((sleep 1) &)"}},
		{"(( with a quoted text in it is two subshells", WordsIn{Command: "((echo 'x tail y'); true)"}, WordsOut{Words: "((echo  ); true)"}},
		{"$[...] is arithmetic", WordsIn{Command: "$[1<<2]\nsleep 1"}, WordsOut{Words: "$[1<<2]\nsleep 1"}},
		{"an array index is arithmetic", WordsIn{Command: "a[1<<2]=3\nsleep 1"}, WordsOut{Words: "a[1<<2]=3\nsleep 1"}},
		{"a case pattern's ) does not close $(", WordsIn{Command: "echo \"$(case a in a) sleep 1;; esac)\""}, WordsOut{Words: "echo   case a in a) sleep 1;; esac "}},
		{"a heredoc body inside $( is skipped whole", WordsIn{Command: "git commit -m \"$(cat <<'EOF'\nit's\nEOF\n)\"; echo \"$(sleep 1)\""},
			WordsOut{Words: "git commit -m   cat <<  \n ; echo   sleep 1 "}},
		{"a closed nest too deep to read caches nothing", WordsIn{Command: "echo \"$(\"$(\"$(\"$(\"$(\"$(x)\")\")\")\")\")\"; echo \"$(sleep 1)\""},
			WordsOut{Words: "echo       \"$(x)\"     ; echo   sleep 1 "}},
		{"function NAME then a command", WordsIn{Command: "function f { 'sleep' 1; }"}, WordsOut{Words: "function f { sleep 1; }"}},
		{"coproc then a command", WordsIn{Command: "coproc 'sleep' 1"}, WordsOut{Words: "coproc sleep 1"}},
		{"echo piped into a shell", WordsIn{Command: "echo 'sleep 1' | bash"}, WordsOut{Words: "echo  sleep 1  | bash"}},
		{"echo piped into a script", WordsIn{Command: "echo 'sleep 1' | bash run.sh"}, WordsOut{Words: "echo   | bash run.sh"}},
		{"echo piped into another command", WordsIn{Command: "echo 'sleep 1' | cat"}, WordsOut{Words: "echo   | cat"}},
		{"a heredoc piped into a shell", WordsIn{Command: "cat <<EOF | sh\nsleep 1\nEOF"}, WordsOut{Words: "cat << EOF | sh\n sleep 1\n "}},
		{"bash -s reads stdin", WordsIn{Command: "bash -s x <<'EOF'\nsleep 1\nEOF"}, WordsOut{Words: "bash -s x <<  \n sleep 1\n "}},
		{"--rcfile takes a value", WordsIn{Command: "bash --rcfile f -c 'sleep 1'"}, WordsOut{Words: "bash --rcfile f -c  sleep 1 "}},
		{"ANSI-C \\x", WordsIn{Command: "$'\\x73leep' 1"}, WordsOut{Words: "sleep 1"}},
		{"ANSI-C octal", WordsIn{Command: "$'\\163leep' 1"}, WordsOut{Words: "sleep 1"}},
		{"ANSI-C \\u", WordsIn{Command: "$'\\u0073leep' 1"}, WordsOut{Words: "sleep 1"}},
		{"timeout -s takes a value", WordsIn{Command: "timeout -s KILL 5 bash -c 'sleep 1'"}, WordsOut{Words: "timeout -s KILL 5 bash -c  sleep 1 "}},
		{"sudo -u takes a value", WordsIn{Command: "sudo -u x 'sleep' 1"}, WordsOut{Words: "sudo -u x sleep 1"}},
		{"a backslash-newline inside double quotes goes", WordsIn{Command: "\"sl\\\neep\" 1"}, WordsOut{Words: "sleep 1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Words(c.in); got != c.want {
				t.Errorf("Words(%q) = %q, want %q", c.in.Command, got.Words, c.want.Words)
			}
		})
	}
}

// Input that would cost a scan to the end at every $( or backquote returns: each scan is done once. Its output is
// 100 KB of text, not a value worth spelling out, so this case asserts only that Words returns.
func TestWordsLongInputOutputBounded(t *testing.T) {
	one := `x "$(x "$(x "$(x "$(x "$(y)")")")")"`
	if got := Words(WordsIn{Command: one}).Words; got != "x   x   x   x   x   y     " {
		t.Errorf("the nest: four readings, the fifth kept as text: %q", got)
	}
	nested := strings.Repeat(`x "$(x "$(x "$(x "$(x "$(y)")")")")"; `, 2000)
	for _, s := range []string{
		`"` + strings.Repeat("$(", 50000),
		strings.Repeat("$((", 34000),
		strings.Repeat("((", 50000),
		`"` + strings.Repeat("`$(", 34000),
		strings.Repeat(`"$(`, 34000),
		"cat <<X\n" + strings.Repeat("$(", 50000),
		strings.Repeat("`", 100001),
		nested,
	} {
		// each text is read at most 1 + 4 levels deep, each reading adds at most two spaces per substitution: the
		// words of n bytes stay within 2^4 x n (command_words.md, "Cost")
		if got := Words(WordsIn{Command: s}).Words; len(got) > 16*len(s) {
			t.Errorf("%d bytes in gave %d bytes out", len(s), len(got))
		}
	}
}

// Commands gives each simple command the shell runs: its command name as written and its words, redirections out.
func TestCommands(t *testing.T) {
	for _, c := range []struct {
		name string
		in   WordsIn
		want CommandsOut
	}{
		{"a redirection's & splits nothing", WordsIn{Command: "mytool --help 2>&1"}, CommandsOut{Commands: []Command{{Name: "mytool", Words: []string{"mytool", "--help"}}}}},
		{"a redirection to a file is no word", WordsIn{Command: "mytool --help > f"}, CommandsOut{Commands: []Command{{Name: "mytool", Words: []string{"mytool", "--help"}}}}},
		{"a pipe", WordsIn{Command: "cat ./mytool | grep x"},
			CommandsOut{Commands: []Command{{Name: "cat", Words: []string{"cat", "./mytool"}}, {Name: "grep", Words: []string{"grep", "x"}}}}},
		{"a pipe of stdout and stderr", WordsIn{Command: "a |& b"}, CommandsOut{Commands: []Command{{Name: "a", Words: []string{"a"}}, {Name: "b", Words: []string{"b"}}}}},
		{"a pipe at the end of a line", WordsIn{Command: "echo 'sleep 1' |\nbash"},
			CommandsOut{Commands: []Command{{Name: "echo", Words: []string{"echo", "sleep 1"}}, {Name: "bash", Words: []string{"bash"}}, {Name: "sleep", Words: []string{"sleep", "1"}}}}},
		{"assignments and runners are no command name", WordsIn{Command: "X=1 timeout 5 ./mytool run"}, CommandsOut{Commands: []Command{{Name: "./mytool", Words: []string{"./mytool", "run"}}}}},
		{"a command inside bash -c", WordsIn{Command: "bash -c 'mytool x'"},
			CommandsOut{Commands: []Command{{Name: "bash", Words: []string{"bash", "-c", "mytool x"}}, {Name: "mytool", Words: []string{"mytool", "x"}}}}},
		{"a quoted mention is an argument", WordsIn{Command: "echo 'mytool'"}, CommandsOut{Commands: []Command{{Name: "echo", Words: []string{"echo", "mytool"}}}}},
		{"a quoted command name is joined", WordsIn{Command: "'mytool' --help"}, CommandsOut{Commands: []Command{{Name: "mytool", Words: []string{"mytool", "--help"}}}}},
		{"command -v is a lookup, no command", WordsIn{Command: "command -v mytool"}, CommandsOut{}},
		{"command NAME is a runner", WordsIn{Command: "command mytool x"}, CommandsOut{Commands: []Command{{Name: "mytool", Words: []string{"mytool", "x"}}}}},
		{"a function definition is no command, its body's are", WordsIn{Command: "mytool() { x; }"}, CommandsOut{Commands: []Command{{Name: "x", Words: []string{"x"}}}}},
		{"no command", WordsIn{Command: "# just a comment"}, CommandsOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Commands(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}
