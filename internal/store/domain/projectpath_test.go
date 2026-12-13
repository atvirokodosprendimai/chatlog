// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"strings"
	"testing"
)

var testRoots = []ProjectRoot{
	{Root: "/ws/app", Key: keyA, Alias: "app"},
	{Root: "/ws/app/vendor/lib", Key: keyC},
	{Root: "/srv/other", Key: keyB},
}

// ProjectPath takes an absolute path as it is (cleaned) and matches it against every known root, with or without a
// workspace; a relative one keeps the workspace rule. Made-up roots, no files.
func TestProjectPath(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ProjectPathIn
		want ProjectPathOut
	}{
		{"the root itself", ProjectPathIn{Ws: "/ws", Name: "/ws/app"}, ProjectPathOut{Key: keyA, Found: true}},
		{"a trailing slash", ProjectPathIn{Ws: "/ws", Name: "/ws/app/"}, ProjectPathOut{Key: keyA, Found: true}},
		{"a folder in it", ProjectPathIn{Ws: "/ws", Name: "/ws/app/x/y"}, ProjectPathOut{Key: keyA, Sub: "x/y", Found: true}},
		{"dots cleaned", ProjectPathIn{Ws: "/ws", Name: "/ws/app/x/../y"}, ProjectPathOut{Key: keyA, Sub: "y", Found: true}},
		{"the longest root wins", ProjectPathIn{Ws: "/ws", Name: "/ws/app/vendor/lib/z"}, ProjectPathOut{Key: keyC, Sub: "z", Found: true}},
		{"a root outside the workspace", ProjectPathIn{Ws: "/ws", Name: "/srv/other/sub"}, ProjectPathOut{Key: keyB, Sub: "sub", Found: true}},
		{"no workspace", ProjectPathIn{Name: "/srv/other"}, ProjectPathOut{Key: keyB, Found: true}},
		{"no workspace, a folder", ProjectPathIn{Name: "/ws/app/web"}, ProjectPathOut{Key: keyA, Sub: "web", Found: true}},
		{"a sibling with a longer name", ProjectPathIn{Ws: "/ws", Name: "/ws/app2"}, ProjectPathOut{}},
		{"cleaned out of the root", ProjectPathIn{Ws: "/ws", Name: "/ws/app/../lib"}, ProjectPathOut{}},
		{"no root holds it", ProjectPathIn{Name: "/nowhere"}, ProjectPathOut{}},
		{"relative under the workspace", ProjectPathIn{Ws: "/ws", Name: "app/web"}, ProjectPathOut{Key: keyA, Sub: "web", Found: true}},
		{"../ relative", ProjectPathIn{Ws: "/ws", Name: "../app"}, ProjectPathOut{Key: keyA, Found: true}},
		{"relative, no workspace", ProjectPathIn{Name: "app/web"}, ProjectPathOut{}},
		{"relative never reaches outside the workspace", ProjectPathIn{Ws: "/ws", Name: "../../srv/other"}, ProjectPathOut{}},
		{"relative reaches no root outside the workspace", ProjectPathIn{Ws: "/ws", Name: "../srv/other"}, ProjectPathOut{}},
		{"empty", ProjectPathIn{Ws: "/ws"}, ProjectPathOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := c.in
			in.Roots = testRoots
			if got := ProjectPath(in); got != c.want {
				t.Errorf("ProjectPath(%q) = %+v, want %+v", in.Name, got, c.want)
			}
		})
	}
}

func TestProjectNoPath(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      ProjectPathIn
		noRoots bool
		says    []string
	}{
		{"absolute, no workspace: every root", ProjectPathIn{Name: "/nowhere/x"}, false, []string{`"/nowhere/x"`, "/srv/other", "/ws/app", "/ws/app/vendor/lib"}},
		{"absolute with a workspace: every root", ProjectPathIn{Ws: "/ws", Name: "/nowhere/x"}, false, []string{"/srv/other", "/ws/app"}},
		{"relative, no workspace", ProjectPathIn{Name: "app/x"}, false, []string{"no workspace"}},
		{"relative under the workspace", ProjectPathIn{Ws: "/ws", Name: "nosuch/x"}, false, []string{"/ws", "known: app, app/vendor/lib"}},
		{"absolute, no root at all", ProjectPathIn{Name: "/x"}, true, []string{"the known roots: none"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := c.in
			if !c.noRoots {
				in.Roots = testRoots
			}
			got := ProjectNoPath(in).Msg
			for _, w := range c.says {
				if !strings.Contains(got, w) {
					t.Errorf("%q does not say %q", got, w)
				}
			}
		})
	}
}

