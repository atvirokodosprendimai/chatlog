// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/redact"
)

// A call that names a dotenv file keeps none of what it printed, failed or not, as its tool row (outputField).
func TestPushItemHidesWhatADotenvCallPrinted(t *testing.T) {
	for _, failed := range []bool{true, false} {
		in := failIn("DB_PASS=hunter2longvalue")
		in.Failed, in.Input = failed, json.RawMessage(`{"command":"cat .env"}`)
		got := pushItem(in)
		if strings.Contains(got.Item+got.Body, "hunter2") || !strings.Contains(got.Body, redact.DotenvOutput) {
			t.Fatalf("failed=%v: item %q body %q", failed, got.Item, got.Body)
		}
	}
}

// The item never holds kvq's separator, even after a run of pipes that one replace pass would leave one of.
func TestPushItemHasNoSeparatorAfterARunOfPipes(t *testing.T) {
	for _, r := range []string{"a | | | b", "x | | y", "a | b"} {
		in := failIn(r)
		in.Tool = "Bash | | x"
		if got := pushItem(in); strings.Contains(got.Item, " | ") {
			t.Fatalf("%q: item %q", r, got.Item)
		}
	}
}
