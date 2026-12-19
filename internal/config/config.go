// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package config says where chatlog keeps its data and where Claude Code keeps its own files, and reads config.json.
// It is the thin shell: the rules (the defaults in force, what is wrong with a section, the old names, where the files
// lie from the environment words) are the pure T in internal/config/domain; this package reads the files, the
// environment and the home directory and hands them in.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config/domain"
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
	// Session is the named-session settings, from session.json (SessionPath), never from config.json, for the same
	// reason.
	Session Session `json:"-"`
	// Warnings are what Load read past without refusing: an unknown key of a side file (wake.json, hermes.json).
	Warnings []string `json:"-"`
}

// Hooks tunes `chatlog hook`.
type Hooks = domain.Hooks

// Wake tunes `chatlog wake --dump` and `chatlog wake done`.
type Wake = domain.Wake

// WakeCommand is one command whose output goes into the dump as "=== RUN <name>".
type WakeCommand = domain.WakeCommand

// The window of the recent keys a dump carries: its default and its most, in minutes.
const (
	DefaultRecentMinutes = domain.DefaultRecentMinutes
	MaxRecentMinutes     = domain.MaxRecentMinutes
)

// The newest keys the recent part holds at least: its default and its most.
const (
	DefaultRecentKeys = domain.DefaultRecentKeys
	MaxRecentKeys     = domain.MaxRecentKeys
)

// The bounds of a wake command.
const (
	DefaultCommandTimeout = domain.DefaultCommandTimeout
	MaxCommandTimeout     = domain.MaxCommandTimeout
)

// The pieces Hooks.Off may name.
const (
	PieceTime      = domain.PieceTime
	PieceTools     = domain.PieceTools
	PieceIngest    = domain.PieceIngest
	PieceRecall    = domain.PieceRecall
	PieceNotes     = domain.PieceNotes
	PieceCheck     = domain.PieceCheck
	PieceContext   = domain.PieceContext
	PiecePrompt    = domain.PiecePrompt
	PieceSituation = domain.PieceSituation
	PieceKnowledge = domain.PieceKnowledge
)

// PieceKarma is PieceSituation's old name.
//
// Deprecated: use PieceSituation.
const PieceKarma = PieceSituation

// Pieces lists them, for validation and messages.
var Pieces = domain.Pieces

// keys is what config.json may hold, for the message that refuses another key.
const keys = domain.Keys

const (
	DefaultMaxField      = domain.DefaultMaxField
	DefaultWakeBytes     = domain.DefaultWakeBytes
	DefaultLinkedBytes   = domain.DefaultLinkedBytes
	DefaultContextWindow = domain.DefaultContextWindow
	DefaultSleep         = domain.DefaultSleep
	// DefaultKarmaBytes is DefaultLinkedBytes' old name.
	//
	// Deprecated: use DefaultLinkedBytes.
	DefaultKarmaBytes = DefaultLinkedBytes
)

// resolve places the files from the home directory and the environment.
func resolve() domain.ResolveOut {
	return domain.Resolve(domain.ResolveIn{
		Home:            home(),
		XDGDataHome:     os.Getenv("XDG_DATA_HOME"),
		XDGConfigHome:   os.Getenv("XDG_CONFIG_HOME"),
		ClaudeConfigDir: os.Getenv("CLAUDE_CONFIG_DIR"),
		HermesHome:      os.Getenv("HERMES_HOME"),
		ChatlogConfig:   os.Getenv("CHATLOG_CONFIG"),
	})
}

// Location is the zone of the local time hooks inject.
func (f File) Location() *time.Location {
	if loc, err := time.LoadLocation(f.Timezone); f.Timezone != "" && err == nil {
		return loc
	}
	return time.Local
}

// Path is the config file: $CHATLOG_CONFIG, else config.json in Dir.
func Path() string { return resolve().Config }

// WakePath is wake.json beside the config file: the wake section of the dump (WakeFile), read by this chatlog only.
func WakePath() string { return resolve().WakeFile }

// WakeFile is wake.json.
type WakeFile struct {
	Wake Wake `json:"wake"`
}

// LoadWake reads wake.json. A missing file is no wake section; one that does not parse or a bad command is an error, an
// unknown key a warning (readSide).
func LoadWake() (Wake, string, error) { return LoadWakeFrom(WakePath()) }

// LoadWakeFrom reads a wake file at p: the section, a warning (empty: none), an error.
func LoadWakeFrom(p string) (Wake, string, error) {
	var f WakeFile
	found, warning, err := readSide(p, &f)
	if err != nil {
		return Wake{}, "", fmt.Errorf("%s does not read (%v); it holds {\"wake\": {max_bytes, chat_bytes, recent_minutes, recent_keys, commands [{name, argv, dir, timeout_seconds}]}}; fix or move the file", p, err)
	}
	if !found {
		return Wake{}, "", nil
	}
	if out := domain.CheckWake(domain.CheckWakeIn{Wake: f.Wake}); out.Err != "" {
		return Wake{}, "", fmt.Errorf("%s: %s", p, out.Err)
	}
	dirs := make([]string, len(f.Wake.Commands))
	for i, c := range f.Wake.Commands {
		dirs[i] = c.Dir
	}
	for i, d := range domain.ExpandHome(domain.ExpandHomeIn{Home: home(), Paths: dirs}).Paths {
		f.Wake.Commands[i].Dir = d
	}
	return f.Wake, warning, nil
}

