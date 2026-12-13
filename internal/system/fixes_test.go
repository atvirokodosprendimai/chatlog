// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package system

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestResolveEdges: a note never leaves a required role with none (it takes the note's role off the prefix instead), a
// key given twice warns and the last is read, an empty text note falls back to the table default.
func TestResolveEdges(t *testing.T) {
	for _, c := range []struct {
		name  string
		in    ResolveIn
		want  map[string]string
		warns int
	}{
		{"note on a required role's default", ResolveIn{Notes: []Note{{Key: "system/hooks", Value: "wake/"}}},
			map[string]string{"hooks": "hook/", "wake": "wake/"}, 1},
		{"key twice", ResolveIn{Notes: []Note{{Key: "system/cursor", Value: "a/"}, {Key: "system/cursor", Value: "b/"}}},
			map[string]string{"cursor": "b/"}, 1},
		{"two required roles swap", ResolveIn{Notes: []Note{{Key: "system/hooks", Value: "wake/"}, {Key: "system/wake", Value: "hook/"}}},
			map[string]string{"hooks": "wake/", "wake": "hook/"}, 0},
	} {
		out := Resolve(c.in)
		for role, want := range c.want {
			if got := out.Roles.Value(role); got != want {
				t.Errorf("%s: %s = %q, want %q", c.name, role, got, want)
			}
		}
		if len(out.Warnings) != c.warns {
			t.Errorf("%s: warnings %q, want %d", c.name, out.Warnings, c.warns)
		}
	}
	r := Resolve(ResolveIn{Notes: []Note{{Key: "system/text/clear-command"}}}).Roles
	if got := r.Text("clear-command", nil); got != "/clear" {
		t.Errorf("an empty text note hides the default: %q", got)
	}
	if got := Defaults().Text("clear-command", nil); got != "/clear" {
		t.Errorf("a text with no note reads the table default: %q", got)
	}
}

// TestCheckEdges: none on a list or pattern kind, any unicode space in a prefix, and a day count that would wrap.
func TestCheckEdges(t *testing.T) {
	for _, c := range []struct {
		r   Role
		v   string
		bad bool
	}{
		{Role{Kind: KindWords}, None, false},
		{Role{Kind: KindPattern}, None, false},
		{Role{Kind: KindPrefix}, "\vq/", true},
		{Role{Kind: KindWord}, "a\fb", true},
		{Role{Kind: KindDuration}, "213504d", true},
		{Role{Kind: KindDuration}, "36500d", false},
	} {
		if err := Check(c.r, c.v); (err != nil) != c.bad {
			t.Errorf("Check(%v, %q) = %v, bad %v", c.r.Kind, c.v, err, c.bad)
		}
	}
}

// TestFillUnknownSorted: the names a caller did not give come back sorted, once.
func TestFillUnknownSorted(t *testing.T) {
	if got := Fill(FillIn{Text: "{zz} {who} {zz}"}).Unknown; !slices.Equal(got, []string{"who", "zz"}) {
		t.Errorf("unknown = %q", got)
	}
}

// TestEveryRoleReadIsInTheTable: every role or text name the code reads by a string literal (roles.Prefix("x"),
// .List, .Word, .Duration, .Pattern, .HasPrefix, .Value, .Text) is a row of the tables, so a typo cannot read as none.
func TestEveryRoleReadIsInTheTable(t *testing.T) {
	known := map[string]bool{}
	for _, r := range RoleTable() {
		known[r.Name] = true
	}
	texts := map[string]bool{}
	for _, x := range TextTable() {
		texts[x.Name] = true
	}
	readers := map[string]bool{"Prefix": true, "List": true, "Word": true, "Duration": true, "Pattern": true, "HasPrefix": true, "Value": true}
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			name, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			isRoles := strings.Contains(strings.ToLower(exprString(sel.X)), "role") || exprString(sel.X) == "r"
			switch {
			case sel.Sel.Name == "Text" && isRoles && !texts[name]:
				t.Errorf("%s: text %q is not in the text table", fset.Position(call.Pos()), name)
			case readers[sel.Sel.Name] && isRoles && !known[name] && !strings.HasPrefix(name, "gate_"):
				t.Errorf("%s: role %q is not in the role table", fset.Position(call.Pos()), name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func exprString(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return exprString(x.X) + "." + x.Sel.Name
	case *ast.CallExpr:
		return exprString(x.Fun) + "()"
	}
	return ""
}
