// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// hookCall posts body to /hook on h and answers the status and the body.
func hookCall(h http.Handler, body string) (int, string) {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, HookPath, strings.NewReader(body)))
	return w.Code, w.Body.String()
}

// POST /hook hands the request to Serve's Hook as sent (the input untouched) and answers its out byte for byte.
func TestHookRouteRunsTheHookAndAnswersItsOut(t *testing.T) {
	var got []HookRequest
	out := "{\"hookSpecificOutput\":{\"additionalContext\":\"a <b> & \\\"c\\\"\\nė\"}}\n"
	h := Serve(ServeIn{Hook: func(_ context.Context, r HookRequest) (HookAnswer, error) {
		got = append(got, r)
		return HookAnswer{Out: out}, nil
	}})
	input := `{"session_id":"s1", "cwd":"/x/y","tool_name":"Bash"}`
	code, body := hookCall(h, `{"event":"PostToolUseFailure","input":`+input+`,"project":"p1","know_hook":"k","entrypoint":"cli"}`)
	var a HookAnswer
	if code != 200 || json.Unmarshal([]byte(body), &a) != nil || a.Out != out {
		t.Fatalf("the hook's out byte for byte: %d %q", code, body)
	}
	if len(got) != 1 || got[0].Event != "PostToolUseFailure" || string(got[0].Input) != input || got[0].Project != "p1" ||
		got[0].KnowHook != "k" || got[0].Entrypoint != "cli" {
		t.Fatalf("the request as sent, once: %+v", got)
	}
}

// A server given no Hook answers /hook 404, whatever the body, as a server from before /hook does: the client falls back.
func TestHookRouteWithoutHookIs404(t *testing.T) {
	h := Serve(ServeIn{})
	for _, body := range []string{`{"event":"Stop","input":{}}`, `{"evnt":"Stop"}`, `not json`} {
		if code, b := hookCall(h, body); code != http.StatusNotFound {
			t.Fatalf("%s: want 404, got %d %q", body, code, b)
		}
	}
}

// An unknown field is refused (400, naming it) and the hook never runs: a misspelt field never runs as its default.
func TestHookRouteRefusesUnknownFields(t *testing.T) {
	ran := 0
	h := Serve(ServeIn{Hook: func(context.Context, HookRequest) (HookAnswer, error) { ran++; return HookAnswer{}, nil }})
	if code, body := hookCall(h, `{"event":"Stop","input":{},"projekt":"p1"}`); code != http.StatusBadRequest || !strings.Contains(body, "projekt") || ran != 0 {
		t.Fatalf("want 400 naming projekt, hook not run: %d %q ran=%d", code, body, ran)
	}
}

// An input that is not a JSON object (absent, null, a list, a string) is refused (400) before the hook runs: nothing
// ran, so the client handles the event itself, as for any 400.
func TestHookRouteRefusesAnInputThatIsNotAnObject(t *testing.T) {
	ran := 0
	h := Serve(ServeIn{Hook: func(context.Context, HookRequest) (HookAnswer, error) { ran++; return HookAnswer{}, nil }})
	for _, body := range []string{`{"event":"Stop"}`, `{"event":"Stop","input":null}`, `{"event":"Stop","input": null }`, `{"event":"Stop","input":[]}`, `{"event":"Stop","input":"x"}`} {
		if code, b := hookCall(h, body); code != http.StatusBadRequest || ran != 0 {
			t.Fatalf("%s: want 400, hook not run: %d %q ran=%d", body, code, b, ran)
		}
	}
}
