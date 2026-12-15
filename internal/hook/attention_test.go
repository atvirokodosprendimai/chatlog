// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"slices"
	"strings"
	"testing"
)

// attentionNotes are made-up points and weights as the person keeps them (global notes under attention/), and the two
// hook notes that turn the action on, the stop one in mode.
func (r *rig) attentionNotes(mode string) {
	r.t.Helper()
	r.kv("global/attention/p/cut-out", `30 :: \bcutx\b`, "global/attention/p/quiet", "20 :: never seen here",
		"global/attention/src/his", "40", "global/attention/src/deny", "25", "global/attention/src/error", "15",
		"hook/on/prompt/attention", "on", "hook/on/prompt/attention/action", "attention",
		"hook/on/stop/attention", "on", "hook/on/stop/attention/action", "attention", "hook/on/stop/attention/mode", mode)
}

// turnOne is one turn of a made-up session: a prompt naming the point, a call that fails naming it, an answer that
// does not.
func (r *rig) turnOne() {
	r.t.Helper()
	r.raw("UserPromptSubmit", `{"session_id":"s1","prompt":"please keep cutx away. thanks"}`)
	r.raw("PreToolUse", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"ls | cutx"}}`)
	r.raw("PostToolUseFailure", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"ls | cutx"},"error":"cutx: exit 1"}`)
	r.raw("Stop", `{"session_id":"s1","last_assistant_message":"done"}`)
}

func rowsOf(r *rig, tool string) []string {
	var out []string
	for _, row := range r.hookOnRows() {
		if strings.HasPrefix(row, tool+" | ") {
			out = append(out, strings.TrimPrefix(row, tool+" | "))
		}
	}
	return out
}

// The prompt's context carries the two lines scored from the session's own rows: two prompts (his, 40) and one failed
// call (error, 15) hit cut-out: 40 + 3*3 + 30 = 79, never named, at turn 2; the point with no hit is not listed.
func TestAttentionLinesAtThePromptComeFromTheSessionsRows(t *testing.T) {
	r := newRig(t)
	r.attentionNotes("log")
	r.turnOne()
	got, err := r.run("UserPromptSubmit", `{"session_id":"s1","prompt":"again cutx"}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"attention: 79 cut-out\nneglected: 79 cut-out (2)"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the prompt's context lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "quiet") {
		t.Fatalf("a point with no hit is listed:\n%s", got)
	}
}

// With no hit the lines say so, never a made-up list; a point note that does not read is named at the prompt.
func TestAttentionLinesWithNoHitSayNone(t *testing.T) {
	r := newRig(t)
	r.attentionNotes("log")
	r.kv("global/attention/p/broken", "no cons here")
	got, err := r.run("UserPromptSubmit", `{"session_id":"s2","prompt":"hello there"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "attention: none from hook\nneglected: none") || !strings.Contains(got, "attention/p/broken") {
		t.Fatalf("no hit, the bad note named: %q", got)
	}
}

// At stop in mode log an answer without the lines passes and the verdict is the HookOn row (what it missed, counted);
// an answer with them is a row with count 0.
func TestAttentionAtStopInModeLogRecordsAndPasses(t *testing.T) {
	r := newRig(t)
	r.attentionNotes("log")
	r.turnOne()
	if _, err := r.run("UserPromptSubmit", `{"session_id":"s1","prompt":"again cutx"}`); err != nil {
		t.Fatal(err)
	}
	if got := r.raw("Stop", `{"session_id":"s1","last_assistant_message":"no lines here"}`); strings.Contains(got, "block") {
		t.Fatalf("mode log blocked: %s", got)
	}
	if _, err := r.run("UserPromptSubmit", `{"session_id":"s1","prompt":"once more"}`); err != nil {
		t.Fatal(err)
	}
	r.raw("Stop", `{"session_id":"s1","last_assistant_message":"attention: 79 cut-out\nneglected: 79 cut-out (1)"}`)
	rows := rowsOf(r, "stop/attention")
	// rows[0] is turnOne's own stop; the two after it are this test's
	if len(rows) != 3 || !strings.HasPrefix(rows[1], "attention-miss key=") || !strings.HasSuffix(rows[1], "count=2") ||
		!strings.HasPrefix(rows[2], "attention key=") || !strings.HasSuffix(rows[2], "count=0") {
		t.Fatalf("stop rows: %q", rows)
	}
}

// In mode block an answer without the lines is refused with the expected lines, once: a stop a hook already blocked
// passes.
func TestAttentionAtStopInModeBlockRefusesOnce(t *testing.T) {
	r := newRig(t)
	r.attentionNotes("block")
	r.turnOne()
	if _, err := r.run("UserPromptSubmit", `{"session_id":"s1","prompt":"again cutx"}`); err != nil {
		t.Fatal(err)
	}
	got := r.raw("Stop", `{"session_id":"s1","last_assistant_message":"attention: none"}`)
	for _, want := range []string{`"decision":"block"`, "attention lines missing or wrong: cut-out", `attention: 79 cut-out\nneglected: 79 cut-out (2)`} {
		if !strings.Contains(got, want) {
			t.Fatalf("block lacks %q: %s", want, got)
		}
	}
	if got := r.raw("Stop", `{"session_id":"s1","last_assistant_message":"attention: none","stop_hook_active":true}`); strings.Contains(got, "block") {
		t.Fatalf("blocked twice: %s", got)
	}
	if rows := rowsOf(r, "stop/attention"); !slices.ContainsFunc(rows, func(s string) bool { return strings.HasPrefix(s, "block key=") }) {
		t.Fatalf("no block row: %q", rows)
	}
}

// A call whose output only mentions hooks or a refusal is no deny: only the hook's own marks count.
func TestAttentionCountsOnlyMarkedRefusals(t *testing.T) {
	r := newRig(t)
	r.kv("global/attention/p/hooks", "0 :: hook", "global/attention/src/his", "0", "global/attention/src/deny", "70",
		"hook/on/prompt/attention", "on", "hook/on/prompt/attention/action", "attention")
	r.raw("UserPromptSubmit", `{"session_id":"s1","prompt":"go"}`)
	r.raw("PreToolUse", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"cat a"}}`)
	r.raw("PostToolUse", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"cat a"},"tool_response":"the hook refused nothing; denied none"}`)
	got, err := r.run("UserPromptSubmit", `{"session_id":"s1","prompt":"next"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "attention: none from hook") {
		t.Fatalf("an unmarked output counted as a refusal: %q", got)
	}
}

// When Claude Code sends no last_assistant_message the Stop row keeps the transcript's answer.
func TestAStopRowFallsBackToTheTranscriptsAnswer(t *testing.T) {
	r := newRig(t)
	tp := r.transcript(userLine, `{"type":"assistant","message":{"content":[{"type":"text","text":"the answer names cutx"}]}}`)
	r.raw("Stop", `{"session_id":"s1","transcript_path":"`+tp+`"}`)
	var stops []string
	for _, e := range r.events() {
		if e.Event == "Stop" {
			stops = append(stops, e.Input)
		}
	}
	if len(stops) != 1 || stops[0] != "the answer names cutx" {
		t.Fatalf("the stop row's input: %q", stops)
	}
}

// A subagent's hand-back frame that the harness writes into two prompts is machine text, not a sentence the person
// repeats: the prompt's context holds no 'his:' item for it.
func TestAttentionSkipsHarnessFramesInPrompts(t *testing.T) {
	r := newRig(t)
	r.attentionNotes("log")
	frame := `[subagent hand-back] The text below is the final report of a made-up helper. The report follows: done`
	r.raw("UserPromptSubmit", `{"session_id":"s3","prompt":"`+frame+`"}`)
	r.raw("UserPromptSubmit", `{"session_id":"s3","prompt":"`+frame+`"}`)
	got, err := r.run("UserPromptSubmit", `{"session_id":"s3","prompt":"`+frame+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "attention: none from hook") || strings.Contains(got, "his:") {
		t.Fatalf("a hand-back frame counted as the person's sentence: %q", got)
	}
}

