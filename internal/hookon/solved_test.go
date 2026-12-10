// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// fixNotes are the live pending notes (pendinc, pendok) and the solution reminder (hookon_words.md, "before, when").
var fixNotes = kvs(
	"hook/on/posttool/pendinc", "on", "hook/on/posttool/pendinc/tool", "Bash", "hook/on/posttool/pendinc/err", "yes",
	"hook/on/posttool/pendinc/key", "none", "hook/on/posttool/pendinc/counter", "pending", "hook/on/posttool/pendinc/action", "inc",
	"hook/on/posttool/pendok", "on", "hook/on/posttool/pendok/tool", "mcp__chatlog__kv_write", "hook/on/posttool/pendok/in", `"(global/)?(known|lesson)/[^"]*":`,
	"hook/on/posttool/pendok/key", "none", "hook/on/posttool/pendok/counter", "pending", "hook/on/posttool/pendok/action", "reset",
	"hook/on/posttool/fixinc", "on", "hook/on/posttool/fixinc/tool", "Bash", "hook/on/posttool/fixinc/err", "yes",
	"hook/on/posttool/fixinc/counter", "fixed", "hook/on/posttool/fixinc/action", "inc",
	"hook/on/posttool/fixsay", "on", "hook/on/posttool/fixsay/tool", "Bash", "hook/on/posttool/fixsay/err", "no",
	"hook/on/posttool/fixsay/counter", "fixed", "hook/on/posttool/fixsay/count", "1", "hook/on/posttool/fixsay/before", "yes",
	"hook/on/posttool/fixsay/when", "pending", "hook/on/posttool/fixsay/action", "say fixed? write the solution + solved_by",
	"hook/on/posttool/fixok", "on", "hook/on/posttool/fixok/tool", "Bash", "hook/on/posttool/fixok/err", "no",
	"hook/on/posttool/fixok/counter", "fixed", "hook/on/posttool/fixok/action", "reset",
)

// event runs one posttool event through Match and Act over the counters in kv, as the hook does (internal/hook
// hookOn): the Before keys read before the write, the resets and moves written, the Keys read after it.
func event(t *testing.T, notes []Note, kv map[string]int64, tool, input string, failed bool) string {
	t.Helper()
	m := Match(MatchIn{Event: "posttool", Tool: tool, Input: json.RawMessage(input), Failed: failed, Result: "boom", Session: "s1", Notes: notes})
	before := map[string]int64{}
	for _, k := range m.Before {
		before[k] = kv[k]
	}
	for _, k := range m.Resets {
		kv[k] = 0
	}
	for k, d := range m.Moves {
		kv[k] += d
	}
	counts := map[string]int64{}
	for _, k := range m.Keys {
		counts[k] = kv[k]
	}
	return Act(ActIn{Hits: m.Hits, Counts: counts, Before: before}).Context
}

