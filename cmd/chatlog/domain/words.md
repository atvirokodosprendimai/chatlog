# cmd/chatlog/domain: the pure decisions of the chatlog CLI

Intent: the commands in cmd/chatlog (package main) stay the shell: urfave/cli, os, the store, the socket and
printing. What a command decides from plain values (which flag mix is refused and with what text, how an argument
list becomes a request, which line a row prints, which verdict a set of counts gives) is a T here:
`func X(in XIn) XOut`, one In and one Out struct per exported func.

Invariants:
- This package imports only the purity allowlist (strings, fmt, time, regexp, path, ...): no os, flag, cli, store,
  api, or any chatlog package. A value of a sibling type crosses as plain fields; the shell maps it in and back.
- CLI behaviour does not change: flags, error and output bytes, exit codes. Every text here is the text the command
  had before the move, character for character; the cmd/chatlog tests pin them.
- An error is carried as its text in Out.Err ("" when there is none); the shell makes the error value from it.

Promise: tests are tables `[]struct{name; in; want}`, one loop per test func, offline, made-up data, each under 3 s.
