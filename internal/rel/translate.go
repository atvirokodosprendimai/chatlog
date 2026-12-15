// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package rel

import (
	"github.com/atvirokodosprendimai/chatlog/internal/rel/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The roles and the store are not pure, so the domain never sees them: these funcs map them into its In values.

func shelvesOf(roles system.Roles) []string { return roles.List("knowledge") }

func watchedIn(roles system.Roles, key string) domain.WatchedIn {
	return domain.WatchedIn{Shelves: shelvesOf(roles), Key: key, GlobalPrefix: store.GlobalPrefix}
}

func lineIn(roles system.Roles, key string, near []string) domain.LineIn {
	return domain.LineIn{Key: key, Near: near, Shelves: shelvesOf(roles)}
}

func keyOnIn(roles system.Roles) domain.KeyOnIn {
	return domain.KeyOnIn{HooksPrefix: roles.Prefix("hooks")}
}

func readConfigIn(roles system.Roles, notes map[string]string) domain.ReadConfigIn {
	return domain.ReadConfigIn{Key: KeyOn(roles), Notes: notes}
}
