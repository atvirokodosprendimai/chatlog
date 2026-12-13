// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// wakeHome is a new machine with chatlog installed: a data dir of its own, a file or two, and the list loaded.
func wakeHome(t *testing.T) (*home, []string) {
	t.Helper()
	h := newHome(t)
	h.write("docs/a.md", "one\ntwo\nthree\n")
	h.write("list.txt", strings.Join([]string{
		"# the wake of this machine",
		"file " + h.path("docs/a.md"),
		"file ~/nowhere.md",
		"prefix rule/",
		"prefix known/",
		"step call the skill adr-write",
		"note sit/example wake | load the whole list with chatlog wake --dump",
		"note sit/example/on/1 startup|compact|clear",
	}, "\n")+"\n")
	// the situations role where these notes are, written before any command as a person would
	if err := os.MkdirAll(h.path("d"), 0o700); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(h.path("d"), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.KVWrite(context.Background(), store.GlobalProject, map[string]string{"system/situations": "sit/"}, nil); err != nil {
		t.Fatal(err)
	}
	st.Close()
	return h, []string{"--data-dir", h.path("d")}
}

func (h *home) chatlog(data []string, stdin string, args ...string) (string, error) {
	h.t.Helper()
	return h.run(stdin, append(append([]string{}, data...), args...)...)
}

func TestWakeLoadSeedsTheListAndWakePrintsIt(t *testing.T) {
	h, d := wakeHome(t)
	if out, err := h.chatlog(d, "", "wake", "load", h.path("list.txt")); err != nil || !strings.Contains(out, "file/01") {
		t.Fatalf("load: %v\n%s", err, out)
	}
	out, err := h.chatlog(d, "", "wake")
	if err != nil {
		t.Fatalf("wake: %v\n%s", err, out)
	}
	for _, w := range []string{"     3  " + h.path("docs/a.md"), "MISSING " + h.path("nowhere.md"), "total lines: 3", "rule/ (0 notes)", "  call the skill adr-write",
		"LOADED global: files=1/2 lines=3 kv rule=0 known=0 | project ", ": none; skipped: " + h.path("nowhere.md")} {
		if !strings.Contains(out, w) {
			t.Errorf("%q missing from\n%s", w, out)
		}
	}
	// the list is replaced, not added to: a second load with one line leaves one line
	h.write("list2.txt", "step only this\n")
	if out, err := h.chatlog(d, "", "wake", "load", h.path("list2.txt")); err != nil || !strings.Contains(out, "delete") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, _ := h.chatlog(d, "", "wake"); strings.Contains(out, "a.md") || !strings.Contains(out, "only this") {
		t.Fatalf("not replaced:\n%s", out)
	}
	// the situation of the first file stays: load only deletes under global/wake/
	st, err := store.Open(h.path("d/chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if kvs, _ := st.KVRead(context.Background(), "global", nil, []string{"sit/example"}, timeZero); len(kvs) != 2 {
		t.Fatalf("the notes a list file wrote stay: %v", kvs)
	}
}

func TestWakeLoadRefusesABadLineAndWritesNothing(t *testing.T) {
	h, d := wakeHome(t)
	h.write("bad.txt", "step fine\nfile\nwhat is this\n")
	if out, err := h.chatlog(d, "", "wake", "load", h.path("bad.txt")); err == nil || !strings.Contains(out, "line 2") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, _ := h.chatlog(d, "", "wake"); strings.Contains(out, "== STEPS") {
		t.Fatalf("a refused file wrote:\n%s", out)
	}
	if out, err := h.chatlog(d, "step from stdin\n", "wake", "load", "-"); err != nil {
		t.Fatalf("stdin: %v\n%s", err, out)
	}
}

func TestWakeWithoutAListIsTheDigestAsBefore(t *testing.T) {
	h, d := wakeHome(t)
	if out, err := h.chatlog(d, "", "wake"); err != nil || !strings.Contains(out, "CHATLOG WAKE") {
		t.Fatalf("%v\n%s", err, out)
	}
	h.chatlog(d, "", "wake", "load", h.path("list.txt"))
	for _, args := range [][]string{{"wake", "--digest"}, {"wake", "--kind", "compact"}, {"wake", "--bytes", "9000"}} {
		if out, err := h.chatlog(d, "", args...); err != nil || !strings.Contains(out, "CHATLOG WAKE") {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
}

func TestWakeDumpWritesPagesAndSaysTheCounts(t *testing.T) {
	h, d := wakeHome(t)
	h.write("docs/a.md", strings.Repeat("a line of a long file\n", 3000)) // 66000 bytes
	h.chatlog(d, "", "wake", "load", h.path("list.txt"))
	dir := h.path("pages")
	out, err := h.chatlog(d, "", "wake", "--dump", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	pages, _ := filepath.Glob(filepath.Join(dir, "page-*.txt"))
	if len(pages) != 3 {
		t.Fatalf("pages %v\n%s", pages, out)
	}
	var all strings.Builder
	for _, p := range pages {
		b, _ := os.ReadFile(p)
		if len(b) > 24000 {
			t.Errorf("%s is %d bytes", p, len(b))
		}
		if !strings.Contains(out, p) {
			t.Errorf("the page %s is not listed:\n%s", p, out)
		}
		all.Write(b)
	}
	if !strings.Contains(all.String(), "=== FILE "+h.path("docs/a.md")+" (3000 lines)") || !strings.Contains(all.String(), "=== MISSING "+h.path("nowhere.md")) {
		t.Errorf("the content: %.300s", all.String())
	}
	for _, w := range []string{"LOADED global: files=1/2 lines=3000", "ONE turn", "parallel"} {
		if !strings.Contains(out, w) {
			t.Errorf("%q missing from\n%s", w, out)
		}
	}
}

func TestTheWholeWakeThroughTheHooks(t *testing.T) {
	h, d := wakeHome(t)
	h.chatlog(d, "", "wake", "load", h.path("list.txt"))
	hook := func(event, js string) string {
		out, err := h.chatlog(d, js, "hook", event)
		if err != nil {
			t.Fatalf("%s: %v\n%s", event, err, out)
		}
		return out
	}
	in := func(extra string) string { return fmt.Sprintf(`{"session_id":"s1","cwd":%q%s}`, h.dir, extra) }
	if out := hook("UserPromptSubmit", in(`,"prompt":"first"`)); strings.Contains(out, "WAKE NOT DONE") {
		t.Fatalf("nothing armed yet: %s", out)
	}
	hook("SessionStart", in(`,"source":"compact"`))
	out := hook("UserPromptSubmit", in(`,"prompt":"a cron tick"`))
	for _, w := range []string{"WAKE NOT DONE", "chatlog wake --dump", "kv_write sit/example/done", "situation sit/example wake"} {
		if !strings.Contains(out, w) {
			t.Fatalf("%q missing from %s", w, out)
		}
	}
	// the owed wake is named by `chatlog wake` too
	if o, _ := h.chatlog(d, "", "wake"); !strings.Contains(o, `kv_write sit/example/done = "<that LOADED line>"`) {
		t.Errorf("wake does not name the key:\n%s", o)
	}
	st, err := store.Open(h.path("d/chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	key := project.Resolve(h.dir, st).Key
	if _, err := st.KVWrite(context.Background(), key, map[string]string{"sit/example/done": "LOADED files=1/2"}, nil); err != nil {
		t.Fatal(err)
	}
	if out := hook("UserPromptSubmit", in(`,"prompt":"after done"`)); strings.Contains(out, "WAKE NOT DONE") || strings.Contains(out, "situation sit/example") {
		t.Fatalf("done, and still said: %s", out)
	}
	hook("SessionStart", in(`,"source":"clear"`))
	if out := hook("UserPromptSubmit", in(`,"prompt":"after clear"`)); !strings.Contains(out, "WAKE NOT DONE (clear") {
		t.Fatalf("a second event re-arms: %s", out)
	}
}

var timeZero time.Time

// Review (rv-delivery, rv-compat): a load of nothing must not wipe the list unasked
func TestWakeLoadOfNothingIsRefusedUnlessClear(t *testing.T) {
	h, d := wakeHome(t)
	h.chatlog(d, "", "wake", "load", h.path("list.txt"))
	h.write("empty.txt", "# only a comment\n")
	if out, err := h.chatlog(d, "", "wake", "load", h.path("empty.txt")); err == nil || !strings.Contains(out, "--clear") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, _ := h.chatlog(d, "", "wake"); !strings.Contains(out, "a.md") {
		t.Fatalf("the list was wiped by a refused load:\n%s", out)
	}
	if out, err := h.chatlog(d, "", "wake", "load", "--clear", h.path("empty.txt")); err != nil || !strings.Contains(out, "delete") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, _ := h.chatlog(d, "", "wake"); !strings.Contains(out, "CHATLOG WAKE") {
		t.Fatalf("no list: the digest:\n%s", out)
	}
}

// Review (rv-compat): flags that ask for the digest and a dump of the list at once are an error, not a silent choice
func TestWakeDumpWithDigestFlagsIsRefused(t *testing.T) {
	h, d := wakeHome(t)
	h.chatlog(d, "", "wake", "load", h.path("list.txt"))
	for _, extra := range []string{"--kind", "--bytes", "--digest"} {
		args := []string{"wake", "--dump", h.path("p"), extra}
		if extra != "--digest" {
			args = append(args, "9000")
			if extra == "--kind" {
				args[len(args)-1] = "compact"
			}
		}
		if out, err := h.chatlog(d, "", args...); err == nil || !strings.Contains(out, "--dump") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	if _, err := os.Stat(h.path("p")); err == nil {
		t.Error("a refused dump wrote a dir")
	}
}

// A project's own wake/ keys are its layer now (they were said ignored before): a file key is read under the project's
// section, and a key of no list kind is said IGNORED, so a typo is seen.
func TestAProjectsOwnWakeKeysAreItsLayer(t *testing.T) {
	h, d := wakeHome(t)
	h.chatlog(d, "", "wake", "load", h.path("list.txt"))
	h.write("docs/shop.md", "shop\n")
	st, err := store.Open(h.path("d/chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	key := project.Resolve(h.dir, st).Key
	if _, err := st.KVWrite(store.WithOwn(context.Background(), key), key, map[string]string{"wake/file/09": h.path("docs/shop.md"), "wake/files/01": "a typo"}, nil); err != nil {
		t.Fatal(err)
	}
	st.Close()
	out, err := h.chatlog(d, "", "wake")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	pi := strings.Index(out, "== PROJECT "+key)
	for _, w := range []string{"     1  " + h.path("docs/shop.md"), "IGNORED wake/files/01", " ignored=1"} {
		if i := strings.Index(out, w); pi < 0 || i < pi {
			t.Errorf("%q missing from the project section of\n%s", w, out)
		}
	}
	if strings.Contains(out, "not read") {
		t.Errorf("the old note is gone:\n%s", out)
	}
}

// A project layer loads after the global one: its own entries, an off that skips a global entry for this project only,
// never a global key deleted; a wrong layer is refused; done takes the two-layer LOADED line and the one-layer one.
func TestAProjectLayerLoadsBesideTheGlobalAndDoneTakesEitherLine(t *testing.T) {
	h, d := wakeHome(t)
	if out, err := h.chatlog(d, "", "wake", "load", h.path("list.txt")); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	h.write("shop.txt", "# the shop's own\nlayer project\nstep run the shop tests\noff prefix/02\n")
	out, err := h.chatlog(d, "", "wake", "load", h.path("shop.txt"))
	if err != nil || !strings.Contains(out, "layer project") || !strings.Contains(out, "write wake/prefix/02") || strings.Contains(out, "delete") {
		t.Fatalf("project load: %v\n%s", err, out)
	}
	for _, c := range []struct{ args, want string }{
		{"--layer global " + h.path("shop.txt"), "the file's layer line says project"},
		{"--project shop " + h.path("list.txt"), "the global layer has none"},
	} {
		if out, err := h.chatlog(d, "", append([]string{"wake", "load"}, strings.Fields(c.args)...)...); err == nil || !strings.Contains(out, c.want) {
			t.Errorf("%s: %v\n%s", c.args, err, out)
		}
	}
	h.write("off.txt", "step x\noff file/01\n")
	if out, err := h.chatlog(d, "", "wake", "load", h.path("off.txt")); err == nil || !strings.Contains(out, "belongs to a project layer") {
		t.Errorf("an off in a global file: %v\n%s", err, out)
	}
	out, err = h.chatlog(d, "", "wake")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	gi, pi := strings.Index(out, "== GLOBAL"), strings.Index(out, "== PROJECT ")
	if gi < 0 || pi < gi || strings.Index(out, "  call the skill adr-write") > pi || strings.Index(out, "  run the shop tests") < pi {
		t.Fatalf("global first, then the project's own:\n%s", out)
	}
	for _, w := range []string{"OFF wake/prefix/02 (known/)", "LOADED global: files=1/2 lines=3 kv rule=0 | project ", " off=1; skipped: "} {
		if !strings.Contains(out, w) {
			t.Errorf("%q missing from\n%s", w, out)
		}
	}
	// the global list is whole: the project's off skipped known/ for this project, it deleted nothing
	st, err := store.Open(h.path("d/chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	kvs, err := st.KVRead(context.Background(), "global", []string{"global/wake/prefix/02"}, nil, time.Time{})
	st.Close()
	if err != nil || len(kvs) != 1 || kvs[0].Value != "known/" {
		t.Fatalf("the global entry is still there: %v %+v", err, kvs)
	}
	// done takes the two-layer line of this binary, and the one-layer line of an older one (two-release rule)
	for i, line := range []string{"LOADED global: files=1/2 lines=3 kv rule=0 | project x: files=0/0 lines=0 kv  off=1; skipped: none", "LOADED files=1/2 lines=3 kv rule=0 known=0; skipped: none"} {
		js := fmt.Sprintf(`{"session_id":"s%d","cwd":%q,"source":"compact"}`, i, h.dir)
		if out, err := h.chatlog(d, js, "hook", "SessionStart"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		dir := h.path(fmt.Sprintf("dump%d", i))
		if out, err := h.chatlog(d, "", "wake", "--dump", dir); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if out, err := h.chatlog(d, "", "wake", "done", "--dir", dir, line); err != nil || !strings.Contains(out, "wake cleared") || !strings.Contains(out, line) {
			t.Errorf("done %q: %v\n%s", line, err, out)
		}
	}
}

// Review (rv-delivery): the notes' warnings reach the operator
func TestWakeLoadPrintsTheNotesWarnings(t *testing.T) {
	h, d := wakeHome(t)
	h.write("long.txt", "step "+strings.Repeat("long ", 60)+"\n")
	if out, err := h.chatlog(d, "", "wake", "load", h.path("long.txt")); err != nil || !strings.Contains(out, "200") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestWakeDumpWithNoDirIsAnError(t *testing.T) {
	h, d := wakeHome(t)
	h.chatlog(d, "", "wake", "load", h.path("list.txt"))
	if out, err := h.chatlog(d, "", "wake", "--dump", ""); err == nil || !strings.Contains(out, "--dump") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// Review (rv-tests-design, rv-correctness)
func TestWakeDumpWithoutAListIsRefusedAndLoadDryRunWritesNothing(t *testing.T) {
	h, d := wakeHome(t)
	if out, err := h.chatlog(d, "", "wake", "--dump", h.path("p")); err == nil || !strings.Contains(out, "no wake list") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := h.chatlog(d, "", "wake", "load", "--dry-run", h.path("list.txt")); err != nil || !strings.Contains(out, "would write global/wake/file/01") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, _ := h.chatlog(d, "", "wake"); !strings.Contains(out, "CHATLOG WAKE") {
		t.Fatalf("a dry run wrote a list:\n%s", out)
	}
}

func TestAGlobalDoneEndsTheWakeThroughTheCLIToo(t *testing.T) {
	h, d := wakeHome(t)
	h.chatlog(d, "", "wake", "load", h.path("list.txt"))
	in := fmt.Sprintf(`{"session_id":"s1","cwd":%q,"source":"compact"}`, h.dir)
	h.chatlog(d, in, "hook", "SessionStart")
	st, err := store.Open(h.path("d/chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.KVWrite(context.Background(), "global", map[string]string{"sit/example/done": "LOADED"}, nil); err != nil {
		t.Fatal(err)
	}
	if out, _ := h.chatlog(d, "", "wake"); strings.Contains(out, "kv_write sit/example/done") && !strings.Contains(out, "sit/<g>/done") {
		t.Fatalf("the wake is done, the outline still names it owed:\n%s", out)
	}
}

// CI (macOS): the hook is given a cwd that goes through a link, the CLI runs in the directory itself: one project
func TestTheHookAndTheCLIAgreeOnADirectoryReachedThroughALink(t *testing.T) {
	h, d := wakeHome(t)
	real := h.path("real")
	os.MkdirAll(real, 0o700)
	link := h.path("lnk")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	h.chatlog(d, "", "wake", "load", h.path("list.txt"))
	hookIn := fmt.Sprintf(`{"session_id":"s1","cwd":%q,"source":"compact"}`, link)
	if out, err := h.chatlog(d, hookIn, "hook", "SessionStart"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	c := exec.Command(built, append(append([]string{}, d...), "wake")...)
	c.Env, c.Dir = h.env, real
	out, err := c.CombinedOutput()
	if err != nil || !strings.Contains(string(out), `kv_write sit/example/done = "<that LOADED line>"`) {
		t.Fatalf("the CLI in the real dir does not see what the hook armed through the link: %v\n%s", err, out)
	}
}

// A follow line loaded from the list file walks in the plain outline and in the dump; --follow replaces its depth for the
// run, 0 leaves no trace of it, and a depth out of range or the flag beside the digest flags is refused.
func TestWakeFollowLineAndFlag(t *testing.T) {
	h, d := wakeHome(t)
	h.write("follow.txt", "prefix now/\nfollow now/ 2\n")
	if out, err := h.chatlog(d, "", "wake", "load", h.path("follow.txt")); err != nil || !strings.Contains(out, "follow/01") {
		t.Fatalf("load: %v\n%s", err, out)
	}
	st, err := store.Open(h.path("d/chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	key := project.Resolve(h.dir, st).Key
	ctx := store.WithOwn(context.Background(), key) // the directory's own project, written before the store has seen it
	if _, err := st.KVWrite(ctx, key, map[string]string{"now/a": "A", "known/k": "K", "rule/r": "R"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.KVLink(ctx, key, []store.Link{{S: "now/a", P: "applies_to", O: "known/k"}, {S: "known/k", P: "see_also", O: "rule/r"}}, nil); err != nil {
		t.Fatal(err)
	}
	st.Close()
	for _, c := range []struct {
		args       []string
		want, nope string
	}{
		{[]string{"wake"}, `follow now/ 2 hops (2 keys, 0 objects reached over kv_link, both ways): kv_read prefixes ["now/"] follow 3`, ""},
		{[]string{"wake"}, "kv now=1 follow=2 | project ", ""},
		{[]string{"wake", "--follow", "1"}, "kv now=1 follow=1 | project ", ""},
		{[]string{"wake", "--follow", "0"}, "kv now=1 | project ", "follow now/"},
	} {
		out, err := h.chatlog(d, "", c.args...)
		if err != nil || !strings.Contains(out, c.want) || c.nope != "" && strings.Contains(out, c.nope) {
			t.Errorf("%v: want %q, not %q: %v\n%s", c.args, c.want, c.nope, err, out)
		}
	}
	if out, err := h.chatlog(d, "", "wake", "--dump", h.path("pages"), "--follow", "1"); err != nil || !strings.Contains(out, "kv now=1 follow=1") {
		t.Fatalf("dump: %v\n%s", err, out)
	}
	if b, err := os.ReadFile(h.path("pages/page-01.txt")); err != nil || !strings.Contains(string(b), "=== KV follow now/ (1 hops") || !strings.Contains(string(b), "known/k: K\n  hop 1: now/a applies_to known/k\n") {
		t.Fatalf("the dump's follow section: %v\n%s", err, b)
	}
	for _, args := range [][]string{{"wake", "--follow", "10"}, {"wake", "--follow", "-1"}, {"wake", "--follow", "1", "--digest"}} {
		if out, err := h.chatlog(d, "", args...); err == nil || !strings.Contains(out, "--follow N") {
			t.Errorf("%v: refused: %v\n%s", args, err, out)
		}
	}
}
