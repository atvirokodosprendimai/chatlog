// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/knowpush"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The island filter (island_words.md): a global note that applies_to an island node is that island's knowledge, and a
// wake loads it only when one of its follow lines reaches one of the note's islands, as the channel pushes it
// (knowpush.Islands, knowpush.Followed). A project note, and a note with no island edge, load as ever.

// islandSkip is the notes kept, in order, how many were left out and the islands those applied to (sorted, each once).
// out holds each note's edges out, keyed by its key as read and bare (edgesOf); follows are the wake's follow prefixes.
func islandSkip(notes []store.KV, out map[string][]store.Edge, follows []string) (kept []store.KV, skipped int, islands []string) {
	for _, n := range notes {
		if n.Project != store.GlobalProject {
			kept = append(kept, n)
			continue
		}
		edges := out[n.Key]
		if b := bare(n.Key); b != n.Key {
			edges = append(slices.Clone(edges), out[b]...)
		}
		names := knowpush.Islands(edges)
		if len(names) == 0 || slices.ContainsFunc(names, func(i string) bool { return knowpush.Followed(follows, i) }) {
			kept = append(kept, n)
			continue
		}
		skipped++
		islands = append(islands, names...)
	}
	slices.Sort(islands)
	return kept, skipped, slices.Compact(islands)
}

// leaveOutIslands drops from p the global island notes this wake does not follow: the edges of its global notes are read
// in batches (none when it holds no global note), and p is left as it was when nothing is dropped.
func (b *layerBuilder) leaveOutIslands(ctx context.Context, p *Prefix) error {
	var global []store.KV
	for _, n := range p.Notes {
		if n.Project == store.GlobalProject {
			global = append(global, n)
		}
	}
	if len(global) == 0 {
		return nil
	}
	out, _, err := edgesOf(ctx, b.st, b.in.Project, global)
	if err != nil {
		return err
	}
	if kept, skipped, islands := islandSkip(p.Notes, out, b.follows); skipped > 0 {
		p.Notes, p.IslandSkipped, p.Islands = kept, skipped, islands
	}
	return nil
}

// islandsLeft is what a dump and an outline say of the island notes a prefix left out, "" when it left none.
func (p Prefix) islandsLeft() string {
	if p.IslandSkipped == 0 {
		return ""
	}
	nodes := make([]string, len(p.Islands))
	for i, name := range p.Islands {
		nodes[i] = knowpush.IslandNode + name
	}
	return fmt.Sprintf("; %d island notes left out (%s not followed: a wake follow line %s<name> brings them)", p.IslandSkipped, strings.Join(nodes, ", "), knowpush.IslandNode)
}
