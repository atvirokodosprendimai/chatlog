// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Edge is an out edge of a note: the predicate, the object, who stated it and the project the object lives in.
type Edge struct{ P, O, By, OProject string }

// Link is one edge as kv_link takes it: s is the key it starts at.
type Link struct {
	S        string `json:"s"`
	P        string `json:"p"`
	O        string `json:"o"`
	By       string `json:"by,omitempty"`
	OProject string `json:"o_project,omitempty"`
}

// Note is a note as a kv read gave it: Project is the label the read printed ("global", "[short sha]" with an alias
// after it, or a key); Deleted is set for a note the read marks deleted.
type Note struct {
	Key, Value, Body string
	HasBody, Deleted bool
	Project          string
	ExpiresAt        *time.Time
	Out              []Edge
}

// DumpIn is the notes to encode and the scope they were read from: Key, when known, is the whole key of the project
// the read was for and WholeLabel its label ("[short sha]"); a note the read labels with that project is written back
// under the whole key, which a store that never saw the project takes as a new repository's, where the short label
// would be refused as an unknown word. GlobalProject is the label of the global scope and GlobalPrefix the prefix its
// keys are written under.
type DumpIn struct {
	Notes                       []Note
	Key, WholeLabel             string
	GlobalProject, GlobalPrefix string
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

// DumpLines encodes notes as calls that write them back into the scope they were read from: one kv_write per live
// note, in input order, then one kv_link per note with out edges, so every subject exists before it is linked. A deleted
// note is left out. A note with no value (a keys_only read) or with a body that was not read (a read without full) is
// refused, naming its key: the dump would lose it silently. The same input gives the same bytes (map keys are sorted).
func DumpLines(in DumpIn) (DumpOut, error) {
	var writes, linkLines []string
	for _, n := range in.Notes {
		if n.Deleted {
			continue
		}
		if n.Value == "" {
			return DumpOut{}, fmt.Errorf("kv dump: %s has no value (a keys_only read?): a dump needs every value", n.Key)
		}
		if n.HasBody && n.Body == "" {
			return DumpOut{}, fmt.Errorf("kv dump: %s has a body that was not read (read with full 1): the dump would drop it", n.Key)
		}
		key, proj := dumpScope(in, n)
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
		add := make([]Link, len(n.Out))
		for i, e := range n.Out {
			add[i] = Link{S: key, P: e.P, O: e.O, By: e.By, OProject: e.OProject}
		}
		line, err = encodeLine("kv_link", map[string]any{"project": proj, "add": add})
		if err != nil {
			return DumpOut{}, err
		}
		linkLines = append(linkLines, line)
	}
	return DumpOut{Lines: append(writes, linkLines...)}, nil
}

// dumpScope is the key and project a note is written back under. A global note goes under the global prefix, which the
// store always writes to the global scope whatever the project; a note of the project whose whole key is known (its
// label alone or with an alias) goes under that key; any other project note under the project as the read printed it
// ([short sha], or the key itself), which the store reads back in a store that knows the project.
func dumpScope(in DumpIn, n Note) (key, proj string) {
	if n.Project == in.GlobalProject {
		return in.GlobalPrefix + n.Key, in.GlobalProject
	}
	if label, _, _ := strings.Cut(n.Project, " "); in.Key != "" && label == in.WholeLabel {
		return n.Key, in.Key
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
