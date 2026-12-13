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

// FindIn names a Hermes home (HERMES_HOME) or a state.db file, by any name; FS is the file system rooted at "/", nil the
// real one. An empty Home names nothing (never the current directory). Suffix is added to a profile's own name to make
// its project (the agent_suffix role; "" none).
type FindIn struct {
	Home   string
	FS     fs.FS
	Suffix string
}

// Find lists the state.db files of a home: its own and each profile's (profiles/<name>/state.db), those that exist; a
// regular file named directly is itself the one.
func Find(in FindIn) []DB {
	if in.Home == "" {
		return nil
	}
	home, err := filepath.Abs(in.Home)
	if err != nil {
		return nil
	}
	fsys := in.FS
	if fsys == nil {
		fsys = os.DirFS("/")
	}
	rel := func(p string) string { return strings.TrimPrefix(filepath.ToSlash(p), "/") }
	fi, err := fs.Stat(fsys, rel(home))
	switch {
	case err != nil:
		return nil
	case fi.Mode().IsRegular():
		dir := filepath.Dir(home)
		return []DB{{Path: home, Home: dir, Project: profileProject(fsys, rel(dir), dir, in.Suffix)}}
	}
	var out []DB
	if fi, err := fs.Stat(fsys, rel(filepath.Join(home, "state.db"))); err == nil && fi.Mode().IsRegular() {
		out = append(out, DB{Path: filepath.Join(home, "state.db"), Home: home, Project: profileProject(fsys, rel(home), home, in.Suffix)})
	}
	found, _ := fs.Glob(fsys, path.Join(globEscape(rel(home)), "profiles/*/state.db"))
	for _, f := range found {
		abs := filepath.FromSlash("/" + path.Dir(f))
		out = append(out, DB{Path: filepath.Join(abs, "state.db"), Home: abs, Project: profileProject(fsys, path.Dir(f), abs, in.Suffix)})
	}
	return out
}

// globEscape quotes the glob characters of a literal path.
func globEscape(p string) string {
	var b strings.Builder
	for _, r := range p {
		if strings.ContainsRune(`*?[\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// profileProject is the project the Hermes provider writes this profile's notes under, the rule its initialize() keeps
// (packaging/hermes-plugin/chatlog/__init__.py; a change there changes this): $HERMES_HOME/chatlog.json "project", else
// the profile's name and suffix, hermes and suffix for the default home ~/.hermes.
func profileProject(fsys fs.FS, dir, abs, suffix string) string {
	if b, err := fs.ReadFile(fsys, path.Join(dir, "chatlog.json")); err == nil {
		var cfg struct {
			Project string `json:"project"`
		}
		if json.Unmarshal(b, &cfg) == nil && cfg.Project != "" {
			return cfg.Project
		}
	}
	if base := filepath.Base(abs); base != ".hermes" && base != "." && base != string(filepath.Separator) {
		return base + suffix
	}
	return "hermes" + suffix
}
