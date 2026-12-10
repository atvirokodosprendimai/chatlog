// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/gate"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// raw runs one event and returns the bytes Claude Code would read; an error is the log's, as in the command.
func (r *rig) raw(event, js string) string {
	r.t.Helper()
	var out bytes.Buffer
	Run(context.Background(), event, strings.NewReader(js), &out, r.d)
	return out.String()
}

func TestNoGateOnLeavesEveryAnswerAsItWas(t *testing.T) {
	r := newRig(t)
	tp := r.transcript(userLine, editLine)
	pre := fmt.Sprintf(`{"session_id":"s1","tool_name":"Edit","tool_use_id":"u","tool_input":{"file_path":"a"},"transcript_path":%q}`, tp)
	if got := r.raw("PreToolUse", pre); got != "" {
		t.Fatalf("no gate, no situation: PreToolUse says nothing, got %q", got)
	}
	if got := r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q}`, tp)); got != "" {
		t.Fatalf("Stop says nothing: %q", got)
	}
	r.kv("hook/gate/act", "on")
	r.kv("hook/gate/act", "off")
	if got := r.raw("PreToolUse", pre); got != "" {
		t.Fatalf("the off note turns the gate off again: %q", got)
	}
}

func TestTheActGateRefusesInTheShapeClaudeCodeReads(t *testing.T) {
	r := newRig(t)
	r.kv("hook/gate/act", "on", "hook/gate/act/autorecall", "off")
	tp := r.transcript(userLine, editLine)
	got := r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Write","tool_use_id":"u","tool_input":{"file_path":"b"},"transcript_path":%q}`, tp))
	var o struct {
		H struct {
			Event    string `json:"hookEventName"`
			Decision string `json:"permissionDecision"`
			Reason   string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(got), &o); err != nil || o.H.Event != "PreToolUse" || o.H.Decision != "deny" || !strings.HasPrefix(o.H.Reason, "chatlog gate act:") {
		t.Fatalf("not the deny Claude Code reads (%v): %s", err, got)
	}
	evs := r.events()
	if len(evs) != 1 || evs[0].DurationMs == nil || evs[0].Output != "[refused by chatlog gate act]" {
		t.Fatalf("a refused call is recorded and closed, saying why: %+v", evs)
	}
	recalled := r.transcript(userLine, `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__chatlog__kv_search","input":{"query":"x"}}]}}`)
	if got := r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Write","tool_use_id":"u2","tool_input":{},"transcript_path":%q}`, recalled)); got != "" {
		t.Fatalf("after a recall the call passes: %q", got)
	}
}

func TestASubagentIsJudgedByItsOwnTurn(t *testing.T) {
	r := newRig(t)
	r.kv("hook/gate/act", "on", "hook/gate/act/autorecall", "off")
	main := r.transcript(userLine, editLine) // main made no recall: a fallback to main's turn would refuse
	sub := filepath.Join(strings.TrimSuffix(main, ".jsonl"), "subagents")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	brief := `{"type":"user","isSidechain":true,"message":{"role":"user","content":"do the task"}}`
	recall := `{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"tool_use","name":"mcp__chatlog__kv_search","input":{}}]}}`
	for id, body := range map[string]string{"a1": brief + "\n" + recall + "\n", "a3": brief + "\n"} {
		if err := os.WriteFile(filepath.Join(sub, "agent-"+id+".jsonl"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	call := func(id string) string {
		return r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","agent_id":%q,"tool_name":"Edit","tool_use_id":"u-%s","tool_input":{},"transcript_path":%q}`, id, id, main))
	}
	if got := call("a1"); strings.Contains(got, "deny") {
		t.Fatalf("the subagent's own recall counts: %q", got)
	}
	if got := call("a3"); !strings.Contains(got, "deny") {
		t.Fatalf("a subagent with no recall of its own is refused: %q", got)
	}
	if got := call("a2"); strings.Contains(got, "deny") {
		t.Fatalf("a subagent whose transcript is not there is not judged by main's: %q", got)
	}
	if got := call("../../x"); strings.Contains(got, "deny") {
		t.Fatalf("an id that is not a plain name names no file: %q", got)
	}
}

func TestTheRecallGateBlocksTheStopOnce(t *testing.T) {
	r := newRig(t)
	r.kv("hook/gate/recall", "on")
	tp := r.transcript(`{"type":"user","message":{"role":"user","content":"why did it fail?"}}`, editLine)
	got := r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q}`, tp))
	if !strings.Contains(got, `"decision":"block"`) || !strings.Contains(got, `"reason":"chatlog gate recall:`) {
		t.Fatalf("block shape: %s", got)
	}
	if got := r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q,"stop_hook_active":true}`, tp)); got != "" {
		t.Fatalf("once: %s", got)
	}
}

func TestTheWakeGateReadsTheOwedWakeAndTheContext(t *testing.T) {
	r := wakeRig(t)
	r.kvIn("global", map[string]string{"hook/gate/wake": "on"})
	r.start("/u/a", "compact")
	small := r.transcript(userLine, `{"type":"assistant","message":{"content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":2,"cache_read_input_tokens":9000,"cache_creation_input_tokens":0}}}`)
	edit := func(tp string) string {
		return r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","cwd":"/u/a","tool_name":"Edit","tool_use_id":"u","tool_input":{},"transcript_path":%q}`, tp))
	}
	if got := edit(small); !strings.Contains(got, "WAKE NOT DONE") || !strings.Contains(got, "deny") {
		t.Fatalf("owed, 4%% used: refused: %s", got)
	}
	big := r.transcript(userLine, editLine) // 130k of 200k
	if got := edit(big); strings.Contains(got, "deny") {
		t.Fatalf("a context that already holds a load passes: %s", got)
	}
	r.done("path:/u/a", "LOADED files=1/1")
	if got := edit(small); strings.Contains(got, "deny") {
		t.Fatalf("done: passes: %s", got)
	}
}

