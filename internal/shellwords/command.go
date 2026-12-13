// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package shellwords reads a shell command line as the shell will run it (command_words.md): the words it runs, with
// the words it only carries left out, and its simple commands with their command names. It knows no hook.
package shellwords

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// maxDepth is how many readings inside a reading Words goes (a -c argument, eval, $(...), a backquote); a
// deeper one is left as text.
const maxDepth = 4

// shells are the base names whose -c argument is a command.
var shells = []string{"sh", "bash", "zsh", "dash", "ksh", "ash"}

// WordsIn is a shell command, as a Bash call carries it.
type WordsIn struct {
	Command string
}

// WordsOut is the command's words: what the shell will run, with the words it only carries left out.
type WordsOut struct {
	Words string
}

// Words is the words of a shell command the shell will run, with the words it only carries left out
// (command_words.md): a pure function, no shell, no environment, no file.
func Words(in WordsIn) WordsOut {
	return WordsOut{Words: commandWords(in.Command, 0, nil)}
}

// token is one piece of a command line: a word (its output and its shell value) or what lies between words.
type token struct {
	word  bool
	out   string // what Words gives for it
	val   string // a word: its value with the quotes taken off and the escapes read
	cmd   string // a word: what it gives as a command name, every quoted part joined
	brk   bool   // between words: it ends a simple command (; & | ( ) a newline)
	redir bool   // a word: a redirection's target, its fd number, or a heredoc's end word
	here  bool   // a word: a here-string's (<<< WORD)
	body  int    // a heredoc's end word: the index of its body's token, 0 while none
	raw   string // a heredoc body's token: the body's text
}

// heredoc is a heredoc whose body has not started yet: its end word, and the index of that word's token.
type heredoc struct {
	end          string
	tabs, quoted bool
	tok          int
}

// commandWords is one reading of s at depth: its words; each simple command it finds goes to cmds when cmds is not nil.
func commandWords(s string, depth int, cmds *[]Command) string {
	if depth > maxDepth {
		return s // a reading deeper than maxDepth is left as text: its raw words stay in place
	}
	toks := (&lexer{s: s, depth: depth, cmds: cmds}).lex()
	expand(toks, depth, cmds)
	var b strings.Builder
	for _, t := range toks {
		b.WriteString(t.out)
	}
	return b.String()
}

// operators are the bytes besides blanks that end a word outside quotes; blanks are space, tab and newline.
const (
	operators = ";&|()<>"
	blanks    = " \t\n"
)

// isOp says whether a byte ends a word outside quotes: a blank or an operator.
func isOp(c byte) bool { return strings.IndexByte(blanks+operators, c) >= 0 }

// isBoundary says whether a byte before or after a word leaves it standing alone as a keyword or a comment's start:
// isOp without < and >, on purpose, since a redirection's target (`>#f`, `<case`) is a file name, never a keyword.
func isBoundary(c byte) bool { return isOp(c) && c != '<' && c != '>' }

// lexer reads one command line at one depth. A $( or a backquote that never closes is remembered: the ones after it
// in the same reading are text, without a second scan to the end.
type lexer struct {
	s               string
	depth           int
	noParen, noBack bool
	cmds            *[]Command // where the simple commands found go, nil: nowhere
}

// paren is the index of the ) that closes a ( whose inside starts at i, -1 when none does.
func (l *lexer) paren(i int) int {
	if l.noParen {
		return -1
	}
	end := closeParen(l.s, i)
	l.noParen = end < 0
	return end
}

// back is the index of the backquote that closes one whose inside starts at i, -1 when none does.
func (l *lexer) back(i int) int {
	if l.noBack {
		return -1
	}
	end := closeBackquote(l.s, i)
	l.noBack = end < 0
	return end
}

