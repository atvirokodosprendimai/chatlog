// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain holds the pure decisions of the chatlog CLI: how an argument list becomes a request, which flag mix
// is refused, which line a command prints. See words.md.
package domain

import (
	"fmt"
	"path"
	"strings"
)

// ExpandHomeIn is a --project word and the home directory ("" when unknown).
type ExpandHomeIn struct{ Word, Home string }

// ExpandHomeOut is the word with a leading ~/ replaced by the home directory.
type ExpandHomeOut struct{ Word string }

// ExpandHome replaces a leading ~/ with home; any other word, or an unknown home, is returned as given.
func ExpandHome(in ExpandHomeIn) ExpandHomeOut {
	if in.Home == "" || !strings.HasPrefix(in.Word, "~/") {
		return ExpandHomeOut{Word: in.Word}
	}
	return ExpandHomeOut{Word: path.Join(in.Home, in.Word[2:])}
}

// KVLinkArgsIn is the command line of `chatlog kv link S P O [--by B] [--del]`.
type KVLinkArgsIn struct {
	Args []string
	By   string
	Del  bool
}

// KVLinkEdge is one edge as the request names it.
type KVLinkEdge struct{ S, P, O, By string }

// KVLinkArgsOut is the edge, whether it is to be deleted rather than added, or why the line is refused.
type KVLinkArgsOut struct {
	Edge KVLinkEdge
	Del  bool
	Err  string
}

// KVLinkArgs reads S P O from the arguments; any other count is refused.
func KVLinkArgs(in KVLinkArgsIn) KVLinkArgsOut {
	if len(in.Args) != 3 {
		return KVLinkArgsOut{Err: fmt.Sprintf("chatlog kv link S P O: %d argument(s) given", len(in.Args))}
	}
	return KVLinkArgsOut{Edge: KVLinkEdge{S: in.Args[0], P: in.Args[1], O: in.Args[2], By: in.By}, Del: in.Del}
}

// KVIncArgsIn is the command line of `chatlog kv inc|dec KEY [N]`; Name is inc or dec.
type KVIncArgsIn struct {
	Name string
	Args []string
}

// KVIncArgsOut is the key, the step as typed (default "1"), whether it counts down, or why the line is refused.
type KVIncArgsOut struct {
	Key, N string
	Dec    bool
	Err    string
}

// KVIncArgs reads KEY and the optional N.
func KVIncArgs(in KVIncArgsIn) KVIncArgsOut {
	if len(in.Args) < 1 || len(in.Args) > 2 {
		return KVIncArgsOut{Err: fmt.Sprintf("chatlog kv %s KEY [N]: %d argument(s) given", in.Name, len(in.Args))}
	}
	out := KVIncArgsOut{Key: in.Args[0], N: "1", Dec: in.Name == "dec"}
	if len(in.Args) == 2 {
		out.N = in.Args[1]
	}
	return out
}

// KVGetTextIn is the paths asked for and the total the server answered for each of them (a path it did not answer is
// absent from Totals).
type KVGetTextIn struct {
	Paths  []string
	Totals map[string]int64
}

// KVGetTextOut is what `chatlog kv get` prints, or why it cannot.
type KVGetTextOut struct {
	Text string
	Err  string
}

// KVGetText prints one number for one path, PATH<TAB>N lines for several, in the order given.
func KVGetText(in KVGetTextIn) KVGetTextOut {
	if len(in.Paths) == 0 {
		return KVGetTextOut{Err: "chatlog kv get PATH...: name a key or a prefix ending in /"}
	}
	var b strings.Builder
	for _, p := range in.Paths {
		total, ok := in.Totals[p]
		if !ok {
			return KVGetTextOut{Err: fmt.Sprintf("the answer names no sum for %q: the chatlog server is older than this client, restart it with the new binary", p)}
		}
		if len(in.Paths) == 1 {
			fmt.Fprintln(&b, total)
		} else {
			fmt.Fprintf(&b, "%s\t%d\n", p, total)
		}
	}
	return KVGetTextOut{Text: b.String()}
}

// SessionArgsIn is the words after `chatlog session start|restore`.
type SessionArgsIn struct{ Args []string }

// SessionArgsOut is a start or restore command line, or why it is refused.
type SessionArgsOut struct {
	Wake, Help bool
	Name       string
	Extra      []string
	Err        string
}

// SessionArgs reads `[--wake] [NAME] [--wake] [-- CLAUDE_ARGS...]`: before --, --wake and -h/--help are flags and any
// other word is the NAME (one at most); after --, every word goes to claude.
func SessionArgs(in SessionArgsIn) SessionArgsOut {
	var a SessionArgsOut
	for i, w := range in.Args {
		switch {
		case w == "--":
			a.Extra = in.Args[i+1:]
			return a
		case w == "--wake":
			a.Wake = true
		case w == "-h" || w == "--help":
			a.Help = true
		case a.Name != "":
			a.Err = "one NAME at most (" + a.Name + ", then " + w + "); claude's arguments go after --"
			return a
		default:
			a.Name = w
		}
	}
	return a
}

// LoadLayerIn is the --layer flag, the file's layer line and the two layer names.
type LoadLayerIn struct{ Flag, Line, Global, Project string }

// LoadLayerOut is the layer a wake load writes, or why it is refused.
type LoadLayerOut struct {
	Layer string
	Err   string
}

// LoadLayer is the layer a wake load writes: the flag's, else the file's layer line's, else global. A flag and a line
// that name different layers refuse the load.
func LoadLayer(in LoadLayerIn) LoadLayerOut {
	if in.Flag != "" && in.Flag != in.Global && in.Flag != in.Project {
		return LoadLayerOut{Err: fmt.Sprintf("--layer: %s or %s, not %q", in.Global, in.Project, in.Flag)}
	}
	switch {
	case in.Flag != "" && in.Line != "" && in.Flag != in.Line:
		return LoadLayerOut{Err: fmt.Sprintf("--layer %s, but the file's layer line says %s: the file is the other layer's", in.Flag, in.Line)}
	case in.Flag != "":
		return LoadLayerOut{Layer: in.Flag}
	case in.Line != "":
		return LoadLayerOut{Layer: in.Line}
	}
	return LoadLayerOut{Layer: in.Global}
}
