// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files of this package")

// layerCase is one cell of the two-layer matrix: the global notes' wake keys, the project's own, and what the read and
// the LOADED line must be.
type layerCase struct {
	name            string
	global, project map[string]string
	readAs          string // the project the list is read for
	wantGlobal      List
	wantProject     List
	wantOff         []Off
	wantName        string
	wantLoaded      string
	wantIgnored     []string
}

func TestTheWakeListHasAGlobalThenAProjectLayer(t *testing.T) {
	cases := []layerCase{
		{
			name:       "global only",
			global:     map[string]string{"wake/file/01": "/nowhere/g.md", "wake/prefix/01": "rule/"},
			readAs:     "webshop",
			wantGlobal: List{Files: []string{"/nowhere/g.md"}, Prefixes: []string{"rule/"}},
			wantName:   "webshop",
			wantLoaded: "LOADED global: files=0/1 lines=0 kv rule=1 | project webshop: none; skipped: /nowhere/g.md",
		},
		{
			name:        "project only",
			project:     map[string]string{"wake/step/01": "run the shop tests", "wake/prefix/01": "lesson/"},
			readAs:      "webshop",
			wantProject: List{Prefixes: []string{"lesson/"}, Steps: []string{"run the shop tests"}},
			wantName:    "webshop",
			wantLoaded:  "LOADED global: files=0/0 lines=0 kv  | project webshop: files=0/0 lines=0 kv lesson=1; skipped: none",
		},
		{
			name:        "both, other names",
			global:      map[string]string{"wake/prefix/01": "rule/"},
			project:     map[string]string{"wake/prefix/02": "lesson/"},
			readAs:      "webshop",
			wantGlobal:  List{Prefixes: []string{"rule/"}},
			wantProject: List{Prefixes: []string{"lesson/"}},
			wantName:    "webshop",
			wantLoaded:  "LOADED global: files=0/0 lines=0 kv rule=1 | project webshop: files=0/0 lines=0 kv lesson=1; skipped: none",
		},
		{
			name:        "same name is an addition, global first",
			global:      map[string]string{"wake/step/01": "think in pipes"},
			project:     map[string]string{"wake/step/01": "run the shop tests"},
			readAs:      "webshop",
			wantGlobal:  List{Steps: []string{"think in pipes"}},
			wantProject: List{Steps: []string{"run the shop tests"}},
			wantName:    "webshop",
			wantLoaded:  "LOADED global: files=0/0 lines=0 kv  | project webshop: files=0/0 lines=0 kv ; skipped: none",
		},
		{
			name:       "off skips the global entry of its name for this project",
			global:     map[string]string{"wake/prefix/01": "rule/", "wake/prefix/02": "lesson/"},
			project:    map[string]string{"wake/prefix/02": " off "},
			readAs:     "webshop",
			wantGlobal: List{Prefixes: []string{"rule/"}},
			wantOff:    []Off{{Name: "prefix/02", Value: "lesson/"}},
			wantName:   "webshop",
			wantLoaded: "LOADED global: files=0/0 lines=0 kv rule=1 | project webshop: none off=1; skipped: none",
		},
		{
			name:       "an off that names no global entry is said, and turns nothing off",
			global:     map[string]string{"wake/prefix/01": "rule/"},
			project:    map[string]string{"wake/prefix/09": "off"},
			readAs:     "webshop",
			wantGlobal: List{Prefixes: []string{"rule/"}},
			wantOff:    []Off{{Name: "prefix/09"}},
			wantName:   "webshop",
			wantLoaded: "LOADED global: files=0/0 lines=0 kv rule=1 | project webshop: none off=1; skipped: none",
		},
		{
			name:        "a project key of no list kind is said, not loaded",
			project:     map[string]string{"wake/files/01": "a typo", "wake/step/01": "shop"},
			readAs:      "webshop",
			wantProject: List{Steps: []string{"shop"}},
			wantName:    "webshop",
			wantIgnored: []string{"files/01"},
			wantLoaded:  "LOADED global: files=0/0 lines=0 kv  | project webshop: files=0/0 lines=0 kv  ignored=1; skipped: none",
		},
		{
			name:       "OFF in capitals is a value, not the switch",
			global:     map[string]string{"wake/step/01": "think"},
			project:    map[string]string{"wake/step/01": "OFF"},
			readAs:     "webshop",
			wantGlobal: List{Steps: []string{"think"}}, wantProject: List{Steps: []string{"OFF"}},
			wantName:   "webshop",
			wantLoaded: "LOADED global: files=0/0 lines=0 kv  | project webshop: files=0/0 lines=0 kv ; skipped: none",
		},
		{
			name:       "another project's keys and the global project read only the global layer",
			global:     map[string]string{"wake/step/01": "think"},
			project:    map[string]string{"wake/step/01": "off"},
			readAs:     "global",
			wantGlobal: List{Steps: []string{"think"}},
			wantLoaded: "LOADED global: files=0/0 lines=0 kv  | project (none): none; skipped: none",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := listStore(t)
			put(t, st, "global", map[string]string{"rule/a": "a rule", "wake/core": "not a kind: no entry"}, nil)
			put(t, st, "webshop", map[string]string{"lesson/b": "a lesson", "wake/file/00": " "}, nil) // an empty value: no entry, no off
			if c.global != nil {
				put(t, st, "global", c.global, nil)
			}
			if c.project != nil {
				put(t, st, "webshop", c.project, nil)
			}
			put(t, st, "other", map[string]string{"wake/step/05": "another project's own"}, nil)
			l, err := ReadList(context.Background(), ReadListIn{Store: st, Project: c.readAs})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(l.Global, c.wantGlobal) || !reflect.DeepEqual(l.Project, c.wantProject) || !reflect.DeepEqual(l.Off, c.wantOff) || l.Name != c.wantName || !reflect.DeepEqual(l.Ignored, c.wantIgnored) {
				t.Fatalf("read %+v\nwant global %+v project %+v off %+v name %q", l, c.wantGlobal, c.wantProject, c.wantOff, c.wantName)
			}
			r, err := Build(context.Background(), st, BuildIn{Project: c.readAs, Layered: &l, Home: "/nohome", Pwd: "/w", Now: time.Now()})
			if err != nil {
				t.Fatal(err)
			}
			if got := r.Loaded(); got != c.wantLoaded {
				t.Fatalf("LOADED\n got %s\nwant %s", got, c.wantLoaded)
			}
			content := r.Content()
			gi, pi := strings.Index(content, "== GLOBAL"), strings.Index(content, "== PROJECT ")
			if gi != 0 || pi < 0 {
				t.Fatalf("the dump is == GLOBAL first, then == PROJECT:\n%s", content)
			}
		})
	}
}

