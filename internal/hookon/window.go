// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// WindowRows is the most rows of one key a windowed count reads: past it only the latest are counted (an undercount),
// so a hot key with a long window costs a bounded read on every event.
const WindowRows = domain.WindowRows

// Read is one windowed count a hit asks for: a counter key over the last Window by the hook's clock.
type Read = domain.Read

// Windowed is the count of a counter key's events since a time (hookon_words.md, "window DUR"), from the key's rows in
// write order (store.KVRowsSince: the row before the window's first, then every row after it); the rules are the
// domain's.
func Windowed(rows []store.KV, since time.Time, cut bool) int64 {
	return domain.Windowed(domain.WindowedIn{Rows: rowsOf(rows), Since: since, Cut: cut})
}
