// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package install

import (
	"github.com/atvirokodosprendimai/chatlog/internal/hook"
	"github.com/atvirokodosprendimai/chatlog/internal/install/domain"
)

// hooksIn maps the settings object and the hook package's event lists into the domain's input.
func hooksIn(settings domain.Object, bin string, add bool) domain.HooksIn {
	return domain.HooksIn{Settings: settings, Bin: bin, Add: add, Events: hook.Events, ToolEvents: hook.ToolEvents}
}

// hookBinary is the binary chatlog's hook for an event runs, "" when the event has none of chatlog's hooks.
func hookBinary(hooks domain.Object, ev string) string {
	return domain.HookBinary(domain.BinaryIn{Hooks: hooks, Event: ev}).Bin
}
