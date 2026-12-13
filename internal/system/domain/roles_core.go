// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

// coreRoles is the role table of docs/system.md section 5. A part that needs a new role adds it in its own file
// (roles_<part>.go) to partRoles, and a row to docs/system.md.
var coreRoles = []Role{
	{Name: "hooks", Kind: KindPrefix, Default: "hook/", Reads: "hook notes, gates, score marks, checks, prompt lines, digests, the near-lookup switch, the channel window"},
	{Name: "wake", Kind: KindPrefix, Default: "wake/", Reads: "the wake list (global form: global + wake)"},
	{Name: "situations", Kind: KindPrefix, Default: "situation/", Reads: "situation notes and their owed-wake keys <g>/armed, <g>/done"},
	{Name: "cursor", Kind: KindPrefix, Default: "cursor/", Reads: "a named session's cursor note"},
	{Name: "stale", Kind: KindPrefixes, Default: None, Reads: "notes that go old after stale_after (marked stale, swept)"},
	{Name: "records", Kind: KindPrefixes, Default: None, Reads: "under a stale prefix but never old"},
	{Name: "stale_after", Kind: KindDuration, Default: "12h", Reads: "the age a stale note goes old"},
	{Name: "knowledge", Kind: KindPrefixes, Default: None, Reads: "knowledge pushed to sessions, the write-time near lookup, notes printed whole, the act gate's recall shelves"},
	{Name: "tools", Kind: KindPrefix, Default: None, Optional: true, Reads: "the shelf of tool notes pushed as knowledge"},
	{Name: "lasting", Kind: KindPrefixes, Default: None, Reads: "notes ranked as lasting in search"},
	{Name: "wake_shelves", Kind: KindPrefixes, Default: None, Reads: "the shelves a compact wake digest weighs"},
	{Name: "library", Kind: KindPrefixes, Default: None, Reads: "shelves of library lines the prompt piece may print"},
	{Name: "recall_skip", Kind: KindPrefixes, Default: None, Reads: "shelves the prompt recall leaves out"},
	{Name: "scope", Kind: KindPrefix, Default: None, Optional: true, Reads: "the node kind that scopes a note to one group"},
	{Name: "scope_edge", Kind: KindWord, Default: "applies_to", Reads: "the link from a note to its scope node"},
	{Name: "channel", Kind: KindPrefixes, Default: None, Reads: "the queue prefixes the channel sends"},
	{Name: "autolink", Kind: KindPrefixes, Default: None, Reads: "the prefixes chatlog kv autolink links"},
	{Name: "link_never", Kind: KindPrefixes, Default: None, Reads: "prefixes autolink and --similar never link to"},
	{Name: "repeat_word", Kind: KindWord, Default: "repeats", Optional: true, Reads: "the word that links a repeated mistake to its earlier one"},
	{Name: "stem_suffix", Kind: KindPattern, Default: None, Reads: "a key suffix autolink strips to find a note's family"},
	{Name: "superseded_word", Kind: KindWord, Default: "SUPERSEDED", Optional: true, Reads: "a value starting with it gets a supersedes edge"},
	{Name: "owner_by", Kind: KindWord, Default: "owner", Reads: "the by value of a link the owner stated"},
	{Name: "uses_key", Kind: KindWord, Default: "uses", Reads: "the note that makes reads reach another project"},
	{Name: "gate_helper", Kind: KindWord, Default: None, Optional: true, Reads: "the agent type the act gate counts as a recall"},
	{Name: "gate_helpers", Kind: KindWords, Default: None, Reads: "the agent types the act gate lets through"},
	{Name: "agent_suffix", Kind: KindWord, Default: None, Optional: true, Reads: "the suffix added to an agent profile's project name"},
}
