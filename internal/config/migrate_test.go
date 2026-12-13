// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package config

import (
	"reflect"
	"testing"
)

// TestMigrateHooks: the old piece name and the old cap key are read as their new names, each with a warning; the new
// names alone pass untouched; both cap keys keep the new one.
func TestMigrateHooks(t *testing.T) {
	oldPiece := `hooks.off names "karma", the old name of "situation": write "situation" (the old name is read for two releases)`
	oldCap := "hooks.karma_bytes is the old name of hooks.linked_bytes: write linked_bytes (the old name is read for two releases)"
	for _, c := range []struct {
		name string
		in   migrateIn
		want migrateOut
	}{
		{"new names", migrateIn{Hooks{Off: []string{"situation", "check"}, LinkedBytes: 10}},
			migrateOut{Hooks: Hooks{Off: []string{"situation", "check"}, LinkedBytes: 10}}},
		{"old piece", migrateIn{Hooks{Off: []string{"karma", "check"}}},
			migrateOut{Hooks: Hooks{Off: []string{"situation", "check"}}, Warnings: []string{oldPiece}}},
		{"old and new piece", migrateIn{Hooks{Off: []string{"situation", "karma"}}},
			migrateOut{Hooks: Hooks{Off: []string{"situation"}}, Warnings: []string{oldPiece}}},
		{"old cap", migrateIn{Hooks{KarmaBytes: 40}},
			migrateOut{Hooks: Hooks{LinkedBytes: 40}, Warnings: []string{oldCap}}},
		{"both caps", migrateIn{Hooks{KarmaBytes: 40, LinkedBytes: 50}},
			migrateOut{Hooks: Hooks{LinkedBytes: 50}, Warnings: []string{"hooks.karma_bytes and hooks.linked_bytes are both set: linked_bytes holds; drop karma_bytes"}}},
		{"nothing", migrateIn{}, migrateOut{}},
	} {
		if got := migrateHooks(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}
