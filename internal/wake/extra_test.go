// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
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

func chatStore(t *testing.T, texts ...string) *store.Store {
	t.Helper()
	st := openStore(t)
	var rows []store.Row
	for i, w := range texts {
		at := time.Date(2026, 11, 8, 9, i, 0, 0, time.UTC)
		rows = append(rows, store.Row{UUID: "u" + w[:min(8, len(w))], Session: "s", Source: "f", Time: at, End: at, Project: "webshop", PKey: "path:/u/webshop", Words: w[:min(8, len(w))], Sha: w[:min(8, len(w))], Text: w})
	}
	if err := st.Apply(context.Background(), "f", rows, store.Cursor{}); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestADumpWithNoWakeSectionIsTheListAlone(t *testing.T) {
	st := openStore(t)
	rep := Report{Steps: []string{"call the skill"}}
	x := ReadExtras(context.Background(), ExtrasIn{Store: st, Project: "p", Runner: (&fakeRunner{}).run})
	in := DumpIn{Report: rep, Extras: x}
	if got := DumpText(in); got != rep.Content() {
		t.Fatalf("no wake section: the dump is the list's content as before:\n%q\nwant\n%q", got, rep.Content())
	}
	if c := Compose(in); in.Loaded() != rep.Loaded() || len(c.Parts) != 0 || len(WantParts(config.Wake{})) != 0 {
		t.Fatalf("LOADED line and parts as before: %q %v", in.Loaded(), c.Parts)
	}
}

func TestADumpCarriesEachCommandAndTheNewestChat(t *testing.T) {
	st := chatStore(t, "said first by the user", "said second by the user", "said third by the user")
	f := &fakeRunner{out: map[string]string{"adr": "governs: x\n", "big": strings.Repeat("line\n", RunMax/5+100), "bad": "half"}, fail: map[string]bool{"bad": true}}
	wc := config.Wake{ChatBytes: 1 << 20, Commands: []config.WakeCommand{{Name: "adr", Argv: []string{"x"}}, {Name: "big", Argv: []string{"x"}}, {Name: "bad", Argv: []string{"x"}}}}
	x := ReadExtras(context.Background(), ExtrasIn{Store: st, Project: "webshop", Wake: wc, Runner: f.run})
	if strings.Join(f.asked, " ") != "adr big bad" {
		t.Fatalf("each command once, in order: %v", f.asked)
	}
	in := DumpIn{Report: Report{Steps: []string{"s"}}, Extras: x}
	c := Compose(in)
	got := c.Text
	for _, w := range []string{"=== RUN adr (11 bytes)\ngoverns: x\n", "=== RUN big (", " CUT at 262144 bytes", "=== RUN bad (4 bytes) FAILED: exit status 2\nhalf\n", "=== CHAT (newest", "nothing older)", "said first", "said third"} {
		if !strings.Contains(got, w) {
			t.Fatalf("%q missing from the dump", w)
		}
	}
	if i, j := strings.Index(got, "=== RUN adr"), strings.Index(got, "=== CHAT"); i < 0 || j < i || strings.Index(got, "said first") > strings.Index(got, "said third") {
		t.Fatal("runs after the list, the chat last, oldest first")
	}
	if l := in.Loaded(); !strings.Contains(l, " runs=2/3 chat=3; skipped: ") {
		t.Fatalf("LOADED counts the parts: %q", l)
	}
	want := WantParts(wc)
	if len(c.Parts) != len(want) {
		t.Fatalf("parts %v, want %v", c.Parts, want)
	}
	for i, p := range c.Parts {
		if p.Header != want[i] || !strings.HasPrefix(got[p.At:], p.Header) {
			t.Fatalf("part %d: %+v does not start where it says (want %q)", i, p, want[i])
		}
	}
}

func TestTheCapIsTheWholeDumpAndTheChatGoesFirst(t *testing.T) {
	pad := strings.Repeat(" pad", 4000) // 16 kB an exchange
	st := chatStore(t, "said first"+pad, "said second"+pad, "said third"+pad)
	x := ReadExtras(context.Background(), ExtrasIn{Store: st, Project: "webshop", Wake: config.Wake{ChatBytes: 1 << 20}})
	rep := Report{Steps: []string{strings.Repeat("s", 5000)}}
	full := Compose(DumpIn{Report: rep, Extras: x})
	if full.ChatShown != 3 || full.Cut != "" || strings.Contains(full.Text, "=== CUT by max_bytes") {
		t.Fatalf("uncapped: all 3, nothing said cut: %d %q", full.ChatShown, full.Cut)
	}
	// 45000 bytes: the list (5 kB) and the newest two exchanges fit, the oldest does not
	in := DumpIn{Report: rep, Extras: x, MaxBytes: 45000}
	c := Compose(in)
	chat := c.Text[strings.Index(c.Text, "=== CHAT"):]
	if len(c.Text) > in.MaxBytes || !strings.Contains(chat, "said third") || !strings.Contains(chat, "said second") || strings.Contains(chat, "said first") {
		t.Fatalf("%d bytes over %d, or the wrong exchanges kept:\n%.300s", len(c.Text), in.MaxBytes, chat)
	}
	if c.ChatShown != 2 || !strings.Contains(in.Loaded(), "chat=2;") || !strings.Contains(chat, "older: chat_tail before=") ||
		!strings.HasSuffix(c.Text, "=== CUT by max_bytes 45000: the 1 oldest of 3 exchanges\n") {
		t.Fatalf("the dump says what was cut and where the older ones are:\n%s", c.Text[len(c.Text)-300:])
	}
	// the newest alone over what is left keeps its end
	big := chatStore(t, "said huge"+strings.Repeat("\nline of the newest", 3000)) // 57 kB alone
	xb := ReadExtras(context.Background(), ExtrasIn{Store: big, Project: "webshop", Wake: config.Wake{ChatBytes: 1 << 20}})
	cb := Compose(DumpIn{Report: Report{}, Extras: xb, MaxBytes: 20000})
	if len(cb.Text) > 20000 || cb.ChatShown != 1 || !strings.Contains(cb.Text, "(its start is cut: chat_get id=") || !strings.Contains(cb.Text, "line of the newest\n=== CUT") {
		t.Fatalf("the newest alone keeps its end within the cap: %d bytes\n%.300s", len(cb.Text), cb.Text)
	}
}

func TestTheCapCutsTheRunsThenTheListWhenTheChatIsNotEnough(t *testing.T) {
	f := &fakeRunner{out: map[string]string{"a": strings.Repeat("a line\n", 3000), "b": strings.Repeat("b line\n", 3000)}}
	wc := config.Wake{Commands: []config.WakeCommand{{Name: "a", Argv: []string{"x"}}, {Name: "b", Argv: []string{"x"}}}}
	x := ReadExtras(context.Background(), ExtrasIn{Store: openStore(t), Project: "p", Wake: wc, Runner: f.run})
	rep := Report{Steps: []string{strings.Repeat("l", 30000)}}
	for _, max := range []int{55000, 33000, 10000} { // a's and b's 21 kB each and the 30 kB list: b goes first, then a, then the list
		in := DumpIn{Report: rep, Extras: x, MaxBytes: max}
		c := Compose(in)
		if len(c.Text) > max || !strings.HasPrefix(c.Text[strings.LastIndex(c.Text, "=== CUT by max_bytes"):], fmt.Sprintf("=== CUT by max_bytes %d: the end of b's output", max)) {
			t.Fatalf("cap %d: %d bytes, cut %q", max, len(c.Text), c.Cut)
		}
		for _, p := range c.Parts {
			if !strings.HasPrefix(c.Text[p.At:], p.Header) {
				t.Fatalf("cap %d: part %q is not where it says", max, p.Header)
			}
		}
		if max == 55000 && strings.Contains(c.Cut, "a's") || max == 10000 && !strings.Contains(c.Cut, "the end of the list") {
			t.Fatalf("cap %d: the order b, a, list: %q", max, c.Cut)
		}
	}
}

func TestACommandsOutputIsCutOnARune(t *testing.T) {
	s := strings.Repeat("é", RunMax) // 2 bytes each, no line end
	got := cutAtLine(s, RunMax+1)
	if len(got) > RunMax+1 || !strings.HasSuffix(got, "é") || len(got)%2 != 0 {
		t.Fatalf("cut inside a rune: %d bytes", len(got))
	}
}

// dumped writes a real dump of text with the manifest for the wanted parts, as the CLI does.
func dumped(t *testing.T, dir, text string, now time.Time, parts []PartAt) Manifest {
	t.Helper()
	pages, err := DumpWithManifest(dir, text, Manifest{Time: now, Project: "p", Groups: []string{"w"}, Parts: parts})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil || len(m.Sums) != len(pages) {
		t.Fatalf("manifest: %v %+v", err, m)
	}
	return m
}

func TestDoneTakesAWholeNewDumpAndRefusesTheRest(t *testing.T) {
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	wc := config.Wake{ChatBytes: 100, Commands: []config.WakeCommand{{Name: "adr", Argv: []string{"x"}}}}
	f := &fakeRunner{out: map[string]string{"adr": "=== CHAT pretending\nok\n"}}
	x := ReadExtras(context.Background(), ExtrasIn{Store: openStore(t), Project: "p", Wake: wc, Runner: f.run})
	c := Compose(DumpIn{Report: Report{Steps: []string{"s"}}, Extras: x})
	want := WantParts(wc)
	fresh := func() string {
		dir := filepath.Join(t.TempDir(), "w")
		dumped(t, dir, c.Text, now, c.Parts)
		return dir
	}
	dir := fresh()
	for _, at := range []time.Duration{0, 59 * time.Minute, time.Hour, -50 * time.Second} {
		if _, err := CheckDump(DoneIn{Dir: dir, Loaded: "LOADED files=1/1", Want: want, Now: now.Add(at)}); err != nil {
			t.Fatalf("a whole dump %v old: %v", at, err)
		}
	}
	type refusal struct {
		name string
		dir  string
		in   func(d string) DoneIn
		want string
	}
	at := func(d time.Duration, w []string) func(string) DoneIn {
		return func(dir string) DoneIn { return DoneIn{Dir: dir, Loaded: "L", Want: w, Now: now.Add(d)} }
	}
	cases := []refusal{
		{"an hour and a second", fresh(), at(time.Hour+time.Second, want), "DUMP OLDER THAN"},
		{"ahead of the clock", fresh(), at(-2*time.Minute, want), "ahead of this clock"},
		{"no LOADED line", fresh(), func(d string) DoneIn { return DoneIn{Dir: d, Loaded: " ", Now: now} }, "LOADED line"},
		{"two lines", fresh(), func(d string) DoneIn { return DoneIn{Dir: d, Loaded: "L\nM", Now: now} }, "LOADED line"},
		{"no dump dir", filepath.Join(t.TempDir(), "none"), at(0, want), "NO DUMP"},
		{"a part the config now asks for", fresh(), at(0, append(want, RunPart("gate"))), "DUMP WITHOUT RUN gate"},
	}
	// a chat header inside a command's output is no part: the part is where the dump wrote it, and the sums pin the text
	if n := 0; true {
		for _, p := range c.Parts {
			if p.Header == chatHeader {
				n++
				if p.At != strings.Index(c.Text, "=== CHAT (") {
					t.Fatalf("the chat part points at %d, not at the dump's own header", p.At)
				}
			}
		}
		if n != 1 {
			t.Fatalf("one chat part: %v", c.Parts)
		}
	}
	changed := fresh()
	pages, _ := filepath.Glob(filepath.Join(changed, "page-*.txt"))
	b, _ := os.ReadFile(pages[0])
	b[0] ^= 1 // same size, other bytes
	if err := os.WriteFile(pages[0], b, 0o600); err != nil {
		t.Fatal(err)
	}
	cases = append(cases, refusal{"a page changed in place", changed, at(0, want), "DUMP NOT WHOLE"})
	gone := fresh()
	os.Remove(filepath.Join(gone, "page-01.txt"))
	cases = append(cases, refusal{"a page missing", gone, at(0, want), "DUMP NOT WHOLE"})
	corrupt := fresh()
	if err := os.WriteFile(filepath.Join(corrupt, ManifestName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases = append(cases, refusal{"a manifest that does not read", corrupt, at(0, want), "does not read"})
	outside := fresh()
	mo := dumped(t, outside, c.Text, now, c.Parts)
	mo.Pages[0].Path = filepath.Join(outside, "..", "page-01.txt")
	bo, _ := json.Marshal(mo)
	os.WriteFile(filepath.Join(outside, ManifestName), bo, 0o600)
	cases = append(cases, refusal{"a page outside the dir", outside, at(0, want), "not a page of"})
	link := fresh()
	lp, _ := filepath.Glob(filepath.Join(link, "page-*.txt"))
	os.Remove(lp[0])
	os.Symlink("/dev/zero", lp[0])
	cases = append(cases, refusal{"a page that is a link", link, at(0, want), "DUMP NOT WHOLE"})
	open := fresh()
	os.Chmod(open, 0o755)
	cases = append(cases, refusal{"a dir open to others", open, at(0, want), "open to other users"})
	for _, rc := range cases {
		_, err := CheckDump(rc.in(rc.dir))
		if err == nil || !strings.Contains(err.Error(), rc.want) {
			t.Errorf("%s: %v, want %q", rc.name, err, rc.want)
		}
	}
}

func TestDumpWithManifestReplacesTheOldManifestFirst(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "w")
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	dumped(t, dir, "=== STEP one\n", now, nil)
	if _, err := Dump(dir, "=== STEP two\n"); err != nil { // a plain dump (an older chatlog) leaves the manifest of the other
		t.Fatal(err)
	}
	if _, err := CheckDump(DoneIn{Dir: dir, Loaded: "L", Now: now}); err == nil || !strings.Contains(err.Error(), "DUMP NOT WHOLE") {
		t.Fatalf("a manifest of another dump's pages is refused by their sums: %v", err)
	}
	dumped(t, dir, "=== STEP three\n", now, nil)
	if _, err := CheckDump(DoneIn{Dir: dir, Loaded: "L", Now: now}); err != nil {
		t.Fatalf("the new manifest names the new pages: %v", err)
	}
}

func TestDoneFinishesOnlyTheWakesTheDumpWasFor(t *testing.T) {
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	m := Manifest{Time: at, Groups: []string{"a"}}
	arm := func(g string, since time.Duration) know.Arm { return know.Arm{Group: g, Since: at.Add(since)} }
	for _, c := range []struct {
		name string
		owed []know.Arm
		want []string
	}{
		{"owed when the dump was made", []know.Arm{arm("a", -time.Hour)}, []string{"a"}},
		{"armed 3 s after the dump", []know.Arm{arm("a", -time.Hour), arm("b", 3*time.Second)}, []string{"a", "b"}},
		{"armed exactly at the window edge", []know.Arm{arm("b", ArmGrace)}, []string{"b"}},
		{"armed just past the window", []know.Arm{arm("b", ArmGrace+time.Nanosecond)}, nil},
		{"armed 1 h after the dump", []know.Arm{arm("b", time.Hour)}, nil},
		{"armed before the dump but not in it", []know.Arm{arm("b", -time.Second)}, nil},
	} {
		if got := Finishes(FinishIn{Owed: c.owed, Dump: m}); !slices.Equal(got, c.want) {
			t.Errorf("%s: finishes %v, want %v", c.name, got, c.want)
		}
	}
	if set := DoneSet([]string{"b", "a", "b"}, "L"); len(set) != 2 || set["situation/a/done"] != "L" || set["situation/b/done"] != "L" {
		t.Fatalf("one done key a group: %v", set)
	}
}

func TestADigestNoteAddsAPrefixToItsKindOnly(t *testing.T) {
	ctx, st := context.Background(), openStore(t)
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	if _, err := st.KVWrite(own("webshop"), "webshop", map[string]string{"legend/arrow": "-> means a pointer"}, nil); err != nil {
		t.Fatal(err)
	}
	before, err := Digest(ctx, st, Clear, "webshop", now, 24000)
	if err != nil || strings.Contains(before, "legend/arrow") {
		t.Fatalf("no digest note: legend/ is not read: %v", err)
	}
	if _, err := st.KVWrite(ctx, "global", map[string]string{"global/hook/digest/clear/01": "legend/"}, nil); err != nil {
		t.Fatal(err)
	}
	after, err := Digest(ctx, st, Clear, "webshop", now, 24000)
	if err != nil || !strings.Contains(after, "legend/arrow = -> means a pointer") || !strings.Contains(after, `"legend/"`) {
		t.Fatalf("the clear digest reads legend/ now: %v\n%s", err, after)
	}
	if start, _ := Digest(ctx, st, Start, "webshop", now, 24000); strings.Contains(start, "legend/arrow") {
		t.Fatal("a clear note does not touch the start digest")
	}
}

func TestAClearDigestShowsScoresOnlyWhenTheMarksAreWritten(t *testing.T) {
	ctx, st := context.Background(), openStore(t)
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	var rows []store.Row
	for i, w := range []string{"fix the build", "wrong again, I said so", "ok go on"} {
		at := time.Date(2026, 11, 8, 9, i, 0, 0, time.UTC)
		rows = append(rows, store.Row{UUID: fmt.Sprintf("u%d", i), Session: "sess-one-0001", Source: "f", Time: at, End: at, Project: "webshop", PKey: "path:/u/webshop", Words: w, Sha: fmt.Sprint(i), Text: w})
	}
	if err := st.Apply(ctx, "f", rows, store.Cursor{}); err != nil {
		t.Fatal(err)
	}
	if d, _ := Digest(ctx, st, Clear, "webshop", now, 24000); strings.Contains(d, "Session scores") {
		t.Fatal("no marks note: no scores")
	}
	if _, err := st.KVWrite(ctx, "global", map[string]string{"global/hook/score/marks": `\bagain\b|i said`}, nil); err != nil {
		t.Fatal(err)
	}
	d, err := Digest(ctx, st, Clear, "webshop", now, 24000)
	if err != nil || !strings.Contains(d, "sess-one prompts=3 corrections=1 rate=0.33") {
		t.Fatalf("scores by the notes' marks: %v\n%s", err, d)
	}
	if c, _ := Digest(ctx, st, Compact, "webshop", now, 24000); strings.Contains(c, "Session scores") {
		t.Fatal("scores belong to a clear only")
	}
}