// A file both layers list is read once, in the global layer: the project layer does not count it again.
func TestAFileBothLayersListIsReadOnceInTheGlobalLayer(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.md")
	if err := os.WriteFile(f, []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := listStore(t)
	put(t, st, "global", map[string]string{"wake/file/01": f}, nil)
	put(t, st, "webshop", map[string]string{"wake/file/01": f}, nil)
	l, err := ReadList(context.Background(), ReadListIn{Store: st, Project: "webshop"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Build(context.Background(), st, BuildIn{Project: "webshop", Layered: &l, Home: dir, Pwd: dir, Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Loaded(); got != "LOADED global: files=1/1 lines=2 kv  | project webshop: files=0/0 lines=0 kv ; skipped: none" || !strings.Contains(r.Content(), "== PROJECT webshop: this project's own wake/ keys\n=== ALSO GLOBAL "+f+" (read once") {
		t.Fatalf("%s\n%s", got, r.Content())
	}
	if r.Project.Files[0].Content != "" || !strings.Contains(r.Content(), "=== FILE "+f+" (2 lines)") {
		t.Fatalf("read once, in the global layer:\n%s", r.Content())
	}
}

// The dump of the two layers, as a session reads it: the golden is testdata/layers.golden (go test -run Golden -update
// rewrites it).
func TestTheTwoLayerDumpGolden(t *testing.T) {
	st := listStore(t)
	put(t, st, "global", map[string]string{
		"rule/think": "think in pipes", "wake/prefix/01": "rule/", "wake/file/01": "/nowhere/shared.md",
		"wake/step/01": "on demand: kv_search the nouns", "wake/step/02": "a step every project shares",
	}, nil)
	put(t, st, "webshop", map[string]string{
		"lesson/cart": "the cart lesson", "wake/prefix/01": "lesson/", "wake/step/01": "run the shop tests",
		"wake/step/02": OffValue, "wake/file/07": OffValue,
	}, nil)
	l, err := ReadList(context.Background(), ReadListIn{Store: st, Project: "webshop"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Build(context.Background(), st, BuildIn{Project: "webshop", Layered: &l, Home: "/nohome", Pwd: "/w", Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	got := "--- Content\n" + r.Content() + "--- Loaded\n" + r.Loaded() + "\n--- Outline\n" + r.Outline("example")
	p := filepath.Join("testdata", "layers.golden")
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("the dump differs from %s (go test -run Golden -update rewrites it):\n%s", p, got)
	}
}

// A list file is one layer: its layer line, its off lines, and the keys it writes under each prefix.
func TestAListFileSaysItsLayerAndItsOffs(t *testing.T) {
	f, err := ReadListFile(strings.NewReader("# shop\nlayer project\nprefix lesson/\nstep run the shop tests\noff file/06\noff step/02\n"))
	if err != nil {
		t.Fatal(err)
	}
	if f.Layer != LayerProject || strings.Join(f.Off, "|") != "file/06|step/02" || f.List.Prefixes[0] != "lesson/" || f.List.Steps[0] != "run the shop tests" {
		t.Fatalf("%+v", f)
	}
	set, err := f.LayerKeys(ProjectListPrefix)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"wake/prefix/01": "lesson/", "wake/step/01": "run the shop tests", "wake/file/06": OffValue, "wake/step/02": OffValue}
	if !reflect.DeepEqual(set, want) {
		t.Fatalf("%v", set)
	}
	if _, err := (ListFile{List: List{Steps: []string{"a"}}, Off: []string{"step/01"}}).LayerKeys(ProjectListPrefix); err == nil {
		t.Fatal("an off the file's own entries number too is refused")
	}
	for in, want := range map[string]string{
		"layer global\nlayer project\n": "line 2",
		"layer both\n":                  "line 1",
		"step a\noff nothing\n":         "line 2",
		"off rule/01\n":                 "line 1",
		"off file/\n":                   "line 1",
		"layer project\nbogus x\n":      "line 2",
	} {
		if _, err := ReadListFile(strings.NewReader(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want an error naming %s", in, err, want)
		}
	}
}

// A project layer's replace deletes the project's own old keys and never a global one.
func TestAProjectLayerReplaceNeverDeletesAGlobalKey(t *testing.T) {
	st := listStore(t)
	put(t, st, "global", map[string]string{"wake/step/01": "global one", "wake/step/02": "global two"}, nil)
	put(t, st, "webshop", map[string]string{"wake/step/01": "old shop", "wake/step/03": "old shop three"}, nil)
	plan, err := PlanReplaceLayer(context.Background(), PlanIn{Store: st, Project: "webshop", Set: List{Steps: []string{"new shop"}}.KeysUnder(ProjectListPrefix)})
	if err != nil || plan.Project != "webshop" || strings.Join(plan.Del, "|") != "wake/step/03" {
		t.Fatalf("%+v %v", plan, err)
	}
	if _, err := st.KVWritePlan(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	l, err := ReadList(context.Background(), ReadListIn{Store: st, Project: "webshop"})
	if err != nil || strings.Join(l.Global.Steps, "|") != "global one|global two" || strings.Join(l.Project.Steps, "|") != "new shop" {
		t.Fatalf("%+v %v", l, err)
	}
}
