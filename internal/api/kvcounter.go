// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/api/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// KVDeltaMax is the largest N one inc or dec takes (docs/kv-counter.md).
const KVDeltaMax = 1000000000

// KVDeltas turns a write's inc and dec into one map of signed deltas for store.KVPlan.Inc: each N is a whole number
// 1..KVDeltaMax, dec negated; a key in both is refused. Nil when both are empty. MCP, HTTP and the CLI check with it.
func KVDeltas(inc, dec map[string]json.Number) (map[string]int64, error) {
	out := domain.Deltas(domain.DeltasIn{Inc: inc, Dec: dec, Max: KVDeltaMax})
	if err := refusal(out.Refusal); err != nil {
		return nil, err
	}
	return out.Deltas, nil
}

// KVReadSums is the answer of a plain read (follow 0 or 1, no limit) that asked for sums: the keys as without, and the
// sums per path asked for.
type KVReadSums struct {
	Keys        []store.KV               `json:"keys"`
	Sums        map[string]store.KVSumOf `json:"sums"`
	Uses        []string                 `json:"uses,omitempty"`         // the projects read beside req.Project (kvuses.go)
	UsesUnknown []string                 `json:"uses_unknown,omitempty"` // the uses names that name no project (kvuses.go)
}

// kvSums is store.KVSum over the request's prefixes at its moment, or nil when it did not ask for sums.
func kvSums(ctx context.Context, st *store.Store, req KVReadRequest, at time.Time) (map[string]store.KVSumOf, error) {
	if !req.Sums {
		return nil, nil
	}
	out, err := st.KVSum(ctx, store.KVSumIn{Project: req.Project, Paths: req.Prefixes, At: at})
	return out.Sums, err
}

// KVReadSums reads the session's notes with sums and no limit or walk: the keys and each prefix's sum. A server older than
// sums ignores the field and answers the plain array: the error says to restart it.
func (c *Client) KVReadSums(ctx context.Context, r KVReadRequest) (KVReadSums, error) {
	if err := readsWith(r, ShapeSums); err != nil {
		return KVReadSums{}, err
	}
	var out KVReadSums
	err := c.do(ctx, http.MethodPost, "/kv/read", r, &out)
	if err != nil && strings.Contains(err.Error(), "cannot unmarshal array") {
		err = fmt.Errorf("%w (the chatlog server is older than this client and sums nothing: restart it with the new binary)", err)
	}
	return out, err
}
