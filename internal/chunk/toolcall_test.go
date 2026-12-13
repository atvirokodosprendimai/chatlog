// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package chunk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// A stored exchange keeps each tool call's start, duration and failure, read from the transcript's own times; the history read from
// the transcript keeps no dotenv content, only the file's name.
func TestStoredHistoryFromTranscript(t *testing.T) {
	rows := []struct {
		name  string
		lines []string
		want  []string
		lack  []string
	}{
		{
			name: "tool calls keep time, duration and error",
			lines: []string{
				`{"type":"user","uuid":"u1","sessionId":"s","timestamp":"2026-11-08T09:00:00Z","origin":{"kind":"human"},"message":{"content":"run it"}}`,
				`{"type":"assistant","uuid":"a1","sessionId":"s","timestamp":"2026-11-08T09:00:01Z","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"make"}}]}}`,
				`{"type":"user","uuid":"r1","sessionId":"s","timestamp":"2026-11-08T09:00:03.5Z","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"exit 2"}]}}`,
				`{"type":"assistant","uuid":"a2","sessionId":"s","timestamp":"2026-11-08T09:00:04Z","message":{"content":[{"type":"tool_use","id":"t2","name":"Read","input":{"file_path":"/x"}}]}}`,
				`{"type":"user","uuid":"r2","sessionId":"s","timestamp":"2026-11-08T09:00:04.2Z","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":"ok"}]}}`,
				`{"type":"assistant","uuid":"a3","sessionId":"s","timestamp":"2026-11-08T09:00:05Z","message":{"content":[{"type":"text","text":"make failed"}]}}`,
			},
			want: []string{"[tool Bash 09:00:01Z 2.5s error]\nmake", "[output error]\nexit 2", "[tool Read 09:00:04Z 200ms]", "[output]\nok"},
		},
		{
			name: "dotenv calls keep no content",
			lines: []string{
				`{"type":"user","uuid":"u1","sessionId":"s","timestamp":"2026-11-08T09:00:00Z","origin":{"kind":"human"},"message":{"content":"show env"}}`,
				`{"type":"assistant","uuid":"a1","sessionId":"s","timestamp":"2026-11-08T09:00:01Z","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"cat .env && echo X=planted1"}}]}}`,
				`{"type":"user","uuid":"r1","sessionId":"s","timestamp":"2026-11-08T09:00:02Z","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"DB_HOST=db1\nSMTP_LOGIN=plainvalue2"}]}}`,
				`{"type":"assistant","uuid":"a2","sessionId":"s","timestamp":"2026-11-08T09:00:03Z","message":{"content":[{"type":"tool_use","id":"t2","name":"Read","input":{"file_path":"/app/.env.local"}}]}}`,
				`{"type":"user","uuid":"r2","sessionId":"s","timestamp":"2026-11-08T09:00:04Z","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":"MAIL_FROM=plainvalue3"}]}}`,
			},
			want: []string{".env.local", "[touches .env"},
			lack: []string{"planted1", "plainvalue2", "plainvalue3", "db1"},
		},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "s.jsonl")
			if err := os.WriteFile(p, []byte(strings.Join(r.lines, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			tail, err := transcript.Read(p, 0, func(transcript.Exchange, int64) error { return nil })
			if err != nil || tail.Open == nil {
				t.Fatalf("%v %+v", err, tail)
			}
			got := Build(*tail.Open, DefaultLimit).Full
			for _, w := range r.want {
				if !strings.Contains(got, w) {
					t.Fatalf("missing %q in:\n%s", w, got)
				}
			}
			for _, l := range r.lack {
				if strings.Contains(got, l) {
					t.Fatalf("%q reached the history:\n%s", l, got)
				}
			}
		})
	}
}
