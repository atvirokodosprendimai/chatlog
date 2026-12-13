// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"errors"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store/domain"
)

// The shell keeps the store's error types around the domain's decisions (internal/store/domain has the rows of the
// decisions themselves): these rows pin the texts and the sentinels callers match on.
func TestDecideProjectMapsTheVerdictToTheStoreErrors(t *testing.T) {
	pathErr := errors.New("the lookup's own refusal")
	keyB := "b0b0b0b" + strings.Repeat("0", 31) + "b2"
	for _, c := range []struct {
		name    string
		typed   string
		in      resolveIn
		wantKey string
		wantErr string // the whole text; "" for no error
		is      []error
		isNot   []error
	}{
		{name: "a key", typed: "app", in: resolveIn{AliasKey: keyB}, wantKey: keyB},
		{name: "a plain refusal", typed: " ", is: []error{ErrRefused}, isNot: []error{ErrUnknownProject},
			wantErr: "refused: a project name is empty: the MCP server sends its own, so restart a session that began before projects existed"},
		{name: "an unknown project", typed: "nosuch", in: resolveIn{Aliases: []string{"app"}}, is: []error{ErrUnknownProject, ErrRefused},
			wantErr: `refused: unknown project: "nosuch" names no project: no alias, key or path this store knows; aliases: app (chatlog project ls); name one of them, a path under a known root, or run from the project's directory`},
		{name: "the path lookup's refusal comes back as it was", typed: "nosuch/x", in: resolveIn{PathErr: pathErr}, is: []error{pathErr}, wantErr: "the lookup's own refusal"},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := c.in
			in.Name = classifyProject(c.typed)
			out, err := decideProject(in)
			if out.Key != c.wantKey {
				t.Errorf("key %q, want %q", out.Key, c.wantKey)
			}
			switch {
			case c.wantErr == "" && err != nil:
				t.Errorf("error %v, want none", err)
			case c.wantErr != "" && (err == nil || err.Error() != c.wantErr):
				t.Errorf("error %v, want %q", err, c.wantErr)
			}
			for _, e := range c.is {
				if !errors.Is(err, e) {
					t.Errorf("%v is not %v", err, e)
				}
			}
			for _, e := range c.isNot {
				if errors.Is(err, e) {
					t.Errorf("%v is %v", err, e)
				}
			}
		})
	}
}

// The domain cannot import internal/project, so it keeps its own copy of the sha rule, and its own spelling of the
// two scopes: these rows keep the copies equal to the originals.
func TestDomainRulesAgreeWithTheStore(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
	}{
		{"a whole sha", strings.Repeat("a1", 20)},
		{"a sha-256 root", strings.Repeat("a1", 32)},
		{"39 digits", strings.Repeat("a", 39)},
		{"capitals", strings.Repeat("A1", 20)},
		{"a path key", "path:/srv/x"},
		{"empty", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got, want := domain.ProjectIsSha(c.in), project.IsSha(c.in); got != want {
				t.Errorf("domain.ProjectIsSha(%q) = %v, project.IsSha = %v", c.in, got, want)
			}
		})
	}
	if domain.ProjectAll != AllProjects || domain.ProjectGlobal != GlobalProject {
		t.Errorf("scopes: domain %q %q, store %q %q", domain.ProjectAll, domain.ProjectGlobal, AllProjects, GlobalProject)
	}
}