func TestABadGateNoteIsNamedAtThePrompt(t *testing.T) {
	r := newRig(t)
	r.kv("hook/gate/look", "on", "hook/gate/look/n", "many")
	got, err := r.prompt("s1", "hello there friend", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "kv rules NOT read") || !strings.Contains(got, "hook/gate/look/n") {
		t.Fatalf("bad gate note named: %q", got)
	}
}

// What the island hook did, as notes: a situation fired by the prompt's words prints the notes linked to the object its
// recall note names, values and all; without that note it prints what it always did.
func TestASituationsRecallNotePrintsTheLinkedNotesValues(t *testing.T) {
	r := newRig(t)
	r.kv("sit/webshop", "the webshop island | read what kv knows before acting", "sit/webshop/words/1", `webshop|\bws\b`,
		"fact/webshop/db", "prod db is pg15 on host b -> chat:12", "known/webshop/cache", "the cache lies after a deploy")
	if err := r.d.Store.KVLink(context.Background(), "unknown", []store.Link{{S: "fact/webshop/db", P: "applies_to", O: "island/webshop"}, {S: "known/webshop/cache", P: "applies_to", O: "island/webshop"}}, nil); err != nil {
		t.Fatal(err)
	}
	before, err := r.prompt("s1", "what broke on the webshop today", "")
	if err != nil || !strings.Contains(before, "situation sit/webshop") || strings.Contains(before, "pg15") {
		t.Fatalf("no recall note: the situation as before, no values: %v %q", err, before)
	}
	r.kv("sit/webshop/recall", "island/webshop")
	got, err := r.prompt("s1", "what broke on the webshop today", "")
	for _, w := range []string{"What kv knows about island/webshop", "fact/webshop/db: prod db is pg15 on host b -> chat:12", "known/webshop/cache: the cache lies after a deploy"} {
		if err != nil || !strings.Contains(got, w) {
			t.Fatalf("%q missing (%v):\n%s", w, err, got)
		}
	}
	if other, _ := r.prompt("s1", "deploy the blog please now", ""); strings.Contains(other, "What kv knows") {
		t.Fatalf("a prompt that does not name it: nothing: %q", other)
	}
}

// The act gate's autorecall through the PreToolUse handler (internal/gate/autorecall_words.md): the first acting call
// of a turn with no recall is searched for and passes with one line; a later acting call of the same turn is not
// searched again.
func TestActAutoRecallSearchesOnceAndPasses(t *testing.T) {
	r := newRig(t)
	r.kv("hook/gate/act", "on", "rule/deploy-conf", "deploy: copy the app conf first", "fact/deploy-conf", "deploy: copy the app conf first")
	var asked []string
	r.d.Recall = func(_ context.Context, _, q string, _ int) ([]search.KVHit, error) {
		asked = append(asked, q)
		return []search.KVHit{{KV: store.KV{Key: "lesson/meaning"}, Score: 0.8}, {KV: store.KV{Key: "fact/other"}, Score: 0.99}, {KV: store.KV{Key: "known/low"}, Score: 0.5}}, nil
	}
	agent := `{"session_id":"s1","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"deploy app conf","prompt":"copy the conf first","subagent_type":"general-purpose"},"transcript_path":%q}`
	got := r.raw("PreToolUse", fmt.Sprintf(agent, r.transcript(userLine)))
	want := `{"hookSpecificOutput":{"additionalContext":"memory (act gate recall): rule/deploy-conf lesson/meaning","hookEventName":"PreToolUse"}}` + "\n"
	if got != want {
		t.Fatalf("passes with the line:\n got %s\nwant %s", got, want)
	}
	if len(asked) != 1 || asked[0] != "deploy app conf\ncopy the conf first" {
		t.Fatalf("one meaning search over the action's text: %q", asked)
	}
	later := r.transcript(userLine, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Agent","input":{"description":"deploy app conf","subagent_type":"general-purpose"}}]}}`)
	if got := r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Write","tool_use_id":"t2","tool_input":{"file_path":"x","content":"y"},"transcript_path":%q}`, later)); got != "" || len(asked) != 1 {
		t.Fatalf("a later acting call of the turn: no search, no line: %q %q", got, asked)
	}
}

