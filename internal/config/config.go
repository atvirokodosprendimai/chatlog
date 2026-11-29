// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package config says where chatlog keeps its data and where Claude Code keeps its own files, and reads config.json.
package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// File is config.json. Every field is optional; a flag or an environment variable given on the command line wins.
type File struct {
	Sources  []string `json:"sources,omitempty"`  // transcript directories, files or globs; default Sources()
	Since    string   `json:"since,omitempty"`    // YYYY-MM-DD: older exchanges are not indexed
	TEI      string   `json:"tei,omitempty"`      // TEI embedder URL; empty: no vectors, full-text search only
	Reranker string   `json:"reranker,omitempty"` // TEI reranker URL; empty: no rerank
	Timezone string   `json:"timezone,omitempty"` // IANA zone of the local time hooks inject; empty: the system's
	Hooks    Hooks    `json:"hooks"`
	// Wake is read from wake.json beside config.json, never from config.json: an older chatlog refuses a key it does not
	// know in config.json, and must keep working on the same files after a rollback.
	Wake Wake `json:"-"`
	// Hermes is the Hermes homes (HERMES_HOME) or state.db files read beside the transcripts, from hermes.json (HermesPath),
	// never from config.json, for the same reason.
	Hermes []string `json:"-"`
}

// Hooks tunes `chatlog hook`.
type Hooks struct {
	Off           []string `json:"off,omitempty"`             // pieces turned off, of Pieces
	MaxFieldBytes int      `json:"max_field_bytes,omitempty"` // cap of a stored prompt, tool input or tool output; default DefaultMaxField
	WakeBytes     int      `json:"wake_bytes,omitempty"`      // cap of the digest injected at session start; default DefaultWakeBytes
	ContextWindow int      `json:"context_window,omitempty"`  // tokens of the model's context, for the meter; default DefaultContextWindow
	Sleep         float64  `json:"sleep,omitempty"`           // share of the window at which the meter says to sleep (0..1); default DefaultSleep
}

// Wake tunes `chatlog wake --dump` and `chatlog wake done`. Every field is off at its zero value: a dump is then what it
// always was. The commands live here and never in the notes: the notes can be written by an agent through MCP, and a
// command taken from them would run whatever such an agent wrote.
type Wake struct {
	MaxBytes  int           `json:"max_bytes,omitempty"`  // cap of the whole dump (list, runs, chat); the oldest chat goes first; 0: no cap
	ChatBytes int           `json:"chat_bytes,omitempty"` // the newest exchanges put in the dump, oldest first; 0: no chat part
	Commands  []WakeCommand `json:"commands,omitempty"`   // each run at --dump, its output a part of the dump
}

// WakeCommand is one command whose output goes into the dump as "=== RUN <name>". It is not run by a shell: Argv[0] is
// the program; a pipe is ["sh", "-c", "..."].
type WakeCommand struct {
	Name    string   `json:"name"`                      // the part's name: letters, digits, - and _
	Argv    []string `json:"argv"`                      // the program and its arguments
	Dir     string   `json:"dir,omitempty"`             // the directory it runs in (~ expands); default the current one
	Timeout int      `json:"timeout_seconds,omitempty"` // default DefaultCommandTimeout, at most MaxCommandTimeout
}

// The bounds of a wake command.
const (
	DefaultCommandTimeout = 60
	MaxCommandTimeout     = 300
)

// Seconds is the command's time bound in force.
func (c WakeCommand) Seconds() int {
	if c.Timeout > 0 {
		return min(c.Timeout, MaxCommandTimeout)
	}
	return DefaultCommandTimeout
}

var commandName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// check says what is wrong with the wake section, nil when nothing.
func (w Wake) check() error {
	if w.MaxBytes < 0 || w.ChatBytes < 0 {
		return errors.New("wake.max_bytes and wake.chat_bytes are bytes, 0 or more")
	}
	seen := map[string]bool{}
	for i, c := range w.Commands {
		switch {
		case !commandName.MatchString(c.Name):
			return fmt.Errorf("wake.commands[%d].name %q: 1 to 40 letters, digits, - or _", i, c.Name)
		case seen[c.Name]:
			return fmt.Errorf("wake.commands[%d].name %q is given twice", i, c.Name)
		case len(c.Argv) == 0 || c.Argv[0] == "":
			return fmt.Errorf("wake.commands[%d] (%s): argv names the program and its arguments", i, c.Name)
		case c.Timeout < 0 || c.Timeout > MaxCommandTimeout:
			return fmt.Errorf("wake.commands[%d] (%s): timeout_seconds between 0 and %d", i, c.Name, MaxCommandTimeout)
		}
		seen[c.Name] = true
	}
	return nil
}