func TestProjectKnown(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ProjectPathIn
		want string
	}{
		{"the roots inside the workspace, sorted", ProjectPathIn{Ws: "/ws", Roots: testRoots}, "app, app/vendor/lib"},
		{"no workspace: none is inside", ProjectPathIn{Roots: testRoots}, ""},
		{"each once", ProjectPathIn{Ws: "/ws", Roots: []ProjectRoot{{Root: "/ws/a", Key: keyA}, {Root: "/ws/a", Key: keyB}}}, "a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ProjectKnown(c.in).List; got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestProjectBestRoot(t *testing.T) {
	roots := []ProjectRoot{
		{Root: "/ws/clone-app", Key: keyA, Alias: "app"},
		{Root: "/ws/app", Key: keyA, Alias: "app"},
		{Root: "/ws2/app", Key: keyA, Alias: "app"},
		{Root: "/ws/lib", Key: keyB},
		{Root: "/b/x", Key: keyC},
		{Root: "/a/x", Key: keyC},
	}
	for _, c := range []struct {
		name string
		in   ProjectBestRootIn
		want ProjectBestRootOut
	}{
		{"the folder named as the alias, the shortest", ProjectBestRootIn{Key: keyA}, ProjectBestRootOut{Root: roots[1], Found: true}},
		{"inside a folder", ProjectBestRootIn{Key: keyA, Dir: "/ws2"}, ProjectBestRootOut{Root: roots[2], Found: true}},
		{"no alias: the only root", ProjectBestRootIn{Key: keyB}, ProjectBestRootOut{Root: roots[3], Found: true}},
		{"equal ranks and lengths: the first by name", ProjectBestRootIn{Key: keyC}, ProjectBestRootOut{Root: roots[5], Found: true}},
		{"another key", ProjectBestRootIn{Key: keyN}, ProjectBestRootOut{}},
		{"no root inside the folder", ProjectBestRootIn{Key: keyA, Dir: "/nowhere"}, ProjectBestRootOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := c.in
			in.Roots = roots
			if got := ProjectBestRoot(in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestProjectWorkspace(t *testing.T) {
	roots := []ProjectRoot{
		{Root: "/ws/app", Key: keyA, Alias: "app"},
		{Root: "/ws2/app", Key: keyA, Alias: "app"},
		{Root: "/ws/lib", Key: keyB},
	}
	for _, c := range []struct {
		name string
		in   ProjectWorkspaceIn
		want ProjectWorkspaceOut
	}{
		{"the request's root is the reader's", ProjectWorkspaceIn{Reader: keyA, ReqRoot: "/ws2/app"}, ProjectWorkspaceOut{Ws: "/ws2"}},
		{"the request's root is another project's: the cache's best", ProjectWorkspaceIn{Reader: keyA, ReqRoot: "/ws/lib"}, ProjectWorkspaceOut{Ws: "/ws"}},
		{"no request root", ProjectWorkspaceIn{Reader: keyB}, ProjectWorkspaceOut{Ws: "/ws"}},
		{"a reader the cache does not hold", ProjectWorkspaceIn{Reader: keyN, ReqRoot: "/elsewhere"}, ProjectWorkspaceOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := c.in
			in.Roots = roots
			if got := ProjectWorkspace(in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestProjectRootLabel(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ProjectRootLabelIn
		want ProjectRootLabelOut
	}{
		{"the root's path with a subfolder", ProjectRootLabelIn{Ws: "/ws", Key: keyA, Sub: "web"}, ProjectRootLabelOut{Label: "app/web", Found: true}},
		{"the root's path alone", ProjectRootLabelIn{Ws: "/ws", Key: keyA}, ProjectRootLabelOut{Label: "app", Found: true}},
		{"no workspace", ProjectRootLabelIn{Key: keyA}, ProjectRootLabelOut{}},
		{"a root outside the workspace", ProjectRootLabelIn{Ws: "/ws", Key: keyB}, ProjectRootLabelOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := c.in
			in.Roots = testRoots
			if got := ProjectRootLabel(in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestProjectAliasLabel(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ProjectAliasLabelIn
		want ProjectAliasLabelOut
	}{
		{"the short key", ProjectAliasLabelIn{Short: "[526abcd]"}, ProjectAliasLabelOut{Label: "[526abcd]"}},
		{"the first alias and a subfolder", ProjectAliasLabelIn{Short: "[526abcd]", Aliases: []string{"app", "x"}, Sub: "web"}, ProjectAliasLabelOut{Label: "app/web"}},
		{"the short key and a subfolder", ProjectAliasLabelIn{Short: "[526abcd]", Sub: "web"}, ProjectAliasLabelOut{Label: "[526abcd]/web"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ProjectAliasLabel(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
