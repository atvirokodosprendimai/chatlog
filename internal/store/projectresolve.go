// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"fmt"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/project"
)

// The one strict resolver of a project a caller names (projectresolve_words.md): the store reads the facts a name's
// form needs, and decideProject, pure, turns the name and those facts into a key or a refusal.

// projectForm is what a project name looks like before the store is asked anything about it.
type projectForm int

const (
	formEmpty projectForm = iota // nothing: refused
	formScope                    // "*" or global: as given
	formKey                      // a whole root-commit sha or a "path:" key: as given
	formPath                     // holds '/': a path, or an old name's head and a subfolder
	formHex                      // 4 to 64 hex digits that are no whole sha: a short sha
	formWord                     // anything else: an old literal project, the caller's own, or nothing
)

// projectName is a name as a caller typed it: Name trimmed and without its brackets (an alias is looked up so), Word
// the same lowered when that makes it all hex (a short sha typed in capitals), and its form.
type projectName struct {
	Name, Word string
	Form       projectForm
}

// classifyProject reads a name's form from the name alone.
func classifyProject(name string) projectName {
	name = strings.TrimSpace(name)
	if n, ok := strings.CutPrefix(name, "["); ok {
		name = strings.TrimSpace(strings.TrimSuffix(n, "]")) // [ 526abcd ] reads as 526abcd
	}
	n := projectName{Name: name, Word: name}
	if l := strings.ToLower(name); l != name && hexRE.MatchString(l) {
		n.Word = l
	}
	switch {
	case name == "":
		n.Form = formEmpty
	case name == AllProjects || name == GlobalProject:
		n.Form = formScope
	case project.IsSha(n.Word) || strings.HasPrefix(name, "path:"):
		n.Form = formKey
	case strings.Contains(name, "/"):
		n.Form = formPath
	case hexRE.MatchString(n.Word):
		n.Form = formHex
	default:
		n.Form = formWord
	}
	return n
}

// resolveIn is a name and the facts the store read for it; each form reads only its own.
type resolveIn struct {
	Name      projectName
	AliasKey  string   // the key the alias Name stands for, "" when no alias is spelled so
	Prefix    []string // formHex: the whole-sha keys the store knows that start with Word
	PathKey   string   // formPath: the key projectNamed found
	PathFound bool     // formPath: projectNamed found it
	PathErr   error    // formPath: projectNamed's refusal
	Known     bool     // Word is a project key the store has seen (knownProject)
	Own       string   // the caller's own default project (WithOwn)
	Aliases   []string // every alias the store knows, for the refusal
}

// resolveOut is the key a name resolves to.
type resolveOut struct{ Key string }

// decideProject is the decision of ResolveProject, in the order projectresolve_words.md states it.
func decideProject(in resolveIn) (resolveOut, error) {
	n := in.Name
	own := in.Own != "" && (n.Word == in.Own || n.Name == in.Own) // the caller's own default, as typed or in lower case
	switch {
	case n.Form == formEmpty:
		return resolveOut{}, refuse("a project name is empty: the MCP server sends its own, so restart a session that began before projects existed")
	case n.Form == formScope:
		return resolveOut{Key: n.Name}, nil
	case in.AliasKey != "":
		return resolveOut{Key: in.AliasKey}, nil
	case n.Form == formKey && strings.HasPrefix(n.Word, "path:") && !in.Known && !own:
		return resolveOut{}, unknownProject("%q is a path: key no project of this store has; name the project by alias, sha or path, or run from its directory", n.Name)
	case n.Form == formKey:
		return resolveOut{Key: n.Word}, nil
	case n.Form == formPath && in.PathFound:
		return resolveOut{Key: in.PathKey}, nil // a root that holds the path beats an old literal spelled with '/'
	case in.Known:
		return resolveOut{Key: n.Word}, nil // an old literal, also one spelled in hex that is the start of other shas
	case n.Form == formHex && len(in.Prefix) == 1:
		return resolveOut{Key: in.Prefix[0]}, nil // a short sha beats an own literal spelled the same (CHATLOG_PROJECT=526abcd)
	case n.Form == formHex && len(in.Prefix) > 1:
		return resolveOut{}, refuse("%s is the start of %d projects: give more of the sha, or an alias", n.Word, len(in.Prefix))
	case own:
		return resolveOut{Key: in.Own}, nil
	case n.Form == formPath && in.PathErr != nil:
		return resolveOut{}, in.PathErr
	case n.Form == formPath:
		return resolveOut{}, unknownProject("%q is a path that names no project this store knows", n.Name)
	}
	aliases := "none"
	if len(in.Aliases) > 0 {
		aliases = listCapped(in.Aliases)
	}
	return resolveOut{}, unknownProject("%q names no project: no alias, key or path this store knows; aliases: %s (chatlog project ls); name one of them, a path under a known root, or run from the project's directory", n.Name, aliases)
}

// unknownProject is a refusal of a name that names no project: it wraps ErrUnknownProject (and so ErrRefused).
func unknownProject(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrUnknownProject}, a...)...)
}

// listCapped joins items with ", ": the first knownPathsMax, then how many more there are.
func listCapped(items []string) string {
	if len(items) > knownPathsMax {
		return strings.Join(items[:knownPathsMax], ", ") + fmt.Sprintf(" and %d more", len(items)-knownPathsMax)
	}
	return strings.Join(items, ", ")
}
