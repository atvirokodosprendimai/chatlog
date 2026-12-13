// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// allowedProjectReads are the reads of --project outside projectFlag, by "file function method", each with why it reads
// no word: a new one is a decision, named here.
var allowedProjectReads = map[string]string{
	"wake.go wakeLoadCmd IsSet": "the global layer refuses --project: only whether it was given is read, never its word",
}

// minPackageFiles is the fewest non-test sources the guard must parse: a guard that read nothing would pass.
const minPackageFiles = 20

// TestProjectFlagOneReader is the guard of the one reader of --project: no command of this package reads the flag
// (String, Value or IsSet, with "project" or a name bound to it) outside projectFlag, but for the named exceptions, so
// every project argument a user types reaches the store's one resolver in one shape (a leading ~/ expanded, the word
// otherwise as given). Pure: it parses the package's own non-test sources and runs nothing.
func TestProjectFlagOneReader(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	if len(files) < minPackageFiles {
		t.Fatalf("parsed %d sources, want at least %d: the guard reads the wrong directory", len(files), minPackageFiles)
	}
	got := classifyProjectReads(projectFlagReads(fset, files))
	if got.inReader != 1 {
		t.Errorf("projectFlag's own read found %d time(s), want 1: the guard does not see the reader", got.inReader)
	}
	for k := range allowedProjectReads {
		if got.allowed[k] != 1 {
			t.Errorf("exception %q matched %d read(s), want 1: drop it or name the read again", k, got.allowed[k])
		}
	}
	if len(got.outside) != 0 {
		t.Errorf("--project read outside projectFlag %d time(s): %s", len(got.outside), strings.Join(got.outside, ", "))
	}
}

// TestProjectFlagReadsCaught is the guard's positive control: each bad form, in a made-up source, is caught; projectFlag's
// own read, the named exception and other flags are not.
func TestProjectFlagReadsCaught(t *testing.T) {
	for _, c := range []struct {
		name, file, fn, decl, body string
		outside                    int
	}{
		{"String literal", "x.go", "f", "", `_ = cmd.String("project")`, 1},
		{"Value literal", "x.go", "f", "", `_ = cmd.Value("project")`, 1},
		{"IsSet outside the exception", "x.go", "f", "", `_ = cmd.IsSet("project")`, 1},
		{"IsSet in another function of wake.go", "wake.go", "wakeCmd", "", `_ = cmd.IsSet("project")`, 1},
		{"const", "x.go", "f", `const flagName = "project"`, `_ = cmd.String(flagName)`, 1},
		{"package var", "x.go", "f", `var pf = "project"`, `_ = cmd.Value(pf)`, 1},
		{"local :=", "x.go", "f", "", "name := \"project\"\n_ = cmd.String(name)", 1},
		{"every form at once", "x.go", "f", `const k = "project"`, "_ = cmd.String(\"project\")\n_ = cmd.Value(k)\n_ = cmd.IsSet(\"project\")", 3},
		{"the reader itself", "projectflag.go", "projectFlag", "", `_ = cmd.String("project")`, 0},
		{"the named exception", "wake.go", "wakeLoadCmd", "", `_ = cmd.IsSet("project")`, 0},
		{"other flags", "x.go", "f", `const d = "dir"`, "_ = cmd.String(\"dir\")\n_ = cmd.Value(\"projects\")\n_ = cmd.String(d)", 0},
	} {
		src := "package main\n\n" + c.decl + "\n\nfunc " + c.fn + "(cmd *cli.Command) {\n" + c.body + "\n}\n"
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, c.file, src, 0)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := classifyProjectReads(projectFlagReads(fset, []*ast.File{f})); len(got.outside) != c.outside {
			t.Errorf("%s: %d read(s) outside projectFlag (%v), want %d", c.name, len(got.outside), got.outside, c.outside)
		}
	}
}

