// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"fmt"

	"github.com/atvirokodosprendimai/chatlog/internal/store/domain"
)

// The one strict resolver of a project a caller names (projectresolve_words.md): the store reads the facts a name's
// form needs, and domain.ProjectDecide, pure, turns the name and those facts into a key or a refusal; this file maps
// the refusal to the store's error types.

// projectForm is what a project name looks like before the store is asked anything about it.
type projectForm = domain.ProjectForm

const (
	formEmpty = domain.ProjectFormEmpty // nothing: refused
	formScope = domain.ProjectFormScope // "*" or global: as given
	formKey   = domain.ProjectFormKey   // a whole root-commit sha or a "path:" key: as given
	formPath  = domain.ProjectFormPath  // holds '/': a path, or an old name's head and a subfolder
	formHex   = domain.ProjectFormHex   // 4 to 64 hex digits that are no whole sha: a short sha
	formWord  = domain.ProjectFormWord  // anything else: an old literal project, the caller's own, or nothing
)

// projectName is a name as a caller typed it: Name trimmed and without its brackets (an alias is looked up so), Word
// the same lowered when that makes it all hex (a short sha typed in capitals), and its form.
type projectName = domain.ProjectClassifyOut

// classifyProject reads a name's form from the name alone.
func classifyProject(name string) projectName {
	return domain.ProjectClassify(domain.ProjectClassifyIn{Name: name})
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

// decideProject is the decision of ResolveProject: the domain T decides, the refusal it names becomes an error.
func decideProject(in resolveIn) (resolveOut, error) {
	out := domain.ProjectDecide(domain.ProjectDecideIn{Name: in.Name, AliasKey: in.AliasKey, Prefix: in.Prefix, PathKey: in.PathKey,
		PathFound: in.PathFound, PathFailed: in.PathErr != nil, Known: in.Known, Own: in.Own, Aliases: in.Aliases})
	switch out.Verdict {
	case domain.ProjectRefused:
		return resolveOut{}, refuse("%s", out.Msg)
	case domain.ProjectUnknown:
		return resolveOut{}, unknownProject("%s", out.Msg)
	case domain.ProjectPathFailed:
		return resolveOut{}, in.PathErr
	}
	return resolveOut{Key: out.Key}, nil
}

// unknownProject is a refusal of a name that names no project: it wraps ErrUnknownProject (and so ErrRefused).
func unknownProject(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrUnknownProject}, a...)...)
}
