// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// A counter is a note whose value is a base-10 integer (docs/kv-counter.md): no type, no table of its own. An inc writes
// the new value as a new row, so the history keeps every step.

// kvInt reads a value as a counter: a base-10 64-bit integer, spaces round it allowed.
func kvInt(v string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(v), 10, 64)
}

// addInt adds b to a; ok is false when the sum passes 64 bits.
func addInt(a, b int64) (sum int64, ok bool) {
	sum = a + b
	return sum, !(b > 0 && sum < a || b < 0 && sum > a)
}

// kvIncTx adds each delta of inc to its key's value in the key's scope, inside tx after the conditions passed: an absent
// or deleted key counts from 0. Every key that cannot be counted is named; then the whole write is refused (the caller's
// tx rolls back). Each new value lands as a new row, in res.Counters and in res.Changed.
func (s *Store) kvIncTx(ctx context.Context, tx *sql.Tx, project string, inc map[string]int64, now string, res *KVWriteResult) error {
	if len(inc) == 0 {
		return nil
	}
	res.Counters = map[string]int64{}
	var fails []string
	for _, k := range slices.Sorted(maps.Keys(inc)) {
		d := inc[k]
		verb := "inc"
		if d < 0 {
			verb = "dec"
		}
		r, err := s.heldIn(ctx, tx, project, k)
		if err != nil {
			return err
		}
		var old int64
		if r.live {
			if old, err = kvInt(r.value); err != nil {
				fails = append(fails, fmt.Sprintf("%s %q: value %q is not a number, %s", verb, k, r.value, r.by("written")))
				continue
			}
		}
		n, ok := addInt(old, d)
		if !ok {
			fails = append(fails, fmt.Sprintf("%s %q: %d %+d is past 64 bits", verb, k, old, d))
			continue
		}
		col, stored := scoped(project, k)
		if _, err := tx.ExecContext(ctx, `INSERT INTO kv(key, value, time, deleted, project) VALUES(?,?,?,0,?)`, stored, strconv.FormatInt(n, 10), now, col); err != nil {
			return err
		}
		res.Counters[k] = n
		res.Changed = append(res.Changed, KVChanged{Key: k, Stored: stored, Global: col == ""})
	}
	if len(fails) > 0 {
		return refuse("%s; nothing written", strings.Join(fails, "; "))
	}
	return nil
}
