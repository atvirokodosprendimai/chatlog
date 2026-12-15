// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
)

func TestExamples(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ExamplesIn
		want ExamplesOut
	}{
		{"prefixes with a slash", ExamplesIn{Hooks: "h/", Situations: "s/"}, ExamplesOut{Notes: []Note{
			{"h/prompt/01", "EXAMPLE of an always-on line: every key under h/prompt/ is printed with each prompt; replace this value with your own rule, or del the key"},
			{"s/ask-first", "EXAMPLE situation: a force push, a drop or an rm -rf | stop, say what it will touch, and wait for the user's word"},
			{"s/ask-first/sig/1", `Bash :: git +push .*(--force|-f\b)|\brm +-rf\b|\bdrop +(table|database)\b`},
			{"s/ask-first/words/1", `force.?push|\bdrop +(the +)?(table|database)\b|\brm +-rf\b`},
			{"h/check/rule/01", `Bash :: (^|[|;&]\s*)(cat|head|tail)\s+[^|;&]*\.(go|py|js|ts|md|ya?ml|json)\b :: a file was read through the shell: use the file-reading tool (an example rule; edit or del it)`},
		}}},
		{"empty prefixes still give five notes", ExamplesIn{}, ExamplesOut{Notes: []Note{
			{"prompt/01", "EXAMPLE of an always-on line: every key under prompt/ is printed with each prompt; replace this value with your own rule, or del the key"},
			{"ask-first", "EXAMPLE situation: a force push, a drop or an rm -rf | stop, say what it will touch, and wait for the user's word"},
			{"ask-first/sig/1", `Bash :: git +push .*(--force|-f\b)|\brm +-rf\b|\bdrop +(table|database)\b`},
			{"ask-first/words/1", `force.?push|\bdrop +(the +)?(table|database)\b|\brm +-rf\b`},
			{"check/rule/01", `Bash :: (^|[|;&]\s*)(cat|head|tail)\s+[^|;&]*\.(go|py|js|ts|md|ya?ml|json)\b :: a file was read through the shell: use the file-reading tool (an example rule; edit or del it)`},
		}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Examples(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("Examples(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}
