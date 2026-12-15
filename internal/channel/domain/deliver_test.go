// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"testing"
)

// One row is one agent push against the coordinator note and the session's own id (all made up).
func TestDeliver(t *testing.T) {
	const own, other = "11111111-aaaa-4bbb-8ccc-000000000001", "22222222-aaaa-4bbb-8ccc-000000000002"
	for _, c := range []struct {
		name string
		in   DeliverIn
		want DeliverOut
	}{
		{"coord is own: send", DeliverIn{Prefix: "agent/crew1", Coord: own, Own: own}, DeliverOut{Send: true}},
		{"coord is another session: skip", DeliverIn{Prefix: "agent/crew1", Coord: other, Own: own}, DeliverOut{Skip: "agent crew1: coordinated by another session"}},
		{"no coord note: send", DeliverIn{Prefix: "agent/crew1", Own: own}, DeliverOut{Send: true}},
		{"a blank coord note: send", DeliverIn{Prefix: "agent/crew1", Coord: " \n", Own: own}, DeliverOut{Send: true}},
		{"own session unknown: send", DeliverIn{Prefix: "agent/crew1", Coord: other}, DeliverOut{Send: true}},
		{"own session blank: send", DeliverIn{Prefix: "agent/crew1", Coord: other, Own: " "}, DeliverOut{Send: true}},
		{"not an agent prefix: send", DeliverIn{Prefix: "team/crew1", Coord: other, Own: own}, DeliverOut{Send: true}},
		{"agentx is not under agent/: send", DeliverIn{Prefix: "agentx/crew1", Coord: other, Own: own}, DeliverOut{Send: true}},
		{"case and space do not matter: send", DeliverIn{Prefix: "agent/crew1", Coord: " 11111111-AAAA-4BBB-8CCC-000000000001\n", Own: own}, DeliverOut{Send: true}},
		{"agent/x/y is agent x", DeliverIn{Prefix: "agent/crew1/sub", Coord: other, Own: own}, DeliverOut{Skip: "agent crew1: coordinated by another session"}},
		{"mismatch, born clear: send", DeliverIn{Prefix: "agent/crew1", Coord: other, Own: own, CoordBorn: "clear"}, DeliverOut{Send: true}},
		{"mismatch, born compact: send", DeliverIn{Prefix: "agent/crew1", Coord: other, Own: own, CoordBorn: "compact"}, DeliverOut{Send: true}},
		{"mismatch, born startup: skip", DeliverIn{Prefix: "agent/crew1", Coord: other, Own: own, CoordBorn: "startup"}, DeliverOut{Skip: "agent crew1: coordinated by another session"}},
		{"mismatch, born resume: skip", DeliverIn{Prefix: "agent/crew1", Coord: other, Own: own, CoordBorn: "resume"}, DeliverOut{Skip: "agent crew1: coordinated by another session"}},
		{"mismatch, born unknown: skip", DeliverIn{Prefix: "agent/crew1", Coord: other, Own: own}, DeliverOut{Skip: "agent crew1: coordinated by another session"}},
		{"match, born startup: send", DeliverIn{Prefix: "agent/crew1", Coord: own, Own: own, CoordBorn: "startup"}, DeliverOut{Send: true}},
	} {
		if got := Deliver(c.in); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// Translate asks for the coordinator only for an agent/<name> line that passed the prefix and project checks, by the
// agent's name and the line's project.
func TestTranslateDeliversByCoordinator(t *testing.T) {
	const own, other = "11111111-aaaa-4bbb-8ccc-000000000001", "22222222-aaaa-4bbb-8ccc-000000000002"
	f := Filter{Projects: []string{"0a1b2c3d"}, Prefixes: []string{"agent/", "team/"}}
	line := func(project, prefix string) string {
		return `{"project":"` + project + `","prefix":"` + prefix + `","seq":7,"key":"` + prefix + `/000007","item":"done"}`
	}
	type ask struct{ project, agent string }
	for _, c := range []struct {
		name  string
		line  string
		coord string
		nilC  bool
		send  bool
		asked []ask
	}{
		{"coord own: sent, asked by name and project", line("0a1b2c3d", "agent/crew1"), own, false, true, []ask{{"0a1b2c3d", "crew1"}}},
		{"coord other: skipped", line("0a1b2c3d", "agent/crew1"), other, false, false, []ask{{"0a1b2c3d", "crew1"}}},
		{"agent/x/y asks for x", line("0a1b2c3d", "agent/crew1/sub"), other, false, false, []ask{{"0a1b2c3d", "crew1"}}},
		{"no coord note: sent", line("0a1b2c3d", "agent/crew1"), "", false, true, []ask{{"0a1b2c3d", "crew1"}}},
		{"a non-agent prefix: sent, Coord never asked", line("0a1b2c3d", "team/crew1"), other, false, true, nil},
		{"another project's line: skipped before Coord", line("zzzz", "agent/crew1"), other, false, false, nil},
		{"nil Coord: sent", line("0a1b2c3d", "agent/crew1"), "", true, true, nil},
	} {
		var asked []ask
		in := tin(c.line, f)
		in.Session = own
		if !c.nilC {
			in.Coord = func(project, agent string) string { asked = append(asked, ask{project, agent}); return c.coord }
		}
		out := Translate(in)
		if out.Send != c.send || (!c.send && out.Skip == "") {
			t.Errorf("%s: %+v, want send %v with a reason when skipped", c.name, out, c.send)
		}
		if len(asked) != len(c.asked) || (len(asked) == 1 && asked[0] != c.asked[0]) {
			t.Errorf("%s: Coord asked %v, want %v", c.name, asked, c.asked)
		}
	}
}

// Translate asks for the coordinator session's SessionStart source only when the coordinator differs from this session
// (never on a match, with no coordinator note, or with an unknown own id); a clear or compact source delivers.
func TestTranslateAsksBornOnlyOnAMismatch(t *testing.T) {
	const own, other = "11111111-aaaa-4bbb-8ccc-000000000001", "22222222-aaaa-4bbb-8ccc-000000000002"
	f := Filter{Projects: []string{"0a1b2c3d"}, Prefixes: []string{"agent/"}}
	line := `{"project":"0a1b2c3d","prefix":"agent/crew1","seq":7,"key":"agent/crew1/000007","item":"done"}`
	for _, c := range []struct {
		name       string
		coord, own string
		born       string
		nilBorn    bool
		send       bool
		asked      []string
	}{
		{"mismatch, born clear: sent", other, own, "clear", false, true, []string{other}},
		{"mismatch, born compact: sent", other, own, "compact", false, true, []string{other}},
		{"mismatch, born startup: skipped", other, own, "startup", false, false, []string{other}},
		{"mismatch, born resume: skipped", other, own, "resume", false, false, []string{other}},
		{"mismatch, born unknown: skipped", other, own, "", false, false, []string{other}},
		{"mismatch, nil Born: skipped", other, own, "", true, false, nil},
		{"match: sent, Born never asked", own, own, "startup", false, true, nil},
		{"no coord note: sent, Born never asked", "", own, "startup", false, true, nil},
		{"own unknown: sent, Born never asked", other, "", "startup", false, true, nil},
	} {
		var asked []string
		in := tin(line, f)
		in.Session = c.own
		in.Coord = func(project, agent string) string { return c.coord }
		if !c.nilBorn {
			in.Born = func(session string) string { asked = append(asked, session); return c.born }
		}
		out := Translate(in)
		if out.Send != c.send || (!c.send && out.Skip == "") {
			t.Errorf("%s: %+v, want send %v with a reason when skipped", c.name, out, c.send)
		}
		if !slices.Equal(asked, c.asked) {
			t.Errorf("%s: Born asked %v, want %v", c.name, asked, c.asked)
		}
	}
}
