// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
)

// A project is also named by a readable path under the workspace root (app, app/web, ../lib): projectpath_words.md has
// the words. The roots are slash paths of one host; the shell hands in the root cache it read, these decide.

// ProjectRoot is one repository root the store knows, the project key there and the key's first alias.
type ProjectRoot struct{ Root, Key, Alias string }

// under says whether p lies strictly under dir, and the rest of p below it.
func under(dir, p string) (string, bool) {
	dir, p = path.Clean(dir), path.Clean(p)
	if path.IsAbs(dir) != path.IsAbs(p) || dir == p {
		return "", false
	}
	switch {
	case dir == "/":
		return p[1:], true
	case dir == ".":
		return p, p != ".." && !strings.HasPrefix(p, "../")
	case strings.HasPrefix(p, dir+"/"):
		return p[len(dir)+1:], true
	}
	return "", false
}

// ProjectBestRootIn is the roots, the key to find and the folder the root must lie in ("": anywhere).
type ProjectBestRootIn struct {
	Roots    []ProjectRoot
	Key, Dir string
}

// ProjectBestRootOut is the root that names the key.
type ProjectBestRootOut struct {
	Root  ProjectRoot
	Found bool
}

// ProjectBestRoot is the root that names a key among the roots inside Dir: the one whose folder is the key's first
// alias, else the shortest path, else the first by name (clones and worktrees share a key).
func ProjectBestRoot(in ProjectBestRootIn) ProjectBestRootOut {
	rank := func(r ProjectRoot) int {
		if r.Alias != "" && path.Base(r.Root) == r.Alias {
			return 0
		}
		return 1
	}
	var best ProjectRoot
	found := false
	for _, r := range in.Roots {
		if r.Key != in.Key {
			continue
		}
		if _, ok := under(in.Dir, r.Root); in.Dir != "" && !ok {
			continue
		}
		if !found || cmp.Or(cmp.Compare(rank(r), rank(best)), cmp.Compare(len(r.Root), len(best.Root)), cmp.Compare(r.Root, best.Root)) < 0 {
			best, found = r, true
		}
	}
	return ProjectBestRootOut{Root: best, Found: found}
}

// ProjectWorkspaceIn is the root cache, the reading project's key and the root the request came from ("": none).
type ProjectWorkspaceIn struct {
	Roots   []ProjectRoot
	Reader  string
	ReqRoot string
}

// ProjectWorkspaceOut is the workspace: the parent of the reader's root; "" when the cache does not hold that root.
type ProjectWorkspaceOut struct{ Ws string }

// ProjectWorkspace gives the workspace: the root the request came from when the cache says it is the reader's; else
// the cache's best root of the reader.
func ProjectWorkspace(in ProjectWorkspaceIn) ProjectWorkspaceOut {
	if r := in.ReqRoot; r != "" && slices.ContainsFunc(in.Roots, func(x ProjectRoot) bool { return x.Root == r && x.Key == in.Reader }) {
		return ProjectWorkspaceOut{Ws: path.Dir(r)}
	}
	if b := ProjectBestRoot(ProjectBestRootIn{Roots: in.Roots, Key: in.Reader}); b.Found {
		return ProjectWorkspaceOut{Ws: path.Dir(b.Root.Root)}
	}
	return ProjectWorkspaceOut{}
}

// ProjectPathIn is a name to resolve as a path, the workspace ("" none) and the roots.
type ProjectPathIn struct {
	Ws    string
	Roots []ProjectRoot
	Name  string
}

// ProjectPathOut is the key the path gives and the subfolder in it; Found is false when nothing holds it.
type ProjectPathOut struct {
	Key, Sub string
	Found    bool
}

// ProjectPath turns a path into a project key and the subfolder in it. An absolute name is taken as it is (cleaned)
// and any known root may hold it, with or without a workspace; a relative one is joined to the workspace (one leading
// ../ dropped: it is relative to the reader's root, whose parent the workspace is) and only the roots inside the
// workspace may hold it. The longest such root equal to the path or holding it gives the key, the rest is the subfolder.
func ProjectPath(in ProjectPathIn) ProjectPathOut {
	if in.Name == "" {
		return ProjectPathOut{}
	}
	abs, within := path.Clean(in.Name), ""
	if !path.IsAbs(in.Name) {
		if in.Ws == "" {
			return ProjectPathOut{}
		}
		abs, within = path.Join(in.Ws, strings.TrimPrefix(in.Name, "../")), in.Ws
		if _, ok := under(in.Ws, abs); !ok {
			return ProjectPathOut{}
		}
	}
	var best ProjectRoot
	for _, r := range in.Roots {
		inWs := true
		if within != "" {
			_, inWs = under(within, r.Root)
		}
		_, holds := under(r.Root, abs)
		if inWs && (abs == r.Root || holds) && len(r.Root) > len(best.Root) {
			best = r
		}
	}
	if best.Root == "" {
		return ProjectPathOut{}
	}
	sub := ""
	if abs != best.Root {
		sub, _ = under(best.Root, abs)
	}
	return ProjectPathOut{Key: best.Key, Sub: sub, Found: true}
}