// lex cuts a command line into tokens: a quoted text left out, a comment and a heredoc body left out, the commands
// inside double quotes and inside an unquoted heredoc body read in their place.
func (l *lexer) lex() []token {
	s := l.s
	var toks []token
	var pending []heredoc
	target := false // the next word is a redirection's target
	sep := func(out string) { toks = append(toks, token{out: out}) }
	brk := func(out string) {
		toks = append(toks, token{out: out, brk: true})
		target = false
	}
	redirect := func(op string) {
		if n := len(toks); n > 0 && toks[n-1].word && toks[n-1].val != "" && strings.Trim(toks[n-1].val, "0123456789") == "" {
			toks[n-1].redir = true // the fd number glued to it: 2>&1
		}
		sep(op)
		target = true
	}
	here := false // the next word is a here-string's
	word := func(i int) int {
		w, n := l.lexWord(i)
		w.redir, w.here, target, here = target, here, false, false
		toks = append(toks, w.token)
		return n
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\n':
			brk("\n")
			i++
			for _, h := range pending {
				var body, out string
				body, i = heredocBody(s, i, h)
				if !h.quoted {
					out = l.substitutions(body)
				}
				toks[h.tok].body = len(toks)
				toks = append(toks, token{out: out, raw: body})
			}
			pending = nil
		case strings.HasPrefix(s[i:], "(("):
			end := l.paren(i + 1)
			if end < 0 || s[end-1] != ')' || strings.ContainsAny(s[i+2:end-1], "'\"`;&|") {
				brk("(") // no )) to match, or a quote or an operator inside: two subshells, not arithmetic
				i++
				continue
			}
			sep(s[i : end+1]) // arithmetic: a << in it is a shift, kept as it is
			i = end + 1
		case c == ' ' || c == '\t':
			sep(s[i : i+1])
			i++
		case strings.HasPrefix(s[i:], "&>>"), strings.HasPrefix(s[i:], ">>"), strings.HasPrefix(s[i:], ">&"),
			strings.HasPrefix(s[i:], ">|"), strings.HasPrefix(s[i:], "<&"), strings.HasPrefix(s[i:], "<>"):
			op := s[i : i+2]
			if c == '&' {
				op = "&>>"
			}
			redirect(op)
			i += len(op)
		case strings.HasPrefix(s[i:], "&>"):
			redirect("&>")
			i += 2
		case strings.IndexByte(";&|()", c) >= 0:
			brk(s[i : i+1])
			i++
		case c == '>':
			redirect(">")
			i++
		case strings.HasPrefix(s[i:], "<<<"):
			redirect("<<<")
			here = true
			i += 3
		case strings.HasPrefix(s[i:], "<<"):
			i += 2
			op := "<<"
			if i < len(s) && s[i] == '-' {
				op, i = "<<-", i+1
			}
			for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
				i++
			}
			redirect(op + " ")
			if i >= len(s) || isOp(s[i]) {
				continue
			}
			w, n := l.lexWord(i)
			i = n
			if w.quoted {
				w.out = " "
			}
			w.redir, target = true, false
			toks = append(toks, w.token)
			pending = append(pending, heredoc{end: w.val, tabs: op == "<<-", quoted: w.quoted, tok: len(toks) - 1})
		case c == '<':
			redirect("<")
			i++
		case strings.HasPrefix(s[i:], "\\\n"):
			i += 2 // a line continuation between words: no word, so it takes no command position
		case c == '#':
			for i < len(s) && s[i] != '\n' {
				i++ // a comment: text to the end of its line
			}
		default:
			i = word(i)
		}
	}
	return toks
}

// heredocBody is the body of a heredoc that starts at i, without its end line, and where the lines after the end
// line start; a body that never ends runs to the end. A line ends at a newline only: a carriage return is a
// character of the line, as in the shell.
func heredocBody(s string, i int, h heredoc) (string, int) {
	start := i
	for i < len(s) {
		j := strings.IndexByte(s[i:], '\n')
		next := len(s)
		if j >= 0 {
			next = i + j + 1
		}
		line := strings.TrimSuffix(s[i:next], "\n")
		if h.tabs {
			line = strings.TrimLeft(line, "\t")
		}
		if line == h.end {
			return s[start:i], next
		}
		i = next
	}
	return s[start:], len(s)
}