// The pieces Hooks.Off may name.
const (
	PieceTime    = "time"    // the clock injected at each prompt and tool result
	PieceTools   = "tools"   // a row per tool call
	PieceIngest  = "ingest"  // the transcript pushed into the history at each turn's end
	PieceRecall  = "recall"  // the recovery digest injected at session start
	PieceNotes   = "notes"   // the always-on lines: every note under hook/prompt/, at each prompt
	PieceCheck   = "check"   // the last turn audited at its end, what it missed printed at the next prompt
	PieceContext = "context" // the context meter at each prompt
	PiecePrompt  = "prompt"  // notes found by the prompt's words, and the situations they name
	PieceKarma   = "karma"   // a tool call that fits a situation's signature brings the situation, before the call
)

// Pieces lists them, for validation and messages.
// Pieces lists them, for validation and messages. A new piece would make an older chatlog refuse a config.json that names
// it, so a new mechanism is turned off by its own notes instead (the gates: hook/gate/<name> = off).
var Pieces = []string{PieceTime, PieceTools, PieceIngest, PieceRecall, PieceNotes, PiecePrompt, PieceKarma, PieceCheck, PieceContext}

// keys is what config.json may hold, for the message that refuses another key.
const keys = `sources, since, tei, reranker, timezone, hooks {off, max_field_bytes, wake_bytes, context_window, sleep} (wake: wake.json; Hermes: hermes.json)`

const (
	// DefaultMaxField is the default cap of a stored field, in bytes.
	DefaultMaxField = 2000
	// DefaultWakeBytes is the default cap of the session-start digest: about 6k tokens at ~4 bytes a token, room for some
	// 40 notes and a dozen turns with their tool calls, small against a 200k-token window; the digest says how to fetch
	// the rest.
	DefaultWakeBytes = 24000
	// DefaultContextWindow is the standard Claude Code context, in tokens; a larger model's is set in hooks.context_window.
	DefaultContextWindow = 200_000
	// DefaultSleep is the share of the window at which the meter says to write the pointers down and sleep: early enough
	// that there is room to do it well, before an automatic compaction decides for the session.
	DefaultSleep = 0.60
)

// On says whether a piece is on.
func (h Hooks) On(piece string) bool { return !slices.Contains(h.Off, piece) }

// Max is the field cap in force.
func (h Hooks) Max() int {
	if h.MaxFieldBytes > 0 {
		return h.MaxFieldBytes
	}
	return DefaultMaxField
}

// Wake is the digest cap in force.
func (h Hooks) Wake() int {
	if h.WakeBytes > 0 {
		return h.WakeBytes
	}
	return DefaultWakeBytes
}

// Window is the context size the meter counts against.
func (h Hooks) Window() int {
	if h.ContextWindow > 0 {
		return h.ContextWindow
	}
	return DefaultContextWindow
}

// SleepShare is the share of the window at which the meter says to sleep.
func (h Hooks) SleepShare() float64 {
	if h.Sleep > 0 {
		return h.Sleep
	}
	return DefaultSleep
}

// Location is the zone of the local time hooks inject.
func (f File) Location() *time.Location {
	if loc, err := time.LoadLocation(f.Timezone); f.Timezone != "" && err == nil {
		return loc
	}
	return time.Local
}

// Path is the config file: $CHATLOG_CONFIG, else config.json in Dir.
func Path() string {
	if p := os.Getenv("CHATLOG_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(Dir(), "config.json")
}

// WakePath is wake.json beside the config file: the wake section of the dump (WakeFile), read by this chatlog only.
func WakePath() string { return filepath.Join(filepath.Dir(Path()), "wake.json") }

// WakeFile is wake.json.
type WakeFile struct {
	Wake Wake `json:"wake"`
}

// LoadWake reads wake.json. A missing file is no wake section; one that does not parse, an unknown key or a bad command
// is an error, as in config.json.
func LoadWake() (Wake, error) { return LoadWakeFrom(WakePath()) }

// LoadWakeFrom reads a wake file at p.
func LoadWakeFrom(p string) (Wake, error) {
	var f WakeFile
	found, err := readSide(p, &f)
	if err != nil {
		return Wake{}, fmt.Errorf("%s does not read (%v); it holds {\"wake\": {max_bytes, chat_bytes, commands [{name, argv, dir, timeout_seconds}]}}; fix or move the file", p, err)
	}
	if !found {
		return Wake{}, nil
	}
	if err := f.Wake.check(); err != nil {
		return Wake{}, fmt.Errorf("%s: %v", p, err)
	}
	for i, c := range f.Wake.Commands {
		if c.Dir == "~" || strings.HasPrefix(c.Dir, "~/") {
			f.Wake.Commands[i].Dir = filepath.Join(home(), c.Dir[1:])
		}
	}
	return f.Wake, nil
}

// Load reads the config file, wake.json and hermes.json. A missing file is the defaults; a file that does not parse, an
// unknown key or an unknown piece is an error, so a typo is not silently ignored.
func Load() (File, error) {
	var f File
	b, err := os.ReadFile(Path())
	if errors.Is(err, fs.ErrNotExist) {
		b, err = []byte("{}"), nil // the defaults; wake.json and hermes.json stand on their own and are still read
	}
	if err != nil {
		return f, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return File{}, fmt.Errorf("%s does not read as chatlog's config (%v); the keys it may hold: %s; fix or move the file", Path(), err, keys)
	}
	for _, p := range f.Hooks.Off {
		if !slices.Contains(Pieces, p) {
			return File{}, fmt.Errorf("%s: hooks.off names %q, which is not a piece; the pieces: %s", Path(), p, strings.Join(Pieces, ", "))
		}
	}
	if h := f.Hooks; h.ContextWindow < 0 || h.Sleep < 0 || h.Sleep > 1 {
		return File{}, fmt.Errorf("%s: hooks.context_window is tokens (positive) and hooks.sleep a share of it between 0 and 1", Path())
	}
	w, err := LoadWake()
	if err != nil {
		return File{}, err
	}
	f.Wake = w
	if f.Hermes, err = loadHermes(); err != nil {
		return File{}, err
	}
	for _, list := range [][]string{f.Sources, f.Hermes} { // a shell would expand ~; JSON does not
		for i, s := range list {
			if s == "~" || strings.HasPrefix(s, "~/") {
				list[i] = filepath.Join(home(), s[1:])
			}
		}
	}
	if _, err := time.LoadLocation(f.Timezone); err != nil {
		return File{}, fmt.Errorf("%s: timezone %q is not a zone this system knows (an IANA name such as Europe/Paris)", Path(), f.Timezone)
	}
	return f, nil
}

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

func xdg(env, fallback string) string {
	if d := os.Getenv(env); d != "" {
		return d
	}
	return filepath.Join(home(), fallback)
}

// DataDir is the default data directory: ${XDG_DATA_HOME:-~/.local/share}/chatlog.
func DataDir() string { return filepath.Join(xdg("XDG_DATA_HOME", ".local/share"), "chatlog") }

// Dir is the configuration directory: ${XDG_CONFIG_HOME:-~/.config}/chatlog.
func Dir() string { return filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "chatlog") }

