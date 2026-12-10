// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A project's own note store.UsesKey names the projects whose notes its kv_read and kv_search also return, read-only and
// marked with their project (store/uses_words.md). An answer that holds them names them: a JSON object in its field
// uses, a JSON array (the plain read, a search) in the header UsesHeader. No uses note: no field, no header.

// UsesHeader carries, on a plain kv read's and a kv search's answer, the projects read beside the reading one: a JSON
// array of their labels (the path under the reading project's workspace, else the first alias, else the short key). An
// older server never sends it: it reads no uses.
const UsesHeader = "Chatlog-Uses"

// UsesUnknownHeader carries, beside UsesHeader, the names of the uses note that name no project (store.UsesOut.Unknown):
// a JSON array, sent only when there is one.
const UsesUnknownHeader = "Chatlog-Uses-Unknown"

// readsUses says whether a read asked for uses and names anything a uses project can hold: a key or prefix not under
// global/, or linked_to.
func readsUses(req KVReadRequest) bool {
	if !req.Uses {
		return false
	}
	if req.LinkedTo != "" {
		return true
	}
	for _, k := range append(append([]string{}, req.Keys...), req.Prefixes...) {
		if !strings.HasPrefix(k, store.GlobalPrefix) {
			return true
		}
	}
	return false
}

// kvUses is the labels of the projects a read of project also read and the names of its uses note that name no project
// (store.UsesOut.Unknown), each nil when there are none.
func kvUses(ctx context.Context, st *store.Store, project string, reads bool) (labels, unknown []string, err error) {
	if !reads {
		return nil, nil, nil
	}
	u, err := st.Uses(ctx, store.UsesIn{Project: project})
	if err != nil {
		return nil, nil, err
	}
	if len(u.Labels) > 0 {
		labels = u.Labels
	}
	return labels, u.Unknown, nil
}

// replyUses is reply for an answer that is a JSON array: the uses projects, when there are any, go in UsesHeader, the
// names that name no project, when there are any, in UsesUnknownHeader.
func replyUses(ctx context.Context, w http.ResponseWriter, st *store.Store, project string, reads bool, v any, err error) {
	var uses, unknown []string
	if err == nil {
		uses, unknown, err = kvUses(ctx, st, project, reads)
	}
	for _, h := range []struct {
		name string
		v    []string
	}{{UsesHeader, uses}, {UsesUnknownHeader, unknown}} {
		if err == nil && len(h.v) > 0 {
			var b []byte
			if b, err = json.Marshal(h.v); err == nil {
				w.Header().Set(h.name, string(b))
			}
		}
	}
	reply(w, v, err)
}

// usesFrom reads a JSON array header of an answer (UsesHeader, UsesUnknownHeader); absent is none.
func usesFrom(h http.Header, name string) ([]string, error) {
	v := h.Get(name)
	if v == "" {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		return nil, fmt.Errorf("the %s header %q: %w", name, v, err)
	}
	return out, nil
}

// usesHeaders reads both uses headers of an answer.
func usesHeaders(h http.Header) (uses, unknown []string, err error) {
	if uses, err = usesFrom(h, UsesHeader); err != nil {
		return nil, nil, err
	}
	unknown, err = usesFrom(h, UsesUnknownHeader)
	return uses, unknown, err
}

// KVReadUsesOut is a plain read's answer: its keys, the projects read beside the reading one and the uses names that
// name no project (each none: nil).
type KVReadUsesOut struct {
	Keys    []store.KV
	Uses    []string
	Unknown []string
}

// KVReadWithUses is KVRead that also says which projects the read used (UsesHeader) and which uses names named none
// (UsesUnknownHeader). It sends r.Uses as the caller set it: only a caller that asks (the MCP kv_read tool) reaches the
// used projects; KVRead's callers (channel.go's wake/read, the gates' reads) never do.
func (c *Client) KVReadWithUses(ctx context.Context, r KVReadRequest) (KVReadUsesOut, error) {
	out := KVReadUsesOut{Keys: []store.KV{}}
	if err := readsWith(r, ShapePlain); err != nil {
		return KVReadUsesOut{}, err
	}
	h, err := c.doHead(ctx, http.MethodPost, "/kv/read", r, &out.Keys)
	if err != nil {
		return out, err
	}
	out.Uses, out.Unknown, err = usesHeaders(h)
	return out, err
}

// KVSearchUsesOut is a search's answer: its hits, the projects searched beside the searching one and the uses names
// that name no project (each none: nil).
type KVSearchUsesOut struct {
	Hits    []search.KVHit
	Uses    []string
	Unknown []string
}

// KVSearchWithUses is KVSearch that also says which projects the search used (UsesHeader) and which uses names named
// none (UsesUnknownHeader). It sends r.Uses as the caller set it (the MCP kv_search tool and the hook rag's recall set
// it).
func (c *Client) KVSearchWithUses(ctx context.Context, r KVSearchRequest) (KVSearchUsesOut, error) {
	out := KVSearchUsesOut{Hits: []search.KVHit{}}
	h, err := c.doHead(ctx, http.MethodPost, "/kv/search", r, &out.Hits)
	if err != nil {
		return out, err
	}
	out.Uses, out.Unknown, err = usesHeaders(h)
	return out, err
}