func TestASuccessAfterAFailureOfTheSameCommandSaysFixedOnce(t *testing.T) {
	p := Parse(ParseIn{KVs: fixNotes})
	if len(p.Bad) > 0 || len(p.Notes) != 5 {
		t.Fatalf("notes on %v bad %v", names(p.Notes), p.Bad)
	}
	kv := map[string]int64{}
	bash := func(cmd string) string { return `{"command":"` + cmd + `"}` }
	pending := "counter/hook/pending/s1/" + sha16("")
	const said = "fixed? write the solution + solved_by"
	steps := []struct {
		name, tool, cmd string
		failed, says    bool
	}{
		{"the failure", "Bash", "go test ./x", true, false},
		{"the same command succeeds", "Bash", "go test ./x", false, true},
		{"a second success", "Bash", "go test ./x", false, false},
		{"it fails again", "Bash", "go test ./x", true, false},
		{"another command succeeds", "Bash", "go vet ./y", false, false},
		{"the same command succeeds again", "Bash", "go test ./x", false, true},
		{"a failure, then", "Bash", "go test ./x", true, false},
	}
	for _, s := range steps {
		got := event(t, p.Notes, kv, s.tool, bash(s.cmd), s.failed)
		if strings.Contains(got, said) != s.says {
			t.Fatalf("%s: said %q, want said %v", s.name, got, s.says)
		}
	}
	if kv[pending] != 3 {
		t.Fatalf("pending %d, want 3 (one per failure)", kv[pending])
	}
	event(t, p.Notes, kv, "mcp__chatlog__kv_write", `{"set":{"known/x-fails":"go test ./x: boom"}}`, false) // the problem recorded
	if kv[pending] != 0 {
		t.Fatalf("pending %d after the known/ write, want 0", kv[pending])
	}
	if got := event(t, p.Notes, kv, "Bash", bash("go test ./x"), false); strings.Contains(got, said) {
		t.Fatalf("pending 0 (the gate as asked): nothing said, said %q", got)
	}
	if n := kv["counter/hook/fixed/s1/"+sha16("go test ./x")]; n != 0 {
		t.Fatalf("the success reset the command's counter all the same: %d", n)
	}
}

func TestParseBeforeAndWhen(t *testing.T) {
	say := func(extra ...string) []store.KV {
		return kvs(append([]string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "say x"}, extra...)...)
	}
	inc := func(extra ...string) []store.KV {
		return kvs(append([]string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "inc"}, extra...)...)
	}
	for _, c := range []struct {
		name string
		kvs  []store.KV
		bad  []string
	}{
		{"before yes", say("hook/on/posttool/hi/before", "yes"), nil},
		{"before no", say("hook/on/posttool/hi/before", "no"), nil},
		{"before word", say("hook/on/posttool/hi/before", "maybe"), []string{"hook/on/posttool/hi/before"}},
		{"before on inc", inc("hook/on/posttool/hi/before", "yes"), []string{"hook/on/posttool/hi/before"}},
		{"before with a window", say("hook/on/posttool/hi/before", "yes", "hook/on/posttool/hi/window", "1h"), []string{"hook/on/posttool/hi/before"}},
		{"when", say("hook/on/posttool/hi/when", "pending"), nil},
		{"when bad name", say("hook/on/posttool/hi/when", "A/B"), []string{"hook/on/posttool/hi/when"}},
		{"when on inc", inc("hook/on/posttool/hi/when", "pending"), []string{"hook/on/posttool/hi/when"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Parse(ParseIn{KVs: c.kvs})
			if !slices.Equal(got.Bad, c.bad) || len(got.Notes) != map[bool]int{true: 1, false: 0}[c.bad == nil] {
				t.Fatalf("on %v bad %v, want bad %v", names(got.Notes), got.Bad, c.bad)
			}
		})
	}
}