// flagRead is one read of --project the guard found: where, in which top-level function of which file, by which method.
type flagRead struct{ pos, file, fn, method string }

// projectReads is the guard's verdict on the reads: how many are projectFlag's own, how many each exception matched,
// and every other one's position.
type projectReads struct {
	inReader int
	allowed  map[string]int
	outside  []string
}

// classifyProjectReads sorts the reads into projectFlag's own (in projectflag.go), the named exceptions, and the rest.
func classifyProjectReads(reads []flagRead) projectReads {
	out := projectReads{allowed: map[string]int{}}
	for _, r := range reads {
		key := r.file + " " + r.fn + " " + r.method
		switch {
		case r.file == "projectflag.go" && r.fn == "projectFlag":
			out.inReader++
		case allowedProjectReads[key] != "":
			out.allowed[key]++
		default:
			out.outside = append(out.outside, r.pos+" "+r.method)
		}
	}
	return out
}

// flagReadMethods are the cli.Command methods that read a flag by its name.
var flagReadMethods = []string{"String", "Value", "IsSet"}

// projectFlagReads is every call X.M(arg) in files where M is a flagReadMethods one and arg is "project" or a name the
// files bind to it, with its top-level function ("" outside one).
func projectFlagReads(fset *token.FileSet, files []*ast.File) []flagRead {
	names := projectNames(files)
	var out []flagRead
	for _, f := range files {
		file := filepath.Base(fset.Position(f.Pos()).Filename)
		for _, d := range f.Decls {
			fn := ""
			if fd, ok := d.(*ast.FuncDecl); ok {
				fn = fd.Name.Name
			}
			ast.Inspect(d, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) != 1 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || !slices.Contains(flagReadMethods, sel.Sel.Name) {
					return true
				}
				id, isIdent := call.Args[0].(*ast.Ident)
				if isProjectLit(call.Args[0]) || isIdent && names[id.Name] {
					out = append(out, flagRead{pos: fset.Position(n.Pos()).String(), file: file, fn: fn, method: sel.Sel.Name})
				}
				return true
			})
		}
	}
	return out
}

// projectNames is every name the files bind to the literal "project" (a const, a var, a :=), in any scope: a read
// through such a name is a read of the flag.
func projectNames(files []*ast.File) map[string]bool {
	names := map[string]bool{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.ValueSpec:
				for i, v := range s.Values {
					if i < len(s.Names) && isProjectLit(v) {
						names[s.Names[i].Name] = true
					}
				}
			case *ast.AssignStmt:
				for i, v := range s.Rhs {
					if len(s.Lhs) != len(s.Rhs) {
						break
					}
					if id, ok := s.Lhs[i].(*ast.Ident); ok && isProjectLit(v) {
						names[id.Name] = true
					}
				}
			}
			return true
		})
	}
	return names
}

// isProjectLit says whether e is the string literal "project".
func isProjectLit(e ast.Expr) bool {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return false
	}
	v, err := strconv.Unquote(lit.Value)
	return err == nil && v == "project"
}

// TestExpandHome: a leading ~/ becomes the home directory; every other word, and any word when the home is unknown,
// is returned as typed (an alias, a key, "*", a path that is not the home's).
func TestExpandHome(t *testing.T) {
	for _, tc := range []struct{ word, home, want string }{
		{"~/fix/x", "/home/u", "/home/u/fix/x"},
		{"~/", "/home/u", "/home/u"},
		{"~", "/home/u", "~"},
		{"~u/x", "/home/u", "~u/x"},
		{"a/~/b", "/home/u", "a/~/b"},
		{"sideproj", "/home/u", "sideproj"},
		{"*", "/home/u", "*"},
		{"", "/home/u", ""},
		{"~/fix/x", "", "~/fix/x"},
	} {
		if got := expandHome(tc.word, tc.home); got != tc.want {
			t.Errorf("expandHome(%q, %q) = %q, want %q", tc.word, tc.home, got, tc.want)
		}
	}
}
