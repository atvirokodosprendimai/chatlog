// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"github.com/atvirokodosprendimai/chatlog/internal/mcpserver/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// DumpIn is what `chatlog kv dump` encodes: the notes kv_read answers with prefixes, full 1 and follow 1, each with its
// body and its out edges. Key, when known, is the whole key of the project the read was for: a note the read labels
// with that project ([short sha], its alias after it) is written back under the whole key, which a store that never
// saw the project takes as a new repository's, where the short label would be refused as an unknown word.
type DumpIn struct {
	Notes []store.KV
	Key   string
}

// DumpOut is the dump: one compact JSON line per call, {"tool": NAME, "args": {...}}, which `chatlog call` replays
// through that MCP tool's own handler, so the decode of a dump is kv_write's and kv_link's, never a second one.
type DumpOut = domain.DumpOut

// DumpLines encodes notes as calls that write them back into the scope they were read from: one kv_write per live note,
// in input order, then one kv_link per note with out edges, so every subject exists before it is linked. A deleted note
// is left out. A note with no value (a keys_only read) or with a body that was not read (a read without full) is
// refused, naming its key: the dump would lose it silently. The same input gives the same bytes (map keys are sorted).
func DumpLines(in DumpIn) (DumpOut, error) {
	return domain.DumpLines(dumpIn(in))
}
