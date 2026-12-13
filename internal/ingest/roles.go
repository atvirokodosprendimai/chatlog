// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package ingest

import (
	"context"

	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// roles is the store's roles (Store.Roles, docs/system.md): read once by each scan pass and handed down to every file
// of it, so a change is seen at the next pass. No store, or one that cannot be read, gives every default.
func (in *Ingester) roles(ctx context.Context) system.Roles {
	if in.Store == nil {
		return system.Defaults()
	}
	roles, err := in.Store.Roles(ctx)
	if err != nil {
		return system.Defaults()
	}
	return roles
}