// A score marks note that does not compile fails ReadPatternsWith before it reaches the skip: attention goes on with
// no skip (every prompt the person's) and the prompt names the broken note, never a silence.
func TestAttentionGoesOnWhenTheScoreMarksDoNotRead(t *testing.T) {
	r := newRig(t)
	r.attentionNotes("log")
	r.kv("global/hooks/score/marks", "(")
	r.turnOne()
	got, err := r.run("UserPromptSubmit", `{"session_id":"s1","prompt":"again cutx"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "attention: 79 cut-out") || !strings.Contains(got, "hooks/score/marks") {
		t.Fatalf("attention silent or the broken note not named: %q", got)
	}
}

// The other frames of the real role default (a cross-session message, an agent message) are no sentence of the person.
func TestAttentionSkipsTheOtherDefaultFrames(t *testing.T) {
	r := newRig(t)
	r.attentionNotes("log")
	for i := 0; i < 2; i++ {
		r.raw("UserPromptSubmit", `{"session_id":"s4","prompt":"Another Claude session sent: made-up text"}`)
		r.raw("UserPromptSubmit", `{"session_id":"s4","prompt":"<agent-message from=\"x\">made-up</agent-message>"}`)
	}
	got, err := r.run("UserPromptSubmit", `{"session_id":"s4","prompt":"hello there"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "attention: none from hook") || strings.Contains(got, "his:") {
		t.Fatalf("a harness frame counted as the person's sentence: %q", got)
	}
}

// A prompt whose frame spans two lines is matched with its newline made a space (PromptLine, as the score reads it).
func TestAttentionMatchesAMultiLineFrameAsOneLine(t *testing.T) {
	r := newRig(t)
	r.attentionNotes("log")
	r.kv("global/hooks/score/skip", `^\[subagent hand-back\] line one line two$`)
	for i := 0; i < 2; i++ {
		r.raw("UserPromptSubmit", `{"session_id":"s5","prompt":"[subagent hand-back] line one\nline two"}`)
	}
	got, err := r.run("UserPromptSubmit", `{"session_id":"s5","prompt":"hello there"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "attention: none from hook") || strings.Contains(got, "his:") {
		t.Fatalf("a two-line frame counted as the person's sentence: %q", got)
	}
}

// A hooks/score/skip note replaces the role: its frame is skipped and the default frames are now counted.
func TestAttentionSkipNoteReplacesTheRole(t *testing.T) {
	r := newRig(t)
	r.attentionNotes("log")
	r.kv("global/hooks/score/skip", "^made-up-frame:")
	for i := 0; i < 2; i++ {
		r.raw("UserPromptSubmit", `{"session_id":"s6","prompt":"made-up-frame: x"}`)
		r.raw("UserPromptSubmit", `{"session_id":"s6","prompt":"[subagent hand-back] made-up report"}`)
	}
	got, err := r.run("UserPromptSubmit", `{"session_id":"s6","prompt":"hello there"}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "made-up-frame") || !strings.Contains(got, "his: [subagent hand-back] made-up report") {
		t.Fatalf("the note did not replace the role: %q", got)
	}
}