// Load reads the config file, wake.json and hermes.json. A missing file is the defaults; a file that does not parse, an
// unknown key of config.json or an unknown piece is an error, so a typo is not silently ignored; an unknown key of a side
// file is in Warnings.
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
	h := domain.CheckHooks(domain.CheckHooksIn{Path: Path(), Hooks: f.Hooks})
	if h.Err != "" {
		return File{}, errors.New(h.Err)
	}
	f.Hooks, f.Warnings = h.Hooks, append(f.Warnings, h.Warnings...)
	w, warning, err := LoadWake()
	if err != nil {
		return File{}, err
	}
	f.Wake = w
	var hwarning string
	if f.Hermes, hwarning, err = loadHermes(); err != nil {
		return File{}, err
	}
	var swarning string
	if f.Session, swarning, err = LoadSession(); err != nil {
		return File{}, err
	}
	for _, s := range []string{warning, hwarning, swarning} {
		if s != "" {
			f.Warnings = append(f.Warnings, s)
		}
	}
	// a shell would expand ~; JSON does not
	f.Sources = domain.ExpandHome(domain.ExpandHomeIn{Home: home(), Paths: f.Sources}).Paths
	f.Hermes = domain.ExpandHome(domain.ExpandHomeIn{Home: home(), Paths: f.Hermes}).Paths
	if _, err := time.LoadLocation(f.Timezone); err != nil {
		return File{}, fmt.Errorf("%s: timezone %q is not a zone this system knows (an IANA name such as Europe/Paris)", Path(), f.Timezone)
	}
	return f, nil
}

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

// DataDir is the default data directory: ${XDG_DATA_HOME:-~/.local/share}/chatlog.
func DataDir() string { return resolve().DataDir }

// Dir is the configuration directory: ${XDG_CONFIG_HOME:-~/.config}/chatlog.
func Dir() string { return resolve().Dir }

// ClaudeDir is Claude Code's directory: $CLAUDE_CONFIG_DIR, else ~/.claude.
func ClaudeDir() string { return resolve().ClaudeDir }

// ClaudeJSON is the file holding Claude Code's user-scope MCP servers: $CLAUDE_CONFIG_DIR/.claude.json, else ~/.claude.json.
func ClaudeJSON() string { return resolve().ClaudeJSON }

// Socket is the default socket of a data dir, short so it fits a unix socket's path limit (104 bytes on macOS, 108
// on Linux) however deep the data dir: $XDG_RUNTIME_DIR/chatlog-<h>.sock, else <tmp>/chatlog-<uid>/<h>.sock, h a hash
// of the data dir, so two data dirs never share one.
func Socket(dataDir string) (string, error) {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return "", err
	}
	s := domain.SocketPath(domain.SocketPathIn{Abs: abs, RuntimeDir: os.Getenv("XDG_RUNTIME_DIR"), TmpDir: os.TempDir(), UID: os.Getuid()})
	if s.Dir == "" {
		return s.Path, nil
	}
	dir := s.Dir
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
	return s.Path, nil
}

// Sources are the default transcript directories: Claude Code's projects, and ~/.claude/projects when that differs.
func Sources() []string { return resolve().Sources }

// HermesHome is Hermes Agent's home: $HERMES_HOME, else ~/.hermes.
func HermesHome() string { return resolve().HermesHome }

// HermesFile is hermes.json: which Hermes homes chatlog reads. `chatlog install --hermes` writes it.
type HermesFile struct {
	Homes []string `json:"homes"`
}

// HermesPath is hermes.json, beside the config file.
func HermesPath() string { return resolve().HermesFile }

// loadHermes reads hermes.json: missing is none; a file that does not parse is an error, another key a warning (readSide).
func loadHermes() ([]string, string, error) {
	var h HermesFile
	_, warning, err := readSide(HermesPath(), &h)
	if err != nil {
		return nil, "", fmt.Errorf("%s does not read as chatlog's Hermes file (%v); it holds {\"homes\": [paths]}; fix or move the file", HermesPath(), err)
	}
	return h.Homes, warning, nil
}

// readSide reads a side file beside config.json (wake.json, hermes.json) into v, a pointer to a struct. A missing file
// is found=false. A file that does not read, or holds text after its first JSON value, is an error. A key v does not
// have is a warning, not an error: a newer chatlog may have added it, and a rollback to this one must keep working on
// the file (config.json, read by a release from before the side files too, keeps refusing one).
func readSide(p string, v any) (found bool, warning string, err error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, "", nil
	}
	if err != nil {
		return true, "", err
	}
	strict := decodeOne(b, v, true)
	if strict == nil {
		return true, "", nil
	}
	if !strings.HasPrefix(strict.Error(), "json: unknown field ") {
		return true, "", strict
	}
	reflect.ValueOf(v).Elem().SetZero() // the strict pass stopped half way; read again from nothing
	if err := decodeOne(b, v, false); err != nil {
		return true, "", err
	}
	return true, fmt.Sprintf("%s: %s (the first; there may be more), ignored: a newer chatlog may have written it", p, strings.TrimPrefix(strict.Error(), "json: ")), nil
}

// decodeOne decodes the one JSON value b holds into v; strict refuses a key v does not have.
func decodeOne(b []byte, v any, strict bool) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return errors.New("text after the first JSON value")
	}
	return nil
}