// substitutions is the words of every $(...) and backquote in a heredoc body, each between spaces; arithmetic,
// $((...)), is skipped.
func (l *lexer) substitutions(body string) string {
	b := &lexer{s: body, depth: l.depth, cmds: l.cmds}
	var out strings.Builder
	for i := 0; i < len(body); i++ {
		switch {
		case body[i] == '\\':
			i++
		case strings.HasPrefix(body[i:], "$(("):
			if end := b.paren(i + 2); end >= 0 {
				i = end
			}
		case strings.HasPrefix(body[i:], "$("):
			if end := b.paren(i + 2); end >= 0 {
				out.WriteString(sub(body[i+2:end], l.depth, l.cmds))
				i = end
			}
		case body[i] == '`':
			if end := b.back(i + 1); end >= 0 {
				out.WriteString(sub(body[i+1:end], l.depth, l.cmds))
				i = end
			}
		}
	}
	return out.String()
}

// sub is an inner command's words between spaces, nothing when the reading would go too deep.
func sub(inner string, depth int, cmds *[]Command) string {
	return " " + commandWords(inner, depth+1, cmds) + " "
}

// closeParen is the index of the ) that closes a ( whose inside starts at i, -1 when none does. It scans once, with a
// stack instead of recursion, so no nest is too deep for it: quotes, $( inside double quotes, backquotes and comments
// are skipped; a case's pattern ) does not close (case ... esac); a heredoc's body is skipped whole at the line end.
func closeParen(s string, i int) int {
	type frame struct {
		dq          bool // inside "..."
		open, cases int  // parens open; cases open (case ... esac), whose ) close a pattern
	}
	stack := []frame{{open: 1}}
	var pending []heredoc
	for ; i < len(s); i++ {
		top := &stack[len(stack)-1]
		c := s[i]
		if top.dq {
			switch {
			case c == '\\':
				i++
			case c == '"':
				stack = stack[:len(stack)-1]
			case strings.HasPrefix(s[i:], "$("):
				stack = append(stack, frame{open: 1})
				i++
			case c == '`':
				j := closeBackquote(s, i+1)
				if j < 0 {
					return -1
				}
				i = j
			}
			continue
		}
		switch {
		case c == '\\':
			i++
		case c == '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return -1
			}
			i += j + 1
		case c == '"':
			stack = append(stack, frame{dq: true})
		case c == '`':
			j := closeBackquote(s, i+1)
			if j < 0 {
				return -1
			}
			i = j
		case c == '#' && wordStart(s, i):
			for i+1 < len(s) && s[i+1] != '\n' {
				i++ // a comment: to the end of its line
			}
		case strings.HasPrefix(s[i:], "<<<"):
			i += 2
		case strings.HasPrefix(s[i:], "<<"):
			h, n := heredocWord(s, i+2)
			if h.end != "" {
				pending = append(pending, h)
			}
			i = n - 1
		case c == '\n' && len(pending) > 0:
			next := i + 1
			for _, h := range pending {
				_, next = heredocBody(s, next, h)
			}
			pending, i = nil, next-1
		case keyword(s, i, "case") && caseIn(s, i+4):
			top.cases++
			i += 3
		case top.cases > 0 && keyword(s, i, "esac"):
			top.cases--
			i += 3
		case top.cases > 0 && (c == '(' || c == ')'):
			// a case pattern's parens
		case c == '(':
			top.open++
		case c == ')':
			if top.open--; top.open == 0 {
				if len(stack) == 1 {
					return i
				}
				stack = stack[:len(stack)-1]
			}
		}
	}
	return -1
}

// caseIn says whether the case word that ends just before i opens a case: its word, then the word in, before any
// separator. A case word with no in after it is a plain word.
func caseIn(s string, i int) bool {
	for ; i < len(s) && strings.IndexByte(";&|()\n", s[i]) < 0; i++ {
		if keyword(s, i, "in") {
			return true
		}
	}
	return false
}

