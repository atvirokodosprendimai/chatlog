// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"strings"
)

// ResolveIn is the home directory and the environment words that place chatlog's and Claude Code's files; "" is unset.
type ResolveIn struct {
	Home            string
	XDGDataHome     string // XDG_DATA_HOME
	XDGConfigHome   string // XDG_CONFIG_HOME
	ClaudeConfigDir string // CLAUDE_CONFIG_DIR
	HermesHome      string // HERMES_HOME
	ChatlogConfig   string // CHATLOG_CONFIG
}

// ResolveOut is where the files lie.
type ResolveOut struct {
	DataDir     string   // ${XDG_DATA_HOME:-~/.local/share}/chatlog
	Dir         string   // ${XDG_CONFIG_HOME:-~/.config}/chatlog
	ClaudeDir   string   // $CLAUDE_CONFIG_DIR, else ~/.claude
	ClaudeJSON  string   // $CLAUDE_CONFIG_DIR/.claude.json, else ~/.claude.json
	Sources     []string // Claude Code's projects, and ~/.claude/projects when that differs
	HermesHome  string   // $HERMES_HOME, else ~/.hermes
	Config      string   // $CHATLOG_CONFIG, else config.json in Dir
	WakeFile    string   // wake.json beside the config file
	HermesFile  string   // hermes.json beside the config file
	SessionFile string   // session.json beside the config file
}

// Resolve places the files from the home directory and the environment words.
func Resolve(in ResolveIn) ResolveOut {
	var o ResolveOut
	o.DataDir = path.Join(or(in.XDGDataHome, path.Join(in.Home, ".local/share")), "chatlog")
	o.Dir = path.Join(or(in.XDGConfigHome, path.Join(in.Home, ".config")), "chatlog")
	o.ClaudeDir = or(in.ClaudeConfigDir, path.Join(in.Home, ".claude"))
	o.ClaudeJSON = path.Join(in.Home, ".claude.json")
	if in.ClaudeConfigDir != "" {
		o.ClaudeJSON = path.Join(in.ClaudeConfigDir, ".claude.json")
	}
	o.Sources = []string{path.Join(o.ClaudeDir, "projects")}
	if def := path.Join(in.Home, ".claude", "projects"); def != o.Sources[0] {
		o.Sources = append(o.Sources, def)
	}
	o.HermesHome = or(in.HermesHome, path.Join(in.Home, ".hermes"))
	o.Config = or(in.ChatlogConfig, path.Join(o.Dir, "config.json"))
	beside := path.Dir(o.Config)
	o.WakeFile = path.Join(beside, "wake.json")
	o.HermesFile = path.Join(beside, "hermes.json")
	o.SessionFile = path.Join(beside, "session.json")
	return o
}

func or(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

// ExpandHomeIn is the home directory and paths a shell would have expanded: JSON does not.
type ExpandHomeIn struct {
	Home  string
	Paths []string
}

// ExpandHomeOut is the paths, a leading ~ or ~/ replaced by the home directory; nil stays nil.
type ExpandHomeOut struct{ Paths []string }

// ExpandHome replaces a leading ~ or ~/ of each path by the home directory; the others stay as they are.
func ExpandHome(in ExpandHomeIn) ExpandHomeOut {
	if in.Paths == nil {
		return ExpandHomeOut{}
	}
	out := make([]string, len(in.Paths))
	for i, s := range in.Paths {
		out[i] = s
		if s == "~" || strings.HasPrefix(s, "~/") {
			out[i] = path.Join(in.Home, s[1:])
		}
	}
	return ExpandHomeOut{Paths: out}
}

// SocketPathIn is the absolute data dir, $XDG_RUNTIME_DIR, the temp dir and the user id.
type SocketPathIn struct {
	Abs        string
	RuntimeDir string
	TmpDir     string
	UID        int
}

// SocketPathOut is the socket's path; Dir is the private directory that must exist and be the user's own for it, empty
// when the socket lies in the runtime dir.
type SocketPathOut struct {
	Path string
	Dir  string
}

// SocketPath is the default socket of a data dir, short so it fits a unix socket's path limit (104 bytes on macOS, 108
// on Linux) however deep the data dir: <runtime>/chatlog-<h>.sock, else <tmp>/chatlog-<uid>/<h>.sock, h a hash of the
// data dir, so two data dirs never share one.
func SocketPath(in SocketPathIn) SocketPathOut {
	sum := sha256.Sum256([]byte(in.Abs))
	h := hex.EncodeToString(sum[:4])
	if in.RuntimeDir != "" {
		return SocketPathOut{Path: path.Join(in.RuntimeDir, "chatlog-"+h+".sock")}
	}
	dir := path.Join(in.TmpDir, fmt.Sprintf("chatlog-%d", in.UID))
	return SocketPathOut{Path: path.Join(dir, h+".sock"), Dir: dir}
}
