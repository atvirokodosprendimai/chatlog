// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// readWords parses testdata/islands/words.tsv, the made-up islands' extra words.
func readWords(t *testing.T) IslandWords {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "islands", "words.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w, err := ParseIslandWords(f)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// The fixture is synthetic heads about made-up islands in the shapes the T judges: an island named by its node word, by
// a seen tail, inside a path, by a word of the words file, by a compound, by a case-kept word; a look-alike of that word
// in another case; two islands; a word that only contains a name; a name the words file turns off; none; already
// linked; a counter; a rule; a project's note; a global/ spelling. want.* are the T's output, read by hand.
func TestIslandLinksFixture(t *testing.T) {
	in, err := os.Open(filepath.Join("testdata", "islands", "in.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	var out, sum bytes.Buffer
	if _, err := IslandPlan(IslandPlanIn{Notes: in, Words: readWords(t), Out: &out, Summary: &sum}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		file string
		got  []byte
	}{{"want.jsonl", out.Bytes()}, {"want.summary", sum.Bytes()}} {
		want, err := os.ReadFile(filepath.Join("testdata", "islands", c.file))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(c.got, want) {
			t.Errorf("%s differs:\ngot:\n%s\nwant:\n%s", c.file, c.got, want)
		}
	}
}

func TestIslandLinksWords(t *testing.T) {
	gone := time.Unix(1, 0)
	nodes := []store.KV{
		{Key: "island/alpha", Value: "island node: alpha", Project: "global"},
		{Key: "global/island/beta", Value: "island node: beta", Project: "global"},
		{Key: "island/common", Value: "island node: common", Project: "global"},
		{Key: "island/zeta", Value: "island node: zeta", Project: "global"},
		{Key: "island/alpha/sub", Value: "not a node: a second slash", Project: "global"},
		{Key: "island/foo", Value: "a project's note, not a global node", Project: "demo"},
		{Key: "island/eta", Value: "a deleted node", Project: "global", DeletedAt: &gone},
	}
	words := IslandWords{Words: map[string][]string{"alpha": {"a-l", "=Alfa", "alpi*"}, "zeta": {"-", "zt9"}, "omega": {"om"}}}
	for _, c := range []struct {
		name string
		note store.KV
		want string // the island of the one edge, "" for none
	}{
		{"a name inside a word is no match", store.KV{Key: "lesson/a", Value: "an alphabet and betamax", Project: "global"}, ""},
		{"the node name as a word, any case", store.KV{Key: "known/a", Value: "ALPHA disk low", Project: "global"}, "alpha"},
		{"a words-file word with a hyphen", store.KV{Key: "lesson/a", Value: "the A-L page changed", Project: "global"}, "alpha"},
		{"a case-kept word in its case", store.KV{Key: "lesson/a", Value: "an Alfa query timed out", Project: "global"}, "alpha"},
		{"a case-kept word in another case is no match", store.KV{Key: "lesson/a", Value: "the alfa of the list", Project: "global"}, ""},
		{"a stem", store.KV{Key: "lesson/a", Value: "alpine crawler", Project: "global"}, "alpha"},
		{"a name the words file turns off", store.KV{Key: "lesson/a", Value: "zeta is an ordinary word here", Project: "global"}, ""},
		{"a word of an island whose name is off", store.KV{Key: "lesson/a", Value: "the zt9 job", Project: "global"}, "zeta"},
		{"a words-file island that is no node is ignored", store.KV{Key: "lesson/a", Value: "om job", Project: "global"}, ""},
		{"a global/ node", store.KV{Key: "lesson/a", Value: "beta crawler timed out", Project: "global"}, "beta"},
		{"a project's island key is no node", store.KV{Key: "lesson/a", Value: "see repo foo/docs", Project: "global"}, ""},
		{"a deleted node is no node", store.KV{Key: "lesson/a", Value: "eta crawler stopped", Project: "global"}, ""},
		{"common is never proposed by words", store.KV{Key: "lesson/a", Value: "common config of every island", Project: "global"}, ""},
		{"a name in a path", store.KV{Key: "lesson/a", Value: "see repo alpha/docs/mistakes.md", Project: "global"}, "alpha"},
		{"a global/ spelling of a known note", store.KV{Key: "global/known/a", Value: "seen alpha", Project: "global"}, "alpha"},
		{"a rule is no candidate", store.KV{Key: "rule/a", Value: "seen alpha", Project: "global"}, ""},
		{"a project's note is no candidate", store.KV{Key: "lesson/a", Value: "seen alpha", Project: "demo"}, ""},
		{"a counter is no candidate", store.KV{Key: "lesson/a/sightings", Value: "seen alpha", Project: "global"}, ""},
		{"already linked to common", store.KV{Key: "lesson/a", Value: "seen alpha", Project: "global",
			Out: []store.Edge{{P: "applies_to", O: "island/common"}}}, ""},
		{"two islands", store.KV{Key: "lesson/a", Value: "alpha and beta", Project: "global"}, ""},
	} {
		got := IslandLinks(IslandLinksIn{Notes: append(slices.Clone(nodes), c.note), Words: words})
		if !slices.Equal(got.Islands, []string{"alpha", "beta", "common", "zeta"}) {
			t.Fatalf("%s: islands %v", c.name, got.Islands)
		}
		var want []store.Link
		if c.want != "" {
			// the subject is the global note spelled global/<key>, however the input spelled it
			want = []store.Link{{S: store.GlobalPrefix + strings.TrimPrefix(c.note.Key, store.GlobalPrefix), P: "applies_to", O: "island/" + c.want, By: store.ByMe}}
		}
		if !slices.Equal(got.Links, want) {
			t.Errorf("%s: %+v, want %+v", c.name, got.Links, want)
		}
	}
}

// With no words file a note names an island only by the node's own name.
func TestIslandLinksNoWords(t *testing.T) {
	notes := []store.KV{
		{Key: "island/alpha", Value: "island node: alpha", Project: "global"},
		{Key: "lesson/a", Value: "seen alpha", Project: "global"},
		{Key: "lesson/b", Value: "the a-l page", Project: "global"},
	}
	got := IslandLinks(IslandLinksIn{Notes: notes})
	want := []store.Link{{S: "global/lesson/a", P: "applies_to", O: "island/alpha", By: store.ByMe}}
	if !slices.Equal(got.Links, want) || got.None != 1 {
		t.Fatalf("%+v none=%d, want %+v none=1", got.Links, got.None, want)
	}
}

func TestParseIslandWords(t *testing.T) {
	w, err := ParseIslandWords(strings.NewReader("# a comment\n\nalpha\ta-l =Alfa alp*\nzeta\t-  zt9\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(w.Words["alpha"], []string{"a-l", "=Alfa", "alp*"}) || !slices.Equal(w.Words["zeta"], []string{"-", "zt9"}) || len(w.Words) != 2 {
		t.Fatalf("%+v", w)
	}
	for _, c := range []struct{ in, line string }{
		{"alpha a-l\n", "line 1"},          // no tab
		{"\ta-l\n", "line 1"},              // no island
		{"alpha\t\n", "line 1"},            // no words
		{"ok\tx\nal/pha\tx\n", "line 2"},   // a slash in the island
		{"alpha\t=\n", "line 1"},           // = alone
		{"alpha\t*\n", "line 1"},           // * alone
		{"alpha\ta*b\n", "line 1"},         // * inside a word
		{"alpha\tx\nalpha\ty\n", "line 2"}, // an island twice
	} {
		if _, err := ParseIslandWords(strings.NewReader(c.in)); err == nil || !strings.Contains(err.Error(), c.line) {
			t.Errorf("%q: %v, want a refusal naming %s", c.in, err, c.line)
		}
	}
}

func TestIslandLinksRefusesNotAnArray(t *testing.T) {
	var out, sum bytes.Buffer
	if _, err := IslandPlan(IslandPlanIn{Notes: strings.NewReader(`{"key":"x"}`), Out: &out, Summary: &sum}); err == nil || out.Len() > 0 {
		t.Fatalf("an object is no kv_read answer: %v %q", err, out.String())
	}
}