// ClaudeDir is Claude Code's directory: $CLAUDE_CONFIG_DIR, else ~/.claude.
func ClaudeDir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	return filepath.Join(home(), ".claude")
}

// ClaudeJSON is the file holding Claude Code's user-scope MCP servers: $CLAUDE_CONFIG_DIR/.claude.json, else ~/.claude.json.
func ClaudeJSON() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, ".claude.json")
	}
	return filepath.Join(home(), ".claude.json")
}

// Socket is the default socket of a data dir, short so it fits a unix socket's path limit (104 bytes on macOS, 108
// on Linux) however deep the data dir: $XDG_RUNTIME_DIR/chatlog-<h>.sock, else <tmp>/chatlog-<uid>/<h>.sock, h a hash
// of the data dir, so two data dirs never share one.
func Socket(dataDir string) (string, error) {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(abs))
	h := hex.EncodeToString(sum[:4])
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "chatlog-"+h+".sock"), nil
	}
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("chatlog-%d", os.Getuid()))
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	// a directory someone else made first could see or take the socket: only our own, private one will do
	fi, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || fi.Mode().Perm() != 0o700 || !ok || int(st.Uid) != os.Getuid() {
		return "", fmt.Errorf("%s is not a private directory of this user (mode 0700): remove it or set CHATLOG_SOCKET", dir)
	}
	return filepath.Join(dir, h+".sock"), nil
}

// Sources are the default transcript directories: Claude Code's projects, and ~/.claude/projects when that differs.
func Sources() []string {
	out := []string{filepath.Join(ClaudeDir(), "projects")}
	if def := filepath.Join(home(), ".claude", "projects"); def != out[0] {
		out = append(out, def)
	}
	return out
}

// HermesHome is Hermes Agent's home: $HERMES_HOME, else ~/.hermes.
func HermesHome() string {
	if d := os.Getenv("HERMES_HOME"); d != "" {
		return d
	}
	return filepath.Join(home(), ".hermes")
}

// HermesFile is hermes.json: which Hermes homes chatlog reads. `chatlog install --hermes` writes it.
type HermesFile struct {
	Homes []string `json:"homes"`
}

// HermesPath is hermes.json, beside the config file.
func HermesPath() string { return filepath.Join(filepath.Dir(Path()), "hermes.json") }

// loadHermes reads hermes.json: missing is none; a file that does not parse, or another key, is an error, as for config.json.
func loadHermes() ([]string, error) {
	var h HermesFile
	if _, err := readSide(HermesPath(), &h); err != nil {
		return nil, fmt.Errorf("%s does not read as chatlog's Hermes file (%v); it holds {\"homes\": [paths]}; fix or move the file", HermesPath(), err)
	}
	return h.Homes, nil
}

// readSide reads a side file beside config.json (wake.json, hermes.json) into v: a missing file is found=false and no
// error; a file that does not read, a key v does not have, or a second JSON value after the first is an error.
func readSide(p string, v any) (found bool, err error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return true, err
	}
	if err := dec.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return true, errors.New("text after the first JSON value")
	}
	return true, nil
}