// wordStart says whether s[i] starts a word: at the start, or after whitespace or an operator.
func wordStart(s string, i int) bool {
	return i == 0 || isBoundary(s[i-1])
}

// keyword says whether s[i:] is the word w standing alone: a word start before it, and after it the end, whitespace
// or an operator.
func keyword(s string, i int, w string) bool {
	if !strings.HasPrefix(s[i:], w) || !wordStart(s, i) {
		return false
	}
	j := i + len(w)
	return j == len(s) || isBoundary(s[j])
}

// heredocWord reads the end word of a heredoc whose << ends just before i: an optional -, blanks, then the word with
// its quotes and backslashes taken off; it gives the heredoc (end "" when there is no word) and where the word ends.
func heredocWord(s string, i int) (heredoc, int) {
	var h heredoc
	if i < len(s) && s[i] == '-' {
		h.tabs, i = true, i+1
	}
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	var b strings.Builder
	for ; i < len(s) && !isOp(s[i]); i++ {
		switch s[i] {
		case '\'', '"', '\\':
			h.quoted = true
		default:
			b.WriteByte(s[i])
		}
	}
	h.end = b.String()
	return h, i
}

// closeBackquote is the index of the backquote that closes one whose inside starts at i, -1 when none does.
func closeBackquote(s string, i int) int {
	for ; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '`':
			return i
		}
	}
	return -1
}

// lexed is a word with whether any part of it was quoted (a heredoc's end word is then quoted).
type lexed struct {
	token
	quoted bool
}

