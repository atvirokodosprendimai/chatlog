// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hermes

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// DB is one Hermes state.db to read: its file, the profile home it belongs to and that profile's chatlog project,
// the name an exchange without a cwd is filed under.
type DB struct {
	Path    string
	Home    string
	Project string
}

// FindIn names a Hermes home (HERMES_HOME) or a state.db file; FS reads it, nil is the real directory.
type FindIn struct {
	Home string
	FS   fs.FS
}

// Find lists the state.db files of a home: its own and each profile's (profiles/<name>/state.db), those that exist.
func Find(in FindIn) []DB {
	home := filepath.Clean(in.Home)
	if strings.HasSuffix(home, ".db") { // a file named directly
		dir := filepath.Dir(home)
		fsys := in.FS
		if fsys == nil {
			fsys = os.DirFS(dir)
		}
		if _, err := fs.Stat(fsys, filepath.Base(home)); err != nil {
			return nil
		}
		return []DB{{Path: home, Home: dir, Project: profileProject(fsys, ".", dir)}}
	}
	fsys := in.FS
	if fsys == nil {
		fsys = os.DirFS(home)
	}
	var out []DB
	if _, err := fs.Stat(fsys, "state.db"); err == nil {
		out = append(out, DB{Path: filepath.Join(home, "state.db"), Home: home, Project: profileProject(fsys, ".", home)})
	}
	found, _ := fs.Glob(fsys, "profiles/*/state.db")
	for _, f := range found {
		dir := path.Dir(f)
		abs := filepath.Join(home, filepath.FromSlash(dir))
		out = append(out, DB{Path: filepath.Join(abs, "state.db"), Home: abs, Project: profileProject(fsys, dir, abs)})
	}
	return out
}

// profileProject is the project the Hermes provider writes this profile's notes under, as it computes it:
// $HERMES_HOME/chatlog.json "project", else <profile>-fleet, hermes-fleet for the default home ~/.hermes.
func profileProject(fsys fs.FS, dir, abs string) string {
	if b, err := fs.ReadFile(fsys, path.Join(dir, "chatlog.json")); err == nil {
		var cfg struct {
			Project string `json:"project"`
		}
		if json.Unmarshal(b, &cfg) == nil && cfg.Project != "" {
			return cfg.Project
		}
	}
	if base := filepath.Base(abs); base != ".hermes" && base != "." && base != string(filepath.Separator) {
		return base + "-fleet"
	}
	return "hermes-fleet"
}
