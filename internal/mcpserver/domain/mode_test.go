// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "testing"

// The labels are made up: the own project's label is not its name, and the used label sorts before the own one, so a
// pick that went by order or by name would be wrong.
const (
	modeGlobal = "global"
	modeOwn    = "d41d8cd98f00b204e9800998ecf8427e1a2b3c4d"
	modeUsed   = "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567"
)

func TestPickMode(t *testing.T) {
	for _, c := range []struct {
		name string
		in   PickModeIn
		want string
	}{
		{"no note anywhere", PickModeIn{}, ""},
		{"only the global row", PickModeIn{Plain: []Row{{modeGlobal, "all global"}}, WithUses: []Row{{modeGlobal, "all global"}}}, "all global"},
		{"global and a used project", PickModeIn{Plain: []Row{{modeGlobal, "all global"}},
			WithUses: []Row{{modeGlobal, "all global"}, {modeUsed, "scoped lib"}}}, "scoped lib"},
		{"used only in the read with uses, the plain read has the global row", PickModeIn{Plain: []Row{{modeGlobal, "all global"}},
			WithUses: []Row{{modeUsed, "scoped lib"}}}, "scoped lib"},
		{"own, used and global: own wins", PickModeIn{Plain: []Row{{modeOwn, "all own"}, {modeGlobal, "all global"}},
			WithUses: []Row{{modeOwn, "all own"}, {modeUsed, "scoped lib"}, {modeGlobal, "all global"}}}, "all own"},
		{"the used label sorts first: own still wins", PickModeIn{Plain: []Row{{modeOwn, "all own"}},
			WithUses: []Row{{modeUsed, "scoped lib"}, {modeOwn, "all own"}}}, "all own"},
		{"the global row listed first: own wins", PickModeIn{Plain: []Row{{modeGlobal, "all global"}, {modeOwn, "all own"}}}, "all own"},
	} {
		c.in.GlobalProject = modeGlobal
		if got := PickMode(c.in).Value; got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestOwnRow(t *testing.T) {
	for _, c := range []struct {
		name string
		rows []Row
		want OwnRowOut
	}{
		{"no rows", nil, OwnRowOut{}},
		{"only the global row is not an own row", []Row{{modeGlobal, "all global"}}, OwnRowOut{}},
		{"the own row after the global one", []Row{{modeGlobal, "all global"}, {modeOwn, "all own"}}, OwnRowOut{Value: "all own", Found: true}},
		{"an own row with an empty value is found", []Row{{modeOwn, ""}}, OwnRowOut{Found: true}},
	} {
		if got := OwnRow(OwnRowIn{Rows: c.rows, GlobalProject: modeGlobal}); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