// lexWord reads one word from i: the parts outside quotes as they are, a quoted part joined when it holds no
// whitespace, a wholly quoted word one space, the commands inside double quotes in their place.
func (l *lexer) lexWord(i int) (lexed, int) {
	s := l.s
	var out, val, cmd strings.Builder
	var subs strings.Builder // the commands found inside quoted parts, each between spaces
	plain, quoted := false, false
	both := func(o string) {
		out.WriteString(o)
		cmd.WriteString(o)
	}
	quotedPart := func(lit, withSubs, onlySubs string) {
		quoted = true
		val.WriteString(lit)
		subs.WriteString(onlySubs)
		cmd.WriteString(withSubs)
		if strings.ContainsFunc(lit, unicode.IsSpace) || strings.ContainsAny(lit, opChars) {
			out.WriteString(onlySubs)
		} else {
			out.WriteString(withSubs)
		}
	}
	for i < len(s) && !isOp(s[i]) {
		switch c := s[i]; c {
		case '\\':
			quoted = true
			switch {
			case i+1 >= len(s):
				both(`\`)
				val.WriteByte('\\')
				plain = true
				i++
			case s[i+1] == '\n':
				i += 2 // a line continuation
			default:
				both(string(shown(s[i+1])))
				val.WriteByte(s[i+1])
				plain = true
				i += 2
			}
		case '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			end := len(s)
			if j >= 0 {
				end = i + 1 + j
			}
			quotedPart(s[i+1:end], s[i+1:end], "")
			i = end + 1
		case '"':
			lit, withSubs, onlySubs, n := l.lexDouble(i + 1)
			quotedPart(lit, withSubs, onlySubs)
			i = n
		case '`':
			end := l.back(i + 1)
			if end < 0 {
				quoted, i = true, len(s) // a backquote that never closes: the rest is text
				continue
			}
			words := sub(s[i+1:end], l.depth, l.cmds) // a command substitution outside quotes: its words in its place
			both(words)
			subs.WriteString(words)
			val.WriteString(s[i : end+1])
			i = end + 1
		case '$':
			end := -1
			switch {
			case strings.HasPrefix(s[i:], "$(("):
				end = l.paren(i + 2)
			case strings.HasPrefix(s[i:], "$["):
				end = closeBracket(s, i+2)
			}
			switch {
			case end >= 0: // arithmetic: kept as it is, a << in it a shift
				both(s[i : end+1])
				val.WriteString(s[i : end+1])
				plain = true
				i = end + 1
			case i+1 < len(s) && s[i+1] == '\'':
				lit, n := lexANSI(s, i+2)
				quotedPart(lit, lit, "")
				i = n
			case i+1 < len(s) && s[i+1] == '"':
				i++ // $"..." is a double-quoted part: the $ goes
			default:
				both("$")
				val.WriteByte(c)
				plain = true
				i++
			}
		default:
			if c == '[' && plain && !quoted && varRX.MatchString(val.String()) {
				if end := closeBracket(s, i+1); end >= 0 && (strings.HasPrefix(s[end+1:], "=") || strings.HasPrefix(s[end+1:], "+=")) {
					both(s[i : end+1]) // an array index, name[...]=: arithmetic, a << in it a shift
					val.WriteString(s[i : end+1])
					i = end + 1
					continue
				}
			}
			both(string(c))
			val.WriteByte(c)
			plain = true
			i++
		}
	}
	w := lexed{token: token{word: true, out: out.String(), val: val.String(), cmd: cmd.String()}, quoted: quoted}
	if !plain {
		w.out = " " + subs.String()
	}
	return w, min(i, len(s))
}

// opChars are the operator characters a quoted part of a mixed word may not bring into the words: the operators and a
// backquote.
const opChars = operators + "`"

// shown is how an escaped byte shows in the words: an operator character or a blank as '_', a byte of the word that
// cannot read as an operator; any other byte as itself.
func shown(c byte) byte {
	if isOp(c) || c == '`' {
		return '_'
	}
	return c
}

// lexDouble reads a double-quoted part whose inside starts at i: its value, its value with each command inside it
// replaced by the command's words between spaces, those words alone, and where the part ends. One that never closes
// runs to the end. Arithmetic, $((...)), is text.
func (l *lexer) lexDouble(i int) (lit, withSubs, onlySubs string, next int) {
	s := l.s
	var lb, w, o strings.Builder
	for i < len(s) {
		c := s[i]
		end := -1
		switch {
		case strings.HasPrefix(s[i:], "$("):
			end = l.paren(i + 2)
		case c == '`':
			end = l.back(i + 1)
		}
		switch {
		case c == '"':
			return lb.String(), w.String(), o.String(), i + 1
		case c == '\\' && i+1 < len(s) && s[i+1] == '\n':
			i += 2 // a line continuation inside double quotes: both go
		case c == '\\' && i+1 < len(s) && strings.IndexByte("\"\\`$", s[i+1]) >= 0:
			lb.WriteByte(s[i+1])
			w.WriteByte(s[i+1])
			i += 2
		case end >= 0 && strings.HasPrefix(s[i:], "$(("):
			lb.WriteString(s[i : end+1])
			w.WriteString(s[i : end+1])
			i = end + 1
		case end >= 0:
			from := i + 2
			if c == '`' {
				from = i + 1
			}
			words := sub(s[from:end], l.depth, l.cmds)
			lb.WriteString(s[i : end+1])
			w.WriteString(words)
			o.WriteString(words)
			i = end + 1
		default:
			lb.WriteByte(c)
			w.WriteByte(c)
			i++
		}
	}
	return lb.String(), w.String(), o.String(), len(s)
}

// runners are the commands that run the command after their own options: the word after them is in command position.
var runners = []string{"timeout", "sudo", "env", "nice", "nohup", "exec", "command", "time", "setsid", "stdbuf", "ionice", "systemd-run"}

// keywords are the reserved words after which a command starts.
var keywords = []string{"if", "then", "elif", "else", "while", "until", "do", "{", "!", "coproc"}

// closers are the reserved words that end a compound command: no command name. "}" is reached: after `x;` in
// `f() { x; }` it stands in command position and would else be named a command.
var closers = []string{"}", "fi", "done", "esac"}

// runnerValues are the runner options that take the next word as their value: the value is no command name.
var runnerValues = map[string][]string{
	"timeout": {"-s", "-k"}, "sudo": {"-u", "-g", "-C", "-h", "-p"}, "nice": {"-n"},
	"ionice": {"-c", "-n"}, "env": {"-u", "-C"}, "stdbuf": {"-i", "-o", "-e"},
}

var (
	assignRX = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\[[^]]*\])?\+?=`) // X=... or X[i]=..., before the command name
	varRX    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)                // a variable's name
	countRX  = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?[smhd]?$`)              // a runner's number or duration: 9, 5s
)

