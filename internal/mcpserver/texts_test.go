package mcpserver

import (
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/playbook"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// byDescription is the description of a kv_link edge's by field, as a client reads it.
func byDescription(t *testing.T, roles system.Roles) string {
	t.Helper()
	tool := newServerWith(nil, "test", project.ID{Key: "KEY", Name: "x"}, roles).ListTools()["kv_link"].Tool
	add, _ := tool.InputSchema.Properties["add"].(map[string]any)
	items, _ := add["items"].(map[string]any)
	props, _ := items["properties"].(map[string]any)
	by, _ := props["by"].(map[string]any)
	s, _ := by["description"].(string)
	return s
}

// The texts the MCP server shows follow the roles: the stale rule of kv_read from made-up stale prefixes, records and
// age, a text note that rewrites a tool's description or the instructions, and the general defaults with no note.
func TestTheServerTextsFollowTheRoles(t *testing.T) {
	made := system.Resolve(system.ResolveIn{Notes: []system.Note{
		{Key: "system/stale", Value: "zone/ memo/"},
		{Key: "system/records", Value: "zone/done/"},
		{Key: "system/stale_after", Value: "3d"},
		{Key: "system/text/mcp-kv_search", Value: "search again", Body: "Find a note again, {unknown} kept."},
		{Key: "system/text/mcp-instructions", Value: "rules", Body: "Rules: read memo/ first.\n"},
	}}).Roles
	type out struct {
		Instructions, KVSearch, Stale, By string
		KVReadHasStale                    bool
	}
	by := "who stated it: " + store.KVBy[0] + " the user (cite chat:<id>), " + store.KVBy[1] + " your own claim, " + store.KVBy[2] + " read from a pointer; leave out if unknown"
	for _, c := range []struct {
		name  string
		roles system.Roles
		want  out
	}{
		{"no notes: the defaults", system.Roles{}, out{
			Instructions:   playbook.Rule + "\n" + system.MCPInstructions,
			KVSearch:       system.Roles{}.Text("mcp-kv_search", nil),
			Stale:          "a past expires_at (a note goes stale only when it carries an expiry)",
			By:             by,
			KVReadHasStale: true,
		}},
		{"made-up roles and texts", made, out{
			Instructions:   playbook.Rule + "\nRules: read memo/ first.\n",
			KVSearch:       "Find a note again, {unknown} kept.",
			Stale:          "a past expires_at, or a key under zone/, memo/ over 3d (zone/done/ never)",
			By:             by,
			KVReadHasStale: true,
		}},
	} {
		tools := newServerWith(nil, "test", project.ID{Key: "KEY", Name: "x"}, c.roles).ListTools()
		got := out{
			Instructions:   Instructions(c.roles),
			KVSearch:       tools["kv_search"].Tool.Description,
			Stale:          staleRule(c.roles),
			By:             byDescription(t, c.roles),
			KVReadHasStale: strings.Contains(tools["kv_read"].Tool.Description, "`stale: true` is "+c.want.Stale+":"),
		}
		if got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// No default text names a shelf of one setup: the defaults a fresh store shows name no prefix but the store's own.
func TestTheDefaultTextsNameNoShelf(t *testing.T) {
	tools := newServerWith(nil, "test", project.ID{Key: "KEY", Name: "x"}, system.Roles{}).ListTools()
	texts := []string{Instructions(system.Roles{})}
	for _, tool := range tools {
		texts = append(texts, describe(t, tool.Tool))
	}
	for _, s := range texts {
		for _, shelf := range []string{"now/", "waits/", "rule/", "fact/", "tool/", "task/", "hook/", "sit/", "known/", "todo/", "promise/", "agent/"} {
			if strings.Contains(s, shelf) {
				t.Errorf("a default text names %s: %.80q", shelf, s)
			}
		}
	}
}
