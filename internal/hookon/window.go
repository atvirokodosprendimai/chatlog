// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"strconv"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The bounds of a note's window: a count over less than a second or more than 30 days is not what a hook asks.
const (
	minWindow = time.Second
	maxWindow = 720 * time.Hour
)

// Read is one windowed count a hit asks for: a counter key over the last Window by the hook's clock.
type Read struct {
	Key    string
	Window time.Duration
}

// Windowed is the count of a counter key's events since a time (hookon_words.md, "window DUR"), from the key's rows in
// write order (store.KVRowsSince: the last row before since, then every row after it). A delete, a 0 or a value that
// is not an integer starts again; a row stamped at or after since adds its rise over the value before it (a dec takes
// back), the count never below 0; an older row only sets the value the next one rises from.
func Windowed(rows []store.KV, since time.Time) int64 {
	var count, prev int64
	for _, r := range rows {
		v, err := strconv.ParseInt(strings.TrimSpace(r.Value), 10, 64)
		switch {
		case r.DeletedAt != nil || err != nil || v == 0:
			v, count = 0, 0
		case !r.Time.Before(since):
			count = max(0, count+v-prev)
		}
		prev = v
	}
	return count
}