// autorecall off is the refusal of before, byte for byte; a search that cannot run passes and says why.
func TestActAutoRecallOffRefusesAndAFailedSearchPasses(t *testing.T) {
	r := newRig(t)
	r.kv("hook/gate/act", "on", "hook/gate/act/autorecall", "off")
	tp := r.transcript(userLine)
	pre := fmt.Sprintf(`{"session_id":"s1","tool_name":"Write","tool_use_id":"u","tool_input":{},"transcript_path":%q}`, tp)
	want := `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"chatlog gate act: recall FIRST in this turn: chat_search the user's own words and kv_search the subject (or start a scout agent), then this action (hook/gate/act = off turns this gate off)."}}` + "\n"
	if got := r.raw("PreToolUse", pre); got != want {
		t.Fatalf("off: the refusal of before:\n got %s\nwant %s", got, want)
	}
	r.kv("hook/gate/act/autorecall", "ON")
	r.d.Recall = func(context.Context, string, string, int) ([]search.KVHit, error) {
		return nil, errors.New("embedder down")
	}
	var out bytes.Buffer
	err := Run(context.Background(), "PreToolUse", strings.NewReader(pre), &out, r.d)
	if !strings.Contains(out.String(), `"additionalContext":"memory (act gate recall): not searched (meaning: embedder down)"`) || strings.Contains(out.String(), "deny") {
		t.Fatalf("a search that cannot run: the call passes and says why: %s", out.String())
	}
	if err == nil || !strings.Contains(err.Error(), "embedder down") {
		t.Fatalf("the failure goes to the log: %v", err)
	}
}

// gate cannot import hookon: its cap on the action's text is the same number as the hook's cut.
func TestTheActionTextCapIsTheQueryCut(t *testing.T) {
	if gate.MaxActionText != hookon.MaxQuery {
		t.Fatalf("gate.MaxActionText %d, hookon.MaxQuery %d", gate.MaxActionText, hookon.MaxQuery)
	}
}

// One PreToolUse shares one search deadline (recallBudget from the event's start) between act's autorecall and the hook
// notes' rags (R2 2): act's meaning search may take half of it, the rags the rest, so a slow embedder never leaves the
// rag on a context the hook's own budget already ended.
func TestActRecallAndTheRagShareOneSearchDeadline(t *testing.T) {
	old := recallBudget
	recallBudget = 400 * time.Millisecond
	defer func() { recallBudget = old }()
	r := newRig(t)
	r.kv("hook/gate/act", "on", "hook/on/pretool/r", "on", "hook/on/pretool/r/action", "rag")
	var deadlines []time.Time
	r.d.Recall = func(ctx context.Context, _, _ string, _ int) ([]search.KVHit, error) {
		dl, ok := ctx.Deadline()
		if !ok {
			t.Error("a meaning search with no deadline")
		}
		deadlines = append(deadlines, dl)
		<-ctx.Done() // an embedder that never answers
		return nil, ctx.Err()
	}
	r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"deploy app conf","prompt":"copy the conf first","subagent_type":"general-purpose"},"transcript_path":%q}`, r.transcript(userLine)))
	if len(deadlines) != 2 {
		t.Fatalf("act's search and the rag's: %d meaning searches", len(deadlines))
	}
	if gap := deadlines[1].Sub(deadlines[0]); gap <= 0 || gap > recallBudget/2 {
		t.Fatalf("act's meaning search ends at half the shared budget, the rag's at its end: they end %v apart", gap)
	}
}

// act's autorecall reads this project's notes and the global ones only, never a project it uses (store.UsesKey): words
// without store.WithUses, meaning without RecallAsksUses (R2 4).
func TestActRecallDoesNotReachUsedProjects(t *testing.T) {
	r := newRig(t)
	ctx, st := context.Background(), r.d.Store
	project := r.d.project(Input{})
	deploy := "dddd444" + strings.Repeat("0", 33)
	if err := st.AddAlias(ctx, deploy, "deployments"); err != nil {
		t.Fatal(err)
	}
	for p, set := range map[string]map[string]string{
		"deployments": {"rule/deploy-conf": "deploy: copy the app conf first"},
		project:       {"hook/gate/act": "on", store.UsesKey: "deployments"},
	} {
		if _, err := st.KVWrite(ctx, p, set, nil); err != nil {
			t.Fatal(err)
		}
	}
	var asked []bool
	r.d.Recall = func(ctx context.Context, _, _ string, _ int) ([]search.KVHit, error) {
		asked = append(asked, RecallAsksUses(ctx))
		return nil, nil
	}
	got := r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"deploy app conf","prompt":"copy the conf first","subagent_type":"general-purpose"},"transcript_path":%q}`, r.transcript(userLine)))
	if !strings.Contains(got, `"additionalContext":"memory (act gate recall): none found for this action"`) {
		t.Fatalf("a used project's note is not said: %s", got)
	}
	if len(asked) != 1 || asked[0] {
		t.Fatalf("the meaning search does not ask for the used projects: %v", asked)
	}
}
