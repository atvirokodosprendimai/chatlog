// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package gate

import (
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The wake and act gates' default tool and bash patterns take one more alternative from the roles gate_tool_extra and
// gate_bash_extra; no role keeps the table's pattern; another gate or parameter never takes it.
func TestRoleDefaultAddsTheExtraPattern(t *testing.T) {
	roles := system.Resolve(system.ResolveIn{Notes: []system.Note{
		{Key: "system/gate_tool_extra", Value: `mcp__.*__pen_write`},
		{Key: "system/gate_bash_extra", Value: `\bpen\s+write\b`},
	}}).Roles
	for _, c := range []struct {
		name  string
		in    struct{ gate, param string }
		roles system.Roles
		want  string
	}{
		{"wake tool", struct{ gate, param string }{Wake, "tool"}, roles, defaults[Wake]["tool"] + `|mcp__.*__pen_write`},
		{"act bash", struct{ gate, param string }{Act, "bash"}, roles, defaults[Act]["bash"] + `|\bpen\s+write\b`},
		{"no role", struct{ gate, param string }{Wake, "bash"}, system.Roles{}, defaults[Wake]["bash"]},
		{"other gate", struct{ gate, param string }{Look, "bash"}, roles, defaults[Look]["bash"]},
		{"other param", struct{ gate, param string }{Wake, "pass"}, roles, defaults[Wake]["pass"]},
	} {
		if got := roleDefault(c.roles, c.in.gate, c.in.param); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
