// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/project"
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
type DumpOut struct {
	Lines []string
}

// dumpLine is one replayable call.
type dumpLine struct {
	Tool string `json:"tool"`
	Args any    `json:"args"`
}

// DumpLines encodes notes as calls that write them back into the scope they were read from: one kv_write per live note,
// in input order, then one kv_link per note with out edges, so every subject exists before it is linked. A deleted note
// is left out. A note with no value (a keys_only read) or with a body that was not read (a read without full) is
// refused, naming its key: the dump would lose it silently. The same input gives the same bytes (map keys are sorted).
func DumpLines(in DumpIn) (DumpOut, error) {
	var writes, linkLines []string
	for _, n := range in.Notes {
		if n.DeletedAt != nil {
			continue
		}
		if n.Value == "" {
			return DumpOut{}, fmt.Errorf("kv dump: %s has no value (a keys_only read?): a dump needs every value", n.Key)
		}
		if n.HasBody && n.Body == "" {
			return DumpOut{}, fmt.Errorf("kv dump: %s has a body that was not read (read with full 1): the dump would drop it", n.Key)
		}
		key, proj := dumpScope(n, in.Key)
		args := map[string]any{"project": proj, "set": map[string]string{key: n.Value}}
		if n.Body != "" {
			args["body"] = map[string]string{key: n.Body}
		}
		if n.ExpiresAt != nil {
			args["expires"] = map[string]string{key: n.ExpiresAt.UTC().Format(time.RFC3339Nano)}
		}
		line, err := encodeLine("kv_write", args)
		if err != nil {
			return DumpOut{}, err
		}
		writes = append(writes, line)
		if len(n.Out) == 0 {
			continue
		}
		add := make([]store.Link, len(n.Out))
		for i, e := range n.Out {
			add[i] = store.Link{S: key, P: e.P, O: e.O, By: e.By, OProject: e.OProject}
		}
		line, err = encodeLine("kv_link", map[string]any{"project": proj, "add": add})
		if err != nil {
			return DumpOut{}, err
		}
		linkLines = append(linkLines, line)
	}
	return DumpOut{Lines: append(writes, linkLines...)}, nil
}

// dumpScope is the key and project a note is written back under. A global note (read with project "global") goes under
// global/, which the store always writes to the global scope whatever the project (store.scoped); a note of the project
// whose whole key is known (whole, its label [short sha] alone or with an alias) goes under that key; any other project
// note under the project as the read printed it ([short sha], or the key itself), which store.ResolveProject reads back
// in a store that knows the project.
func dumpScope(n store.KV, whole string) (key, proj string) {
	if n.Project == store.GlobalProject {
		return store.GlobalPrefix + n.Key, store.GlobalProject
	}
	if label, _, _ := strings.Cut(n.Project, " "); whole != "" && label == project.Short(whole) {
		return n.Key, whole
	}
	return n.Key, n.Project
}

// encodeLine is one call as a compact JSON line, without HTML escaping, so a "->" in a note stays readable.
func encodeLine(tool string, args map[string]any) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(dumpLine{Tool: tool, Args: args}); err != nil {
		return "", err
	}
	return string(bytes.TrimSuffix(b.Bytes(), []byte("\n"))), nil
}
