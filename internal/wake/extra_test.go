// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// fakeRunner answers each command by name, as a test says, and records what it was asked.
type fakeRunner struct {
	out   map[string]string
	fail  map[string]bool
	asked []string
}

func (f *fakeRunner) run(_ context.Context, c config.WakeCommand) ([]byte, error) {
	f.asked = append(f.asked, c.Name)
	if f.fail[c.Name] {
		return []byte(f.out[c.Name]), errors.New("exit status 2")
	}
	return []byte(f.out[c.Name]), nil
}

func TestADumpWithNoWakeSectionIsTheListAlone(t *testing.T) {
	st := openStore(t)
	rep := Report{Steps: []string{"call the skill"}}
	x, err := ReadExtras(context.Background(), ExtrasIn{Store: st, Project: "p", Runner: (&fakeRunner{}).run})
	if err != nil {
		t.Fatal(err)
	}
	in := DumpIn{Report: rep, Extras: x}
	if got := DumpText(in); got != rep.Content() {
		t.Fatalf("no wake section: the dump is the list's content as before:\n%q\nwant\n%q", got, rep.Content())
	}
	if in.Loaded() != rep.Loaded() || len(PartsOf(in)) != 0 {
		t.Fatalf("LOADED line and parts as before: %q %v", in.Loaded(), PartsOf(in))
	}
}

func TestADumpCarriesEachCommandAndTheNewestChat(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	var rows []store.Row
	for i, w := range []string{"first", "second", "third"} {
		at := time.Date(2026, 11, 8, 9, i, 0, 0, time.UTC)
		rows = append(rows, store.Row{UUID: "u" + w, Session: "s", Source: "f", Time: at, End: at, Project: "webshop", PKey: "path:/u/webshop", Words: w, Sha: w, Text: "the user said " + w + strings.Repeat(" pad", 4000)})
	}
	if err := st.Apply(ctx, "f", rows, store.Cursor{}); err != nil {
		t.Fatal(err)
	}
	f := &fakeRunner{out: map[string]string{"adr": "governs: x\n", "big": strings.Repeat("line\n", RunMax/5+100), "bad": "half"}, fail: map[string]bool{"bad": true}}
	wc := config.Wake{ChatBytes: 1 << 20, Commands: []config.WakeCommand{{Name: "adr", Argv: []string{"x"}}, {Name: "big", Argv: []string{"x"}}, {Name: "bad", Argv: []string{"x"}}}}
	x, err := ReadExtras(ctx, ExtrasIn{Store: st, Project: "webshop", Wake: wc, Runner: f.run})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.asked, " ") != "adr big bad" {
		t.Fatalf("each command once, in order: %v", f.asked)
	}
	in := DumpIn{Report: Report{Steps: []string{"s"}}, Extras: x}
	got := DumpText(in)
	for _, w := range []string{"=== RUN adr (11 bytes)\ngoverns: x\n", "=== RUN big (", " CUT at 262144 bytes", "=== RUN bad (4 bytes) FAILED: exit status 2\nhalf\n", "=== CHAT (newest", "first", "third"} {
		if !strings.Contains(got, w) {
			t.Fatalf("%q missing from the dump", w)
		}
	}
	if i, j := strings.Index(got, "=== RUN adr"), strings.Index(got, "=== CHAT"); i < 0 || j < i || strings.Index(got, "first") > strings.Index(got, "third") {
		t.Fatal("runs after the list, the chat last, oldest first")
	}
	if l := in.Loaded(); !strings.Contains(l, " runs=2/3 chat=3; skipped: ") {
		t.Fatalf("LOADED counts the parts: %q", l)
	}
	if p := strings.Join(PartsOf(in), "|"); p != "=== RUN adr |=== RUN big |=== RUN bad |=== CHAT " {
		t.Fatalf("parts: %q", p)
	}
	// the chat is 3 x 16 kB; a cap of 1 byte leaves it the floor (30000): the newest one or two stay, the oldest goes
	capped := DumpText(DumpIn{Report: Report{Steps: []string{"s"}}, Extras: x, MaxBytes: 1})
	if !strings.Contains(capped, "said third") || strings.Contains(capped, "said first") || !strings.Contains(capped, "=== chat #") {
		t.Fatalf("the cap keeps the newest chat, cut at an exchange, and drops the oldest:\n%.300s", capped[strings.Index(capped, "=== CHAT"):])
	}
}

func TestDoneTakesAWholeNewDumpAndRefusesTheRest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "w")
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	text := "=== FILE a (1 lines)\nx\n=== RUN adr (2 bytes)\nok\n=== CHAT (newest 0 of 0 bytes fetched, oldest first; nothing older)\n"
	pages, err := Dump(dir, text)
	if err != nil {
		t.Fatal(err)
	}
	m := Manifest{Time: now, Project: "p", Pages: pages, Parts: []string{"=== RUN adr ", "=== CHAT "}}
	if err := WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	ok := DoneIn{Dir: dir, Loaded: "LOADED files=1/1", Now: now.Add(59 * time.Minute)}
	if _, err := CheckDump(ok); err != nil {
		t.Fatalf("a whole dump of 59 minutes: %v", err)
	}
	for _, c := range []struct {
		name string
		in   DoneIn
		want string
		prep func()
	}{
		{"older than an hour", DoneIn{Dir: dir, Loaded: "L", Now: now.Add(61 * time.Minute)}, "DUMP OLDER THAN", nil},
		{"no LOADED line", DoneIn{Dir: dir, Loaded: " ", Now: now}, "LOADED line", nil},
		{"two lines", DoneIn{Dir: dir, Loaded: "L\nM", Now: now}, "LOADED line", nil},
		{"no dump", DoneIn{Dir: filepath.Join(t.TempDir(), "none"), Loaded: "L", Now: now}, "NO DUMP", nil},
		{"a part missing", DoneIn{Dir: dir, Loaded: "L", Now: now}, "DUMP WITHOUT RUN gate", func() {
			WriteManifest(dir, Manifest{Time: now, Project: "p", Pages: pages, Parts: []string{"=== RUN gate "}})
		}},
		{"a page changed", DoneIn{Dir: dir, Loaded: "L", Now: now}, "DUMP NOT WHOLE", func() {
			WriteManifest(dir, m)
			os.WriteFile(pages[0].Path, []byte("short"), 0o600)
		}},
	} {
		if c.prep != nil {
			c.prep()
		}
		if _, err := CheckDump(c.in); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	if set := DoneSet([]string{"b", "a", "b"}, "L"); len(set) != 2 || set["sit/a/done"] != "L" || set["sit/b/done"] != "L" {
		t.Fatalf("one done key a group: %v", set)
	}
}
