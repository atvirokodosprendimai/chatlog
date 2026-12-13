// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"regexp"
	"strings"
)

// The project name rules of the store (projectresolve_words.md): what a name looks like, what a name resolves to once
// the shell has read the facts its form needs, and the label forms of a stored o_project. The shell reads the facts
// (aliases, known keys, roots) and maps the verdict to its error types; nothing here reads a store.

// ProjectAll and ProjectGlobal are the two scopes a project name can be: every project, and the notes shared by all.
const (
	ProjectAll    = "*"
	ProjectGlobal = "global"
)

// ProjectListMax is how many known paths (or aliases) a refusal lists.
const ProjectListMax = 20

var (
	projectShaRE   = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
	projectAliasRE = regexp.MustCompile(`^[^\s\[\]*/:]{1,64}$`)
	projectHexRE   = regexp.MustCompile(`^[0-9a-f]{4,64}$`)
)

// ProjectIsSha says whether s is a whole root commit sha (40 hex digits, or 64 for a sha-256 repository).
func ProjectIsSha(s string) bool { return projectShaRE.MatchString(s) }

// ProjectIsHex says whether s is 4 to 64 lower-case hex digits: a whole or a short sha.
func ProjectIsHex(s string) bool { return projectHexRE.MatchString(s) }

// ProjectForm is what a project name looks like before the store is asked anything about it.
type ProjectForm int

// The forms, in the order ProjectClassify tests them.
const (
	ProjectFormEmpty ProjectForm = iota // nothing: refused
	ProjectFormScope                    // "*" or global: as given
	ProjectFormKey                      // a whole root-commit sha or a "path:" key: as given
	ProjectFormPath                     // holds '/': a path, or an old name's head and a subfolder
	ProjectFormHex                      // 4 to 64 hex digits that are no whole sha: a short sha
	ProjectFormWord                     // anything else: an old literal project, the caller's own, or nothing
)

// ProjectClassifyIn is a name as a caller typed it.
type ProjectClassifyIn struct{ Name string }

// ProjectClassifyOut is the name trimmed and without its brackets (an alias is looked up so), Word the same lowered
// when that makes it all hex (a short sha typed in capitals), and the form.
type ProjectClassifyOut struct {
	Name, Word string
	Form       ProjectForm
}

// ProjectClassify reads a name's form from the name alone.
func ProjectClassify(in ProjectClassifyIn) ProjectClassifyOut {
	name := strings.TrimSpace(in.Name)
	if n, ok := strings.CutPrefix(name, "["); ok {
		name = strings.TrimSpace(strings.TrimSuffix(n, "]")) // [ 526abcd ] reads as 526abcd
	}
	n := ProjectClassifyOut{Name: name, Word: name}
	if l := strings.ToLower(name); l != name && projectHexRE.MatchString(l) {
		n.Word = l
	}
	switch {
	case name == "":
		n.Form = ProjectFormEmpty
	case name == ProjectAll || name == ProjectGlobal:
		n.Form = ProjectFormScope
	case ProjectIsSha(n.Word) || strings.HasPrefix(name, "path:"):
		n.Form = ProjectFormKey
	case strings.Contains(name, "/"):
		n.Form = ProjectFormPath
	case projectHexRE.MatchString(n.Word):
		n.Form = ProjectFormHex
	default:
		n.Form = ProjectFormWord
	}
	return n
}

// ProjectVerdict is how a decision ended.
type ProjectVerdict int

// The verdicts of ProjectDecide.
const (
	ProjectResolved   ProjectVerdict = iota // Key is the project
	ProjectRefused                          // a plain refusal, Msg says why
	ProjectUnknown                          // a name that names no project, Msg says why
	ProjectPathFailed                       // the refusal the path lookup gave, as it gave it
)

// ProjectDecideIn is a classified name and the facts the store read for it; each form reads only its own.
type ProjectDecideIn struct {
	Name       ProjectClassifyOut
	AliasKey   string   // the key the alias Name stands for, "" when no alias is spelled so
	Prefix     []string // ProjectFormHex: the whole-sha keys the store knows that start with Word
	PathKey    string   // ProjectFormPath: the key the path lookup found
	PathFound  bool     // ProjectFormPath: it found one
	PathFailed bool     // ProjectFormPath: the lookup refused
	Known      bool     // Word is a project key the store has seen
	Own        string   // the caller's own default project
	Aliases    []string // every alias the store knows, for the refusal
}

// ProjectDecideOut is the key a name resolves to, or the verdict and the text of a refusal.
type ProjectDecideOut struct {
	Key     string
	Verdict ProjectVerdict
	Msg     string
}