// A when note with no threshold of its own still needs a session (its gate is the session's counter): without one it
// passes, and with one its gate key is read after the write.
func TestWhenNeedsASession(t *testing.T) {
	p := Parse(ParseIn{KVs: kvs("hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "say x", "hook/on/posttool/hi/when", "pending")})
	in := MatchIn{Event: "posttool", Tool: "Bash", Input: json.RawMessage(`{"command":"ls"}`), Notes: p.Notes}
	if m := Match(in); len(m.Hits) != 0 {
		t.Fatalf("no session: hit %+v", m.Hits)
	}
	in.Session = "s1"
	m := Match(in)
	gate := "counter/hook/pending/s1/" + sha16("")
	if len(m.Hits) != 1 || m.Hits[0].When != gate || !slices.Contains(m.Keys, gate) {
		t.Fatalf("hits %+v keys %v, want the gate %s read", m.Hits, m.Keys, gate)
	}
	if a := Act(ActIn{Hits: m.Hits, Counts: map[string]int64{gate: 0}}); a.Context != "" {
		t.Fatalf("gate 0: said %q", a.Context)
	}
	if a := Act(ActIn{Hits: m.Hits, Counts: map[string]int64{gate: 1}}); a.Context != "x" {
		t.Fatalf("gate 1: said %q, want x", a.Context)
	}
}

// The gate reset in the same event as the before read: the gate is read after the write, so nothing is said. Two notes
// sharing one before key with a reset: the key is read once, and both say once.
func TestBeforeWithAResetInTheSameEvent(t *testing.T) {
	fix := func(name string, extra ...string) []string {
		p := "hook/on/posttool/" + name
		return append([]string{p, "on", p + "/tool", "Bash", p + "/counter", "fixed"}, extra...)
	}
	base := slices.Concat(
		fix("fixinc", "hook/on/posttool/fixinc/err", "yes", "hook/on/posttool/fixinc/action", "inc"),
		fix("fixok", "hook/on/posttool/fixok/err", "no", "hook/on/posttool/fixok/action", "reset"),
		fix("fixsay", "hook/on/posttool/fixsay/err", "no", "hook/on/posttool/fixsay/count", "1", "hook/on/posttool/fixsay/before", "yes",
			"hook/on/posttool/fixsay/action", "say fixed x{count}"))
	bash := `{"command":"go test ./x"}`
	t.Run("the gate reset in the same event", func(t *testing.T) {
		p := Parse(ParseIn{KVs: kvs(slices.Concat(base,
			[]string{"hook/on/posttool/fixsay/when", "pending"},
			[]string{"hook/on/posttool/pendinc", "on", "hook/on/posttool/pendinc/tool", "Bash", "hook/on/posttool/pendinc/err", "yes",
				"hook/on/posttool/pendinc/key", "none", "hook/on/posttool/pendinc/counter", "pending", "hook/on/posttool/pendinc/action", "inc"},
			[]string{"hook/on/posttool/pendclr", "on", "hook/on/posttool/pendclr/tool", "Bash", "hook/on/posttool/pendclr/err", "no",
				"hook/on/posttool/pendclr/key", "none", "hook/on/posttool/pendclr/counter", "pending", "hook/on/posttool/pendclr/action", "reset"})...)})
		if len(p.Bad) > 0 || len(p.Notes) != 5 {
			t.Fatalf("notes on %v bad %v", names(p.Notes), p.Bad)
		}
		kv := map[string]int64{}
		event(t, p.Notes, kv, "Bash", bash, true)
		if got := event(t, p.Notes, kv, "Bash", bash, false); got != "" {
			t.Fatalf("pending reset in this event: nothing said, said %q", got)
		}
	})
	t.Run("two notes share one before key", func(t *testing.T) {
		p := Parse(ParseIn{KVs: kvs(slices.Concat(base, fix("fixsay2", "hook/on/posttool/fixsay2/err", "no", "hook/on/posttool/fixsay2/count", "1",
			"hook/on/posttool/fixsay2/before", "yes", "hook/on/posttool/fixsay2/action", "say again x{count}"))...)})
		if len(p.Bad) > 0 || len(p.Notes) != 4 {
			t.Fatalf("notes on %v bad %v", names(p.Notes), p.Bad)
		}
		kv := map[string]int64{}
		event(t, p.Notes, kv, "Bash", bash, true)
		event(t, p.Notes, kv, "Bash", bash, true)
		m := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: json.RawMessage(bash), Session: "s1", Notes: p.Notes})
		if want := []string{"counter/hook/fixed/s1/" + sha16("go test ./x")}; !slices.Equal(m.Before, want) {
			t.Fatalf("before %v, want the one key %v", m.Before, want)
		}
		if got := event(t, p.Notes, kv, "Bash", bash, false); got != "fixed x2\nagain x2" { // name order: fixsay, fixsay2
			t.Fatalf("the success: said %q, want both at the count before the reset", got)
		}
		if got := event(t, p.Notes, kv, "Bash", bash, false); got != "" {
			t.Fatalf("a second success: nothing said, said %q", got)
		}
	})
}
