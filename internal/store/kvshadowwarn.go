// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import "github.com/atvirokodosprendimai/chatlog/internal/store/domain"

// A set without the global/ prefix lands in the caller's project. When the global notes already hold a live value under
// the same key, the new project note hides it for that project from then on (the project's own wins while it is live).
// That is a legal override, so the write goes on; it only says so, once, when the override is new: a project that already
// had its own live value was told then. The facts come from the write's own transaction; this part only decides.

// shadowKey is one set key as the write found it in its transaction.
type shadowKey struct {
	Key        string // as the caller wrote it
	Stored     string // as stored: without global/
	Project    bool   // it lands in a project scope, not the global one
	OwnLive    bool   // the project held a live value of its own under it before this write
	GlobalLive bool   // the global notes hold a live value under it
}

type shadowIn struct{ Keys []shadowKey }

type shadowOut struct{ Warnings []string }

// shadowWarnings names each key whose write starts hiding a live global note: in a project scope, no live value of its
// own before, a live global one. One line per such key, in the order of In.
func shadowWarnings(in shadowIn) shadowOut {
	keys := make([]domain.KvShadowKey, len(in.Keys))
	for i, k := range in.Keys {
		keys[i] = domain.KvShadowKey(k)
	}
	return shadowOut{Warnings: domain.KvShadow(domain.KvShadowIn{Keys: keys}).Warnings}
}