// nextArg is the index of the next word after i in the same simple command that is not a redirection's, -1 when none.
func nextArg(toks []token, i int) int {
	for j := i + 1; j < len(toks); j++ {
		switch {
		case toks[j].brk:
			return -1
		case toks[j].word && !toks[j].redir:
			return j
		}
	}
	return -1
}

// expand finds each simple command's command name (its first word, after assignments, keywords, `function NAME` and
// runners with their options and option values) and keeps it whole, quotes or not; when it is a shell or eval, it
// reads the command they carry.
func expand(toks []token, depth int, cmds *[]Command) {
	start, runner, skip, lookup := true, "", false, false  // lookup: command -v or -V names the next word, runs nothing
	cur, prev := piped{cmd: -1}, piped{start: -1, cmd: -1} // this simple command and the one before it
	bars, other := 0, false                                // the separators since the last word: how many |, and whether any other
	for i := 0; i < len(toks); i++ {
		t := &toks[i]
		if t.word && (bars > 0 || other) { // the first word after a separator starts a simple command
			prev, cur = cur, piped{start: i, cmd: -1}
			cur.pipe, prev.end = bars == 1 && !other, i
			bars, other = 0, false
		}
		switch {
		case t.brk:
			switch {
			case t.out == "|":
				bars++
			case t.out == "\n" && bars > 0 && !other:
				// a pipe at the end of a line feeds the next line's command
			case t.out != " ":
				other = true
			}
			start, runner, skip, lookup = true, "", false, false
			continue
		case !t.word || t.redir || !start:
			continue
		case skip:
			skip = false // a runner option's value, or a function's name
			continue
		}
		v := t.val
		switch {
		case runner == "" && v == "function":
			skip = true
			continue
		case runner == "" && slices.Contains(keywords, v), assignRX.MatchString(v):
			continue
		case runner == "" && slices.Contains(closers, v):
			continue
		case runner != "" && slices.Contains(runnerValues[runner], v):
			skip = true
			continue
		case runner == "command" && strings.HasPrefix(v, "-") && strings.ContainsAny(v[1:], "vV"):
			lookup = true
			continue
		case runner != "" && (v == "--" || strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+") || countRX.MatchString(v)):
			continue
		case slices.Contains(runners, path.Base(v)):
			runner = path.Base(v)
			continue
		}
		start, runner = false, ""
		if lookup || funcDef(toks, i) {
			continue // command -v NAME looks NAME up; NAME() { defines it: neither runs it
		}
		t.out = t.cmd
		cur.cmd = i
		collect(toks, i, cmds)
		switch {
		case slices.Contains(shells, path.Base(v)):
			from := piped{start: -1}
			if cur.pipe {
				from = prev
			}
			i = shell(toks, i, depth, from, cmds)
		case v == "eval":
			i = eval(toks, i, depth, cmds)
		}
	}
}

// funcDef says whether the word at i begins a function definition: NAME() or NAME (), blanks allowed.
func funcDef(toks []token, i int) bool {
	next := func(j int) int {
		for j++; j < len(toks) && !toks[j].word && !toks[j].brk && strings.TrimSpace(toks[j].out) == ""; j++ {
		}
		return j
	}
	j := next(i)
	if j >= len(toks) || !toks[j].brk || toks[j].out != "(" {
		return false
	}
	j = next(j)
	return j < len(toks) && toks[j].brk && toks[j].out == ")"
}

// piped is a simple command: where its tokens start and end, its command name's index (-1 none), and whether a single
// | comes before it.
type piped struct {
	start, end, cmd int
	pipe            bool
}

// feeders are the commands whose arguments, piped into a shell, are commands.
var feeders = []string{"echo", "printf"}

// shell reads the command a shell at i carries in its -c argument; it gives the index of the last word it read. Its
// options come first: a word starting with - or + is one (-o, +o, -O, +O, --rcfile and --init-file take the next word
// as their value), a --word is never the one holding c; the first other word is a script, and what it runs is not
// read, unless -s came before it (the script is stdin). A shell with no -c and no script reads what it is fed: its own
// heredocs and here-strings, and what the command piped into it gives (from; start -1: none).
func shell(toks []token, i, depth int, from piped, cmds *[]Command) int {
	stdin := false
args:
	for j := nextArg(toks, i); j >= 0; j = nextArg(toks, j) {
		v := toks[j].val
		switch {
		case v == "-o" || v == "+o" || v == "-O" || v == "+O" || v == "--rcfile" || v == "--init-file":
			if k := nextArg(toks, j); k >= 0 {
				j = k // the option's value
			}
		case strings.HasPrefix(v, "--"):
		case shortOption(v) && strings.ContainsRune(v, 'c'):
			k := nextArg(toks, j)
			if k < 0 {
				return j
			}
			toks[k].out = " " + commandWords(toks[k].val, depth+1, cmds) + " "
			return k
		case shortOption(v) && strings.ContainsRune(v, 's'):
			stdin = true
		case strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+"):
		case stdin:
			break args // the words after -s are the script's arguments
		default:
			return i
		}
	}
	fed(toks, i+1, len(toks), depth, cmds)
	if from.start >= 0 {
		fed(toks, from.start, from.end, depth, cmds)
		if from.cmd >= 0 && slices.Contains(feeders, path.Base(toks[from.cmd].val)) {
			feed(toks, from.cmd, depth, cmds)
		}
	}
	return i
}

// fed reads the heredoc bodies and here-strings of the simple command whose tokens run from k up to end (or its first
// separator), whatever their quoting, as commands in their place.
func fed(toks []token, k, end, depth int, cmds *[]Command) {
	for ; k < end && k < len(toks) && !toks[k].brk; k++ {
		if b := toks[k].body; b > 0 {
			toks[b].out = " " + commandWords(toks[b].raw, depth+1, cmds) + " "
		}
		if toks[k].here {
			toks[k].out = " " + commandWords(toks[k].val, depth+1, cmds) + " "
		}
	}
}

// feed reads the arguments of an echo or printf at i that is piped into a shell (its leading options left out), their
// values joined by a space, as one command in their place.
func feed(toks []token, i, depth int, cmds *[]Command) {
	var args []int
	var vals []string
	for j := nextArg(toks, i); j >= 0; j = nextArg(toks, j) {
		if len(args) == 0 && strings.HasPrefix(toks[j].val, "-") {
			continue
		}
		args, vals = append(args, j), append(vals, toks[j].val)
	}
	if len(args) == 0 {
		return
	}
	for _, j := range args {
		toks[j].out = ""
	}
	toks[args[0]].out = " " + commandWords(strings.Join(vals, " "), depth+1, cmds) + " "
}

// eval reads the words after an eval at i, their values joined by a space, as one command in their place.
func eval(toks []token, i, depth int, cmds *[]Command) int {
	var args []int
	var vals []string
	for j := nextArg(toks, i); j >= 0; j = nextArg(toks, j) {
		args, vals = append(args, j), append(vals, toks[j].val)
	}
	if len(args) == 0 {
		return i
	}
	for _, j := range args {
		toks[j].out = ""
	}
	toks[args[0]].out = " " + commandWords(strings.Join(vals, " "), depth+1, cmds) + " "
	return args[len(args)-1]
}

// shortOption says whether a word is a shell's short option word: a dash, then letters only.
func shortOption(w string) bool {
	if len(w) < 2 || w[0] != '-' {
		return false
	}
	for _, c := range w[1:] {
		if !unicode.IsLetter(c) {
			return false
		}
	}
	return true
}

// lexANSI reads an ANSI-C quoted part whose inside starts at i: its value, its backslash escapes read, and where the
// part ends. One that never closes runs to the end.
func lexANSI(s string, i int) (string, int) {
	var b strings.Builder
	for i < len(s) {
		switch c := s[i]; {
		case c == '\'':
			return b.String(), i + 1
		case c == '\\' && i+1 < len(s):
			n, r, byteValue, ok := ansiCode(s[i+1:])
			switch {
			case !ok:
				b.WriteByte(ansiEscape(s[i+1]))
				i += 2
			case byteValue:
				b.WriteByte(byte(r))
				i += 1 + n
			default:
				b.WriteRune(r)
				i += 1 + n
			}
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String(), len(s)
}

// ansiCode reads a numeric ANSI-C escape at the start of s (after its backslash): \xHH (1-2 hex digits, a byte),
// \NNN (1-3 octal digits, a byte), \uHHHH (1-4 hex digits) and \UHHHHHHHH (1-8 hex digits, a rune). It gives how many
// bytes the escape took, its value, whether that is a byte, and false for any other escape.
func ansiCode(s string) (n int, r rune, byteValue, ok bool) {
	digits := func(from, most, base int) (int, rune) {
		v, k := 0, from
		for ; k < len(s) && k-from < most; k++ {
			d := digitValue(s[k])
			if d >= base {
				break
			}
			v = v*base + d
		}
		return k, rune(v)
	}
	switch c := s[0]; {
	case c == 'x':
		n, r = digits(1, 2, 16)
		return n, r, true, n > 1
	case c >= '0' && c <= '7':
		n, r = digits(0, 3, 8)
		return n, r & 0xff, true, true
	case c == 'u':
		n, r = digits(1, 4, 16)
		return n, r, false, n > 1
	case c == 'U':
		n, r = digits(1, 8, 16)
		return n, r, false, n > 1
	}
	return 0, 0, false, false
}

// digitValue is a hex digit's value, 99 for a byte that is none.
func digitValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return 99
}

// ansiEscape is the byte an ANSI-C escape \c stands for: the control characters by their letters, any other the
// character itself (\' is ', \\ is \).
func ansiEscape(c byte) byte {
	switch c {
	case 'n':
		return '\n'
	case 't':
		return '\t'
	case 'r':
		return '\r'
	case 'v':
		return '\v'
	case 'f':
		return '\f'
	case 'a':
		return '\a'
	case 'b':
		return '\b'
	case 'e', 'E':
		return 0x1b
	}
	return c
}

// Command is one simple command the shell runs: its command name as written (its quoted parts joined) and its words:
// their values, the name first, redirections and their targets left out.
type Command struct {
	Name  string
	Words []string
}

// CommandsOut is the simple commands of a command line, in the order they are read.
type CommandsOut struct {
	Commands []Command
}

// Commands is the simple commands a command line runs (command_words.md, "Commands"): each one Words keeps a command
// name for, by the same reading, the ones inside -c, eval, $(...), backquotes and heredocs fed to a shell included.
func Commands(in WordsIn) CommandsOut {
	var cmds []Command
	commandWords(in.Command, 0, &cmds)
	return CommandsOut{Commands: cmds}
}

// collect adds the simple command whose command name is toks[i] to cmds (nil: nowhere).
func collect(toks []token, i int, cmds *[]Command) {
	if cmds == nil {
		return
	}
	c := Command{Name: toks[i].cmd}
	for j := i; j >= 0; j = nextArg(toks, j) {
		c.Words = append(c.Words, toks[j].val)
	}
	*cmds = append(*cmds, c)
}

// closeBracket is the index of the ] that closes a [ whose inside starts at i, -1 when none does.
func closeBracket(s string, i int) int {
	open := 1
	for ; i < len(s); i++ {
		switch s[i] {
		case '[':
			open++
		case ']':
			if open--; open == 0 {
				return i
			}
		case '\n':
			return -1
		}
	}
	return -1
}
