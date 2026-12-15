// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

func kvs(pairs ...string) []store.KV {
	var out []store.KV
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, store.KV{Key: pairs[i], Value: pairs[i+1]})
	}
	return out
}

func sha16(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])[:16]
}

func names(ns []Note) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.Event+"/"+n.Name)
	}
	return out
}

func TestParseTurnsOnWhatReadsAndNamesWhatDoesNot(t *testing.T) {
	for _, c := range []struct {
		name    string
		kvs     []store.KV
		on, bad []string
	}{
		{"say on", kvs("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say hello"), []string{"prompt/hi"}, nil},
		{"off", kvs("hook/on/prompt/hi", "off", "hook/on/prompt/hi/action", "say hello"), nil, nil},
		{"other keys ignored", kvs("hook/gate/act", "on", "sit/x", "y"), nil, nil},
		{"neither on nor off", kvs("hook/on/prompt/hi", "yes", "hook/on/prompt/hi/action", "say hello"), nil, []string{"hook/on/prompt/hi"}},
		{"unknown param keeps the note off", kvs("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/tol", "Bash"), nil, []string{"hook/on/prompt/hi/tol"}},
		{"unknown event", kvs("hook/on/later/hi", "on"), nil, []string{"hook/on/later/hi"}},
		{"bad name", kvs("hook/on/prompt/Hi_x", "on"), nil, []string{"hook/on/prompt/Hi_x"}},
		{"too deep", kvs("hook/on/prompt/hi/action/x", "say"), nil, []string{"hook/on/prompt/hi/action/x"}},
		{"tool on prompt", kvs("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/tool", "Bash"), nil, []string{"hook/on/prompt/hi/tool"}},
		{"err on pretool", kvs("hook/on/pretool/hi", "on", "hook/on/pretool/hi/action", "say x", "hook/on/pretool/hi/err", "yes"), nil, []string{"hook/on/pretool/hi/err"}},
		{"deny on posttool", kvs("hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "deny no"), nil, []string{"hook/on/posttool/hi/action"}},
		{"key tool on stop", kvs("hook/on/stop/hi", "on", "hook/on/stop/hi/action", "say x", "hook/on/stop/hi/key", "tool"), nil, []string{"hook/on/stop/hi/key"}},
		{"count 0", kvs("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/count", "0"), nil, []string{"hook/on/prompt/hi/count"}},
		{"count word", kvs("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/count", "two"), nil, []string{"hook/on/prompt/hi/count"}},
		{"count on inc", kvs("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "inc", "hook/on/prompt/hi/count", "2"), nil, []string{"hook/on/prompt/hi/count"}},
		{"pattern that does not compile", kvs("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/in", "(a"), nil, []string{"hook/on/prompt/hi/in"}},
		{"tool pattern closing its group", kvs("hook/on/pretool/hi", "on", "hook/on/pretool/hi/action", "say x", "hook/on/pretool/hi/tool", "a)|(b"), nil, []string{"hook/on/pretool/hi/tool"}},
		{"err word", kvs("hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "inc", "hook/on/posttool/hi/err", "maybe"), nil, []string{"hook/on/posttool/hi/err"}},
		{"no action", kvs("hook/on/prompt/hi", "on"), nil, []string{"hook/on/prompt/hi/action"}},
		{"say without text", kvs("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say "), nil, []string{"hook/on/prompt/hi/action"}},
		{"inc with two keys", kvs("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "inc a b"), nil, []string{"hook/on/prompt/hi/action"}},
		{"inc of a key the kv refuses", kvs("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "inc a/b/c/d/e/f"), nil, []string{"hook/on/prompt/hi/action"}},
		{"unknown action", kvs("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "shout x"), nil, []string{"hook/on/prompt/hi/action"}},
		{"bad counter name", kvs("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "inc", "hook/on/prompt/hi/counter", "A/B"), nil, []string{"hook/on/prompt/hi/counter"}},
		{"an off note's values are not read", kvs("hook/on/prompt/hi", "off", "hook/on/prompt/hi/in", "(a"), nil, nil},
		{"sorted by event then name", kvs("hook/on/stop/a", "on", "hook/on/stop/a/action", "say s", "hook/on/prompt/b", "on", "hook/on/prompt/b/action", "say p"), []string{"prompt/b", "stop/a"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Parse(ParseIn{KVs: c.kvs})
			if !slices.Equal(names(got.Notes), c.on) || !slices.Equal(got.Bad, c.bad) {
				t.Fatalf("on %v bad %v, want on %v bad %v", names(got.Notes), got.Bad, c.on, c.bad)
			}
		})
	}
}

func TestParseReadsTheParameters(t *testing.T) {
	got := Parse(ParseIn{KVs: kvs("hook/on/posttool/failsay", " On ", "hook/on/posttool/failsay/tool", "Bash", "hook/on/posttool/failsay/err", "yes",
		"hook/on/posttool/failsay/counter", "fail", "hook/on/posttool/failsay/count", "2", "hook/on/posttool/failsay/action", "say  fail x{count} ")})
	if len(got.Notes) != 1 || len(got.Bad) != 0 {
		t.Fatalf("%+v", got)
	}
	n := got.Notes[0]
	if n.Err != "yes" || n.Counter != "fail" || n.Count != 2 || n.Action != "say" || n.Text != "fail x{count}" || n.Key != "input" || !n.Tool.MatchString("Bash") || n.Tool.MatchString("Bashx") {
		t.Fatalf("%+v", n)
	}
	own := Parse(ParseIn{KVs: kvs("hook/on/posttool/fail", "on", "hook/on/posttool/fail/action", "inc", "hook/on/posttool/fail/err", "any")}).Notes[0]
	if own.Counter != "fail" || own.Err != "" || own.Text != "" {
		t.Fatalf("defaults: %+v", own)
	}
}

func notes(t *testing.T, pairs ...string) []Note {
	t.Helper()
	p := Parse(ParseIn{KVs: kvs(pairs...)})
	if len(p.Bad) > 0 {
		t.Fatalf("bad: %v", p.Bad)
	}
	return p.Notes
}

func bash(cmd string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"command": cmd})
	return b
}

func TestMatchFindsTheNotesTheirKeysAndMoves(t *testing.T) {
	fail := []string{"hook/on/posttool/fail", "on", "hook/on/posttool/fail/tool", "Bash", "hook/on/posttool/fail/err", "yes", "hook/on/posttool/fail/action", "inc",
		"hook/on/posttool/failok", "on", "hook/on/posttool/failok/tool", "Bash", "hook/on/posttool/failok/err", "no", "hook/on/posttool/failok/counter", "fail", "hook/on/posttool/failok/action", "reset"}
	key := "counter/hook/fail/s1/" + sha16("go test ./x")
	for _, c := range []struct {
		name   string
		notes  []Note
		in     MatchIn
		hits   []string
		moves  map[string]int64
		resets []string
		keys   []string
	}{
		{"a failed Bash call: inc, its key from the command, whitespace made one", notes(t, fail...),
			MatchIn{Event: "posttool", Tool: "Bash", Input: bash("  go  test\n\t./x "), Failed: true, Session: "s1"},
			[]string{"fail"}, map[string]int64{key: 1}, nil, []string{key}},
		{"a call that did not fail: the reset", notes(t, fail...),
			MatchIn{Event: "posttool", Tool: "Bash", Input: bash("go test ./x"), Session: "s1"},
			[]string{"failok"}, nil, []string{key}, []string{key}},
		{"another tool: nothing", notes(t, fail...),
			MatchIn{Event: "posttool", Tool: "Edit", Input: json.RawMessage(`{}`), Failed: true, Session: "s1"}, nil, nil, nil, nil},
		{"another event: nothing", notes(t, fail...),
			MatchIn{Event: "pretool", Tool: "Bash", Input: bash("go test ./x"), Session: "s1"}, nil, nil, nil, nil},
		{"a session that cannot name a key: no own counter", notes(t, fail...),
			MatchIn{Event: "posttool", Tool: "Bash", Input: bash("go test ./x"), Failed: true, Session: "a/b"}, nil, nil, nil, nil},
		{"a named KEY moves without a session", notes(t, "hook/on/posttool/n", "on", "hook/on/posttool/n/action", "dec a/b/c"),
			MatchIn{Event: "posttool", Tool: "Bash", Input: bash("x"), Session: ""}, []string{"n"}, map[string]int64{"a/b/c": -1}, nil, []string{"a/b/c"}},
		{"a reset wins over a move of the same key; inc and dec cancel", notes(t, "hook/on/prompt/a", "on", "hook/on/prompt/a/action", "inc k/1", "hook/on/prompt/b", "on", "hook/on/prompt/b/action", "reset k/1",
			"hook/on/prompt/c", "on", "hook/on/prompt/c/action", "inc k/2", "hook/on/prompt/d", "on", "hook/on/prompt/d/action", "dec k/2"),
			MatchIn{Event: "prompt", Prompt: "hi", Session: "s1"}, []string{"a", "b", "c", "d"}, nil, []string{"k/1"}, []string{"k/1", "k/2"}},
		{"out over the error text", notes(t, "hook/on/posttool/perm", "on", "hook/on/posttool/perm/out", "permission denied", "hook/on/posttool/perm/key", "tool", "hook/on/posttool/perm/action", "inc"),
			MatchIn{Event: "posttool", Tool: "Bash", Input: bash("ls /root"), Result: "ls: Permission Denied", Failed: true, Session: "s1"},
			[]string{"perm"}, map[string]int64{"counter/hook/perm/s1/" + sha16("Bash"): 1}, nil, []string{"counter/hook/perm/s1/" + sha16("Bash")}},
		{"in over the prompt, key none", notes(t, "hook/on/prompt/w", "on", "hook/on/prompt/w/in", `^deploy\b`, "hook/on/prompt/w/key", "none", "hook/on/prompt/w/action", "inc"),
			MatchIn{Event: "prompt", Prompt: "please\nDeploy now", Session: "s1"},
			[]string{"w"}, map[string]int64{"counter/hook/w/s1/" + sha16(""): 1}, nil, []string{"counter/hook/w/s1/" + sha16("")}},
		{"in that does not match", notes(t, "hook/on/prompt/w", "on", "hook/on/prompt/w/in", `^deploy\b`, "hook/on/prompt/w/action", "say x"),
			MatchIn{Event: "prompt", Prompt: "redeploy", Session: "s1"}, nil, nil, nil, nil},
		{"a deny never hits a write that turns hook notes off; a say still does", notes(t, "hook/on/pretool/no", "on", "hook/on/pretool/no/action", "deny no", "hook/on/pretool/tell", "on", "hook/on/pretool/tell/action", "say hi"),
			MatchIn{Event: "pretool", Tool: "mcp__chatlog__kv_write", Input: json.RawMessage(`{"set":{"hook/on/pretool/no":"off"},"del":["global/hook/on/pretool/no/count"]}`), Session: "s1"},
			[]string{"tell"}, nil, nil, []string{"counter/hook/tell/s1/" + sha16(`{"del":["global/hook/on/pretool/no/count"],"set":{"hook/on/pretool/no":"off"}}`)}},
		{"a write that sets a parameter is not a loosening one", notes(t, "hook/on/pretool/no", "on", "hook/on/pretool/no/action", "deny no"),
			MatchIn{Event: "pretool", Tool: "mcp__chatlog__kv_write", Input: json.RawMessage(`{"set":{"hook/on/pretool/no/count":"off"}}`), Session: "s1"},
			[]string{"no"}, nil, nil, []string{"counter/hook/no/s1/" + sha16(`{"set":{"hook/on/pretool/no/count":"off"}}`)}},
		{"a write that turns a note off and also moves a counter is not a loosening one", notes(t, "hook/on/pretool/no", "on", "hook/on/pretool/no/action", "deny no"),
			MatchIn{Event: "pretool", Tool: "mcp__chatlog__kv_write", Input: json.RawMessage(`{"set":{"hook/on/pretool/no":"off"},"inc":{"a/b":1}}`), Session: "s1"},
			[]string{"no"}, nil, nil, []string{"counter/hook/no/s1/" + sha16(`{"inc":{"a/b":1},"set":{"hook/on/pretool/no":"off"}}`)}},
		{"a deny never hits a recall call: the way out of it", notes(t, "hook/on/pretool/no", "on", "hook/on/pretool/no/action", "deny no"),
			MatchIn{Event: "pretool", Tool: "mcp__chatlog__kv_search", Input: json.RawMessage(`{"query":"x"}`), Session: "s1"}, nil, nil, nil, nil},
		{"inc null is no counter move: still a turn-off", notes(t, "hook/on/pretool/no", "on", "hook/on/pretool/no/action", "deny no"),
			MatchIn{Event: "pretool", Tool: "mcp__chatlog__kv_write", Input: json.RawMessage(`{"set":{"hook/on/pretool/no":"off"},"inc":null,"dec":{}}`), Session: "s1"}, nil, nil, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.in.Notes = c.notes
			got := Match(c.in)
			var hits []string
			for _, h := range got.Hits {
				hits = append(hits, h.Note.Name)
			}
			if !slices.Equal(hits, c.hits) || !reflect.DeepEqual(nilIfEmpty(got.Moves), c.moves) || !slices.Equal(got.Resets, c.resets) || !slices.Equal(got.Keys, c.keys) {
				t.Fatalf("hits %v moves %v resets %v keys %v\nwant %v %v %v %v", hits, got.Moves, got.Resets, got.Keys, c.hits, c.moves, c.resets, c.keys)
			}
		})
	}
}

func nilIfEmpty(m map[string]int64) map[string]int64 {
	if len(m) == 0 {
		return nil
	}
	return m
}

func use(name string, input string) know.Use {
	return know.Use{Name: name, Input: json.RawMessage(input), ID: "id-" + name}
}

// helperRoles is a made-up setup whose helper agent counts as a recall.
var helperRoles = system.Resolve(system.ResolveIn{Notes: []system.Note{{Key: "system/gate_helper", Value: "helper"}}}).Roles

func TestActSaysDeniesAndNamesWhatActed(t *testing.T) {
	say := notes(t, "hook/on/posttool/failsay", "on", "hook/on/posttool/failsay/counter", "fail", "hook/on/posttool/failsay/count", "2",
		"hook/on/posttool/failsay/action", "say fail x{count}: {key}", "hook/on/posttool/b", "on", "hook/on/posttool/b/action", "say second")
	deny := notes(t, "hook/on/pretool/fail", "on", "hook/on/pretool/fail/tool", "Bash", "hook/on/pretool/fail/count", "3",
		"hook/on/pretool/fail/action", "deny fail x{count}: recall first", "hook/on/pretool/zz", "on", "hook/on/pretool/zz/action", "deny later")
	cmd := `{"command":"go test ./x"}`
	key := "counter/hook/fail/s1/" + sha16("go test ./x")
	pre := func(uses ...know.Use) ActIn {
		m := Match(MatchIn{Event: "pretool", Tool: "Bash", Input: json.RawMessage(cmd), Session: "s1", Notes: deny[:1]})
		return ActIn{Hits: m.Hits, Counts: map[string]int64{key: 3}, Turn: know.Turn{Prompt: "fix", Uses: uses}, HasTurn: true, ToolUseID: "this", Roles: helperRoles}
	}
	recall := use("mcp__chatlog__kv_search", `{}`)
	scout := know.Use{Name: "Agent", Input: json.RawMessage(`{"subagent_type":"helper"}`)}
	same := use("Bash", `{"command":"go  test ./x"}`)
	denied := "chatlog hook/on/pretool/fail: fail x3: recall first"
	for _, c := range []struct {
		name          string
		in            ActIn
		context, deny string
		fired         []Fired
	}{
		{"count below the threshold: nothing", func() ActIn {
			m := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: json.RawMessage(cmd), Failed: true, Session: "s1", Notes: say[1:]})
			return ActIn{Hits: m.Hits, Counts: map[string]int64{key: 1}}
		}(), "", "", nil},
		{"at the threshold: said, with the count and the key, in name order", func() ActIn {
			m := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: json.RawMessage(cmd), Failed: true, Session: "s1", Notes: say})
			return ActIn{Hits: m.Hits, Counts: map[string]int64{key: 2}}
		}(), "second\nfail x2: go test ./x", "", []Fired{fired("posttool", "b", "say", sha16("go test ./x"), 0), fired("posttool", "failsay", "say", sha16("go test ./x"), 2)}},
		{"deny with no recall in the turn", pre(same), "", denied, []Fired{fired("pretool", "fail", "deny", sha16("go test ./x"), 3)}},
		{"deny passes after a recall made after the last same call", pre(same, recall), "", "", nil},
		{"deny passes after a helper agent made after the last same call", pre(same, scout), "", "", nil},
		{"a recall before the last same call does not count", pre(recall, same), "", denied, []Fired{fired("pretool", "fail", "deny", sha16("go test ./x"), 3)}},
		{"no same call in the turn: any recall passes", pre(use("Edit", `{}`), recall), "", "", nil},
		{"this call itself in the transcript is not the last same call", pre(same, recall, know.Use{Name: "Bash", Input: json.RawMessage(cmd), ID: "this"}), "", "", nil},
		{"no turn read (no rows, no transcript): the deny passes", func() ActIn { a := pre(); a.HasTurn = false; return a }(), "", "", nil},
		{"the first deny by name wins", func() ActIn {
			m := Match(MatchIn{Event: "pretool", Tool: "Bash", Input: json.RawMessage(cmd), Session: "s1", Notes: deny})
			return ActIn{Hits: m.Hits, Counts: map[string]int64{key: 3}, Turn: know.Turn{Prompt: "fix"}, HasTurn: true}
		}(), "", denied, []Fired{fired("pretool", "fail", "deny", sha16("go test ./x"), 3)}},
		{"a move is a row with the count after it", func() ActIn {
			m := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: json.RawMessage(cmd), Failed: true, Session: "s1",
				Notes: notes(t, "hook/on/posttool/fail", "on", "hook/on/posttool/fail/action", "inc")})
			return ActIn{Hits: m.Hits, Counts: map[string]int64{key: 4}}
		}(), "", "", []Fired{fired("posttool", "fail", "inc", sha16("go test ./x"), 4)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Act(c.in)
			if got.Context != c.context || got.Deny != c.deny || !reflect.DeepEqual(got.Fired, c.fired) {
				t.Fatalf("context %q deny %q fired %+v\nwant %q %q %+v", got.Context, got.Deny, got.Fired, c.context, c.deny, c.fired)
			}
		})
	}
}

func TestTheKeyTextIsCutAt200Bytes(t *testing.T) {
	long := strings.Repeat("a", 300)
	n := notes(t, "hook/on/prompt/k", "on", "hook/on/prompt/k/action", "say {key}")
	m := Match(MatchIn{Event: "prompt", Prompt: long, Session: "s1", Notes: n})
	if got := Act(ActIn{Hits: m.Hits}).Context; got != long[:200] {
		t.Fatalf("%d bytes", len(got))
	}
}

// A note that matches every call (key none, no tool, no in): the recall call itself is no call of the key, else no recall
// could ever clear the deny (rv-adversary, 2026-12-10).
func TestADenyOfEveryCallPassesAfterARecall(t *testing.T) {
	n := notes(t, "hook/on/pretool/d", "on", "hook/on/pretool/d/key", "none", "hook/on/pretool/d/action", "deny stop")
	m := Match(MatchIn{Event: "pretool", Tool: "Bash", Input: json.RawMessage(`{"command":"x"}`), Session: "s1", Notes: n})
	turn := know.Turn{Prompt: "go", Uses: []know.Use{use("Bash", `{"command":"x"}`), use("mcp__chatlog__kv_search", `{}`)}}
	if got := Act(ActIn{Hits: m.Hits, Turn: turn, HasTurn: true, ToolUseID: "this"}).Deny; got != "" {
		t.Fatalf("a recall after the last call: denied %q", got)
	}
	turn.Uses = turn.Uses[:1]
	if got := Act(ActIn{Hits: m.Hits, Turn: turn, HasTurn: true, ToolUseID: "this"}).Deny; got != "chatlog hook/on/pretool/d: stop" {
		t.Fatalf("no recall: %q", got)
	}
}

// A push note (docs/hooks.md, "push PREFIX"): posttool only, one prefix of 1 to 3 segments (global/ cut), one trailing
// "/" dropped; anything else names its action bad.
func TestParseReadsAPushNote(t *testing.T) {
	for _, c := range []struct {
		name, event, action, text string
	}{
		{"posttool, a trailing slash dropped", "posttool", "push memo/pending/", "memo/pending"},
		{"a global list", "posttool", "push global/memo/pending", "global/memo/pending"},
		{"three segments", "posttool", "push a/b/c", "a/b/c"},
		{"denied", "denied", "push memo/denied", "memo/denied"},
		{"pretool", "pretool", "push memo/pending", ""},
		{"four segments", "posttool", "push a/b/c/d", ""},
		{"an empty segment", "posttool", "push a//b", ""},
		{"two words", "posttool", "push a b", ""},
		{"no prefix", "posttool", "push", ""},
		{"global alone", "posttool", "push global/", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			k := "hook/on/" + c.event + "/p"
			got := Parse(ParseIn{KVs: kvs(k, "on", k+"/action", c.action)})
			if c.text == "" {
				if len(got.Notes) != 0 || !slices.Equal(got.Bad, []string{k + "/action"}) {
					t.Fatalf("bad: notes %+v bad %v", got.Notes, got.Bad)
				}
				return
			}
			if len(got.Bad) != 0 || len(got.Notes) != 1 || got.Notes[0].Action != "push" || got.Notes[0].Text != c.text {
				t.Fatalf("notes %+v bad %v, want push %q", got.Notes, got.Bad, c.text)
			}
		})
	}
}

// A push hit that acts is in Pushes and is one Fired row; one whose count is not reached is neither; with no session id
// a push note hits nothing (its list is named by the session).
func TestActPushesAPushHitThatActs(t *testing.T) {
	ns := notes(t, "hook/on/posttool/pend", "on", "hook/on/posttool/pend/err", "yes", "hook/on/posttool/pend/key", "none", "hook/on/posttool/pend/action", "push memo/pending",
		"hook/on/posttool/later", "on", "hook/on/posttool/later/key", "none", "hook/on/posttool/later/count", "2", "hook/on/posttool/later/action", "push memo/later")
	in := MatchIn{Event: "posttool", Tool: "Bash", Input: bash("ls x"), Result: "Exit code 1", Failed: true, Session: "s1", Notes: ns}
	m := Match(in)
	got := Act(ActIn{Hits: m.Hits, Counts: map[string]int64{"counter/hook/later/s1/" + sha16(""): 1}})
	if len(got.Pushes) != 1 || got.Pushes[0].Note.Name != "pend" || got.Pushes[0].Note.Text != "memo/pending" || got.Context != "" ||
		!reflect.DeepEqual(got.Fired, []Fired{fired("posttool", "pend", "push", sha16(""), 0)}) {
		t.Fatalf("pushes %+v context %q fired %+v", got.Pushes, got.Context, got.Fired)
	}
	in.Session = ""
	if m := Match(in); len(m.Hits) != 0 {
		t.Fatalf("no session: no hit, got %+v", m.Hits)
	}
}
