package mcpserver

import (
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
)

func call(args map[string]any) mcp.CallToolRequest {
	return mcp.CallToolRequest{Params: mcp.CallToolParams{Arguments: args}}
}

func TestKVWriteRequestRefusesAGuardOfTheWrongTypeInsteadOfDroppingIt(t *testing.T) {
	for name, args := range map[string]map[string]any{
		"if_absent a string":    {"set": map[string]any{"a": "v"}, "if_absent": "a"},
		"if_absent not strings": {"set": map[string]any{"a": "v"}, "if_absent": []any{1}},
		"if_value a string":     {"set": map[string]any{"a": "v"}, "if_value": "a=v"},
		"if_value not strings":  {"set": map[string]any{"a": "v"}, "if_value": map[string]any{"a": 1}},
		"body not strings":      {"set": map[string]any{"a": "v"}, "body": map[string]any{"a": 1}},
		"body a string":         {"set": map[string]any{"a": "v"}, "body": "text"},
		"set a string":          {"set": "a"},
		"del a string":          {"set": map[string]any{"a": "v"}, "del": "b"},
		"unknown argument":      {"set": map[string]any{"a": "v"}, "key": "x"},
	} {
		if _, err := kvWriteRequest(call(args), "p"); err == nil {
			t.Errorf("%s: a condition that is not understood must not become an unconditional write", name)
		}
	}
	req, err := kvWriteRequest(call(map[string]any{"set": map[string]any{"a": "v"}, "if_absent": []any{"a"}, "if_value": map[string]any{"b": "w"}}), "p")
	if err != nil || len(req.IfAbsent) != 1 || req.IfValue["b"] != "w" || req.Set["a"] != "v" {
		t.Fatalf("%+v %v", req, err)
	}
}

// follow is a whole depth 0..10: 2.5 is not read as 2, 11 and -1 are refused before any call, and 5 reaches the request.
func TestKVReadRequestTakesAWholeDepthUpTo10(t *testing.T) {
	for _, bad := range []any{2.5, 11, -1, 1e30, "3.5"} {
		if _, err := kvReadRequest(call(map[string]any{"follow": bad}), "p"); err == nil || !strings.Contains(err.Error(), "0..10 (5 recommended)") {
			t.Errorf("follow %v: %v", bad, err)
		}
	}
	for good, want := range map[any]int{0: 0, 1: 1, 5.0: 5, 10: 10, "5": 5} {
		req, err := kvReadRequest(call(map[string]any{"follow": good, "keys": []any{"a"}}), "p")
		if err != nil || req.Project != "p" || len(req.Keys) != 1 || req.Follow != want {
			t.Errorf("follow %v: %+v %v", good, req, err)
		}
	}
	if req, _ := kvReadRequest(call(map[string]any{"inverse": 1}), "p"); !req.Inverse {
		t.Fatalf("inverse 1: %+v", req)
	}
}

// The rank's arguments reach the request as given, and a wrong type is refused, never read as a plain walk or the default.
func TestKVReadRequestTakesTheRankArgumentsStrictly(t *testing.T) {
	for _, rerank := range []any{true, 1, 1.0} {
		if req, err := kvReadRequest(call(map[string]any{"context": "what", "rerank": rerank, "limit": 7.0}), "p"); err != nil || req.Context != "what" || !req.Rerank || req.Limit != 7 {
			t.Fatalf("context, rerank %v, limit: %+v %v", rerank, req, err)
		}
	}
	for name, bad := range map[string]any{"context": 5.0, "rerank": "yes", "limit": 2.5} {
		if _, err := kvReadRequest(call(map[string]any{name: bad}), "p"); err == nil || !strings.Contains(err.Error(), "context is a string") {
			t.Errorf("%s %v: %v", name, bad, err)
		}
	}
}
