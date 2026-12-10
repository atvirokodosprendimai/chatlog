// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// KVDeltaMax is the largest N one inc or dec takes (docs/kv-counter.md).
const KVDeltaMax = 1000000000

// KVDeltas turns a write's inc and dec into one map of signed deltas for store.KVPlan.Inc: each N is a whole number
// 1..KVDeltaMax, dec negated; a key in both is refused. Nil when both are empty. MCP, HTTP and the CLI check with it.
func KVDeltas(inc, dec map[string]json.Number) (map[string]int64, error) {
	if len(inc)+len(dec) == 0 {
		return nil, nil
	}
	out := make(map[string]int64, len(inc)+len(dec))
	for _, side := range []struct {
		name string
		m    map[string]json.Number
		sign int64
	}{{"inc", inc, 1}, {"dec", dec, -1}} {
		for _, k := range slices.Sorted(maps.Keys(side.m)) {
			n, err := strconv.ParseInt(string(side.m[k]), 10, 64)
			if err != nil || n < 1 || n > KVDeltaMax || strconv.FormatInt(n, 10) != string(side.m[k]) { // plain digits only: "+5" or "007" would fail later in the client's json.Marshal
				return nil, fmt.Errorf("%w: %s.%s: N is a whole number from 1 to %d, got %q", store.ErrRefused, side.name, k, KVDeltaMax, side.m[k])
			}
			if _, both := out[k]; both {
				return nil, fmt.Errorf("%w: key %q is in both inc and dec: nothing written", store.ErrRefused, k)
			}
			out[k] = side.sign * n
		}
	}
	return out, nil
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