// ProjectNoPathOut is the text of the refusal of a path that names no known project.
type ProjectNoPathOut struct{ Msg string }

// ProjectNoPath says why a path names no known project: every known root for an absolute path; else the known paths
// under the workspace, or why there are none.
func ProjectNoPath(in ProjectPathIn) ProjectNoPathOut {
	switch {
	case path.IsAbs(in.Name):
		return ProjectNoPathOut{Msg: fmt.Sprintf("%q is a path no known repository root is or holds; the known roots: %s", in.Name, allRoots(in.Roots))}
	case in.Ws == "":
		return ProjectNoPathOut{Msg: fmt.Sprintf("%q is a path, and no workspace is known: the reading project's root is not in the root cache (a hook, a chatlog command or its MCP server run in it records it); name the project by alias or sha", in.Name)}
	}
	return ProjectNoPathOut{Msg: fmt.Sprintf("%q names no project under the workspace %s; known: %s", in.Name, in.Ws, knownPaths(in.Ws, in.Roots))}
}

// knownPaths is the paths of the roots inside the workspace, sorted, each once, at most ProjectListMax and a count of the rest.
func knownPaths(ws string, roots []ProjectRoot) string {
	var out []string
	for _, r := range roots {
		if rel, ok := under(ws, r.Root); ok {
			out = append(out, rel)
		}
	}
	slices.Sort(out)
	return ProjectListCapped(slices.Compact(out))
}

// allRoots is every known root as it is stored, sorted, each once, at most ProjectListMax and a count of the rest.
func allRoots(roots []ProjectRoot) string {
	var out []string
	for _, r := range roots {
		out = append(out, r.Root)
	}
	slices.Sort(out)
	if out = slices.Compact(out); len(out) == 0 {
		return "none"
	}
	return ProjectListCapped(out)
}

// ProjectRootLabelIn is a key and subfolder to label by the key's root inside the workspace.
type ProjectRootLabelIn struct {
	Ws       string
	Roots    []ProjectRoot
	Key, Sub string
}

// ProjectRootLabelOut is the label; Found is false when no root of the key lies in the workspace.
type ProjectRootLabelOut struct {
	Label string
	Found bool
}

// ProjectRootLabel is the root's path inside the reader's workspace, then /<subfolder> when there is one.
func ProjectRootLabel(in ProjectRootLabelIn) ProjectRootLabelOut {
	if in.Ws == "" {
		return ProjectRootLabelOut{}
	}
	b := ProjectBestRoot(ProjectBestRootIn{Roots: in.Roots, Key: in.Key, Dir: in.Ws})
	if !b.Found {
		return ProjectRootLabelOut{}
	}
	rel, _ := under(in.Ws, b.Root.Root) // BestRoot kept only roots inside
	return ProjectRootLabelOut{Label: withSub(rel, in.Sub), Found: true}
}

// ProjectAliasLabelIn is a key as people read it (Short), the key's aliases, first given first, and the subfolder.
type ProjectAliasLabelIn struct {
	Short   string
	Aliases []string
	Sub     string
}

// ProjectAliasLabelOut is the label.
type ProjectAliasLabelOut struct{ Label string }

// ProjectAliasLabel is the first alias, else the short key, then /<subfolder> when there is one.
func ProjectAliasLabel(in ProjectAliasLabelIn) ProjectAliasLabelOut {
	l := in.Short
	if len(in.Aliases) > 0 {
		l = in.Aliases[0]
	}
	return ProjectAliasLabelOut{Label: withSub(l, in.Sub)}
}

func withSub(l, sub string) string {
	if sub != "" {
		return l + "/" + sub
	}
	return l
}

// ProjectKnownOut is the known paths as one refusal line.
type ProjectKnownOut struct{ List string }

// ProjectKnown is the paths of the roots inside the workspace, sorted, each once, at most ProjectListMax and a count of
// the rest.
func ProjectKnown(in ProjectPathIn) ProjectKnownOut {
	return ProjectKnownOut{List: knownPaths(in.Ws, in.Roots)}
}
