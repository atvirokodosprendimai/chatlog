// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// Windowed is the count of a counter key's events since a time (hookon_words.md, "window DUR"). Not built yet.
func Windowed(rows []store.KV, since time.Time) int64 {
	return 0
}