// ProjectDecide is the decision of ResolveProject, in the order projectresolve_words.md states it.
func ProjectDecide(in ProjectDecideIn) ProjectDecideOut {
	n := in.Name
	own := in.Own != "" && (n.Word == in.Own || n.Name == in.Own) // the caller's own default, as typed or in lower case
	refused := func(msg string) ProjectDecideOut { return ProjectDecideOut{Verdict: ProjectRefused, Msg: msg} }
	unknown := func(msg string) ProjectDecideOut { return ProjectDecideOut{Verdict: ProjectUnknown, Msg: msg} }
	switch {
	case n.Form == ProjectFormEmpty:
		return refused("a project name is empty: the MCP server sends its own, so restart a session that began before projects existed")
	case n.Form == ProjectFormScope:
		return ProjectDecideOut{Key: n.Name}
	case in.AliasKey != "":
		return ProjectDecideOut{Key: in.AliasKey}
	case n.Form == ProjectFormKey && strings.HasPrefix(n.Word, "path:") && !in.Known && !own:
		return unknown(fmt.Sprintf("%q is a path: key no project of this store has; name the project by alias, sha or path, or run from its directory", n.Name))
	case n.Form == ProjectFormKey:
		return ProjectDecideOut{Key: n.Word}
	case n.Form == ProjectFormPath && in.PathFound:
		return ProjectDecideOut{Key: in.PathKey} // a root that holds the path beats an old literal spelled with '/'
	case in.Known:
		return ProjectDecideOut{Key: n.Word} // an old literal, also one spelled in hex that is the start of other shas
	case n.Form == ProjectFormHex && len(in.Prefix) == 1:
		return ProjectDecideOut{Key: in.Prefix[0]} // a short sha beats an own literal spelled the same (CHATLOG_PROJECT=526abcd)
	case n.Form == ProjectFormHex && len(in.Prefix) > 1:
		return refused(fmt.Sprintf("%s is the start of %d projects: give more of the sha, or an alias", n.Word, len(in.Prefix)))
	case own:
		return ProjectDecideOut{Key: in.Own}
	case n.Form == ProjectFormPath && in.PathFailed:
		return ProjectDecideOut{Verdict: ProjectPathFailed}
	case n.Form == ProjectFormPath:
		return unknown(fmt.Sprintf("%q is a path that names no project this store knows", n.Name))
	}
	aliases := "none"
	if len(in.Aliases) > 0 {
		aliases = ProjectListCapped(in.Aliases)
	}
	return unknown(fmt.Sprintf("%q names no project: no alias, key or path this store knows; aliases: %s (chatlog project ls); name one of them, a path under a known root, or run from the project's directory", n.Name, aliases))
}

// ProjectListCapped joins items with ", ": the first ProjectListMax, then how many more there are.
func ProjectListCapped(items []string) string {
	if len(items) > ProjectListMax {
		return strings.Join(items[:ProjectListMax], ", ") + fmt.Sprintf(" and %d more", len(items)-ProjectListMax)
	}
	return strings.Join(items, ", ")
}

// ProjectAliasIn is a name offered as an alias.
type ProjectAliasIn struct{ Name string }

// ProjectAliasOut says whether the name can be an alias: it could not be taken for a short sha, a key or a scope.
type ProjectAliasOut struct{ Valid bool }

// ProjectAlias refuses a name that could be taken for something else: a short sha, a key, a scope.
func ProjectAlias(in ProjectAliasIn) ProjectAliasOut {
	n := in.Name
	bad := !projectAliasRE.MatchString(n) || projectHexRE.MatchString(n) || n == ProjectGlobal || strings.HasPrefix(n, "path:")
	return ProjectAliasOut{Valid: !bad}
}

// ProjectPickKind is what ProjectPick chose.
type ProjectPickKind int

// The choices of ProjectPick.
const (
	ProjectPickPath    ProjectPickKind = iota // the folder: PathKey and the subfolder
	ProjectPickName                           // the old name: OldKey and the rest of the name
	ProjectPickTwo                            // two projects: refused, Msg says which
	ProjectPickUnknown                        // a name with a '/' that names no project
	ProjectPickBare                           // a bare word nothing knows: back as typed, not found
)

// ProjectPickIn is what both lookups of a name found: by path (a root under the workspace) and by old name (an alias,
// a short sha or a key the store knows, with the rest of the name after its first '/').
type ProjectPickIn struct {
	Name                string
	Ws                  string
	ByPath, ByName      bool
	PathKey, OldKey     string
	PathShort, OldShort string // the keys as people read them, for the refusal
	Rest                string
}

// ProjectPickOut is the choice, and the text of a refusal.
type ProjectPickOut struct {
	Kind ProjectPickKind
	Msg  string
}

// ProjectPick lets one hit win, two on one project agree, and refuses two on two projects, naming both.
func ProjectPick(in ProjectPickIn) ProjectPickOut {
	switch {
	case in.ByPath && in.ByName && in.PathKey != in.OldKey:
		return ProjectPickOut{Kind: ProjectPickTwo, Msg: fmt.Sprintf("%q names two projects: %s by its name, %s by the folder under the workspace %s; say ../%s for the folder, or the other's sha",
			in.Name, in.OldShort, in.PathShort, in.Ws, in.Name)}
	case in.ByPath:
		return ProjectPickOut{Kind: ProjectPickPath}
	case in.ByName:
		return ProjectPickOut{Kind: ProjectPickName}
	case in.Rest != "":
		return ProjectPickOut{Kind: ProjectPickUnknown}
	}
	return ProjectPickOut{Kind: ProjectPickBare}
}

// ProjectJoinO is the o_project column for a key and a subfolder in it: key/sub, or the key alone.
func ProjectJoinO(key, sub string) string {
	if sub == "" {
		return key
	}
	return key + "/" + sub
}

// ProjectSplitO reads the o_project column back: a whole sha, a / and the subfolder; any other value (every row written
// before subfolders, a "path:" key) is a key alone.
func ProjectSplitO(v string) (key, sub string) {
	if k, rest, ok := strings.Cut(v, "/"); ok && ProjectIsSha(k) {
		return k, rest
	}
	return v, ""
}
