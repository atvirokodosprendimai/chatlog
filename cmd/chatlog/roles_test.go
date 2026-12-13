// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// resolved is the roles of made-up notes, as the server would answer them.
func resolved(notes ...system.Note) system.ResolveOut {
	return system.Resolve(system.ResolveIn{Notes: notes})
}

// TestReadRoles: a read's roles are what it resolved; a failed read reads every default and says why; a note the
// resolver could not use is said.
func TestReadRoles(t *testing.T) {
	moved := resolved(system.Note{Key: "system/cursor", Value: "mark/"})
	bad := resolved(system.Note{Key: "system/cursor", Value: "no slash"})
	for _, c := range []struct {
		name string
		in   rolesIn
		want rolesOut
	}{
		{"no notes", rolesIn{Read: resolved()}, rolesOut{Roles: system.Defaults()}},
		{"a moved role", rolesIn{Read: moved}, rolesOut{Roles: moved.Roles}},
		{"a bad note", rolesIn{Read: bad}, rolesOut{Roles: bad.Roles, Said: "chatlog: warning: " + strings.Join(bad.Warnings, "; ")}},
		{"failed", rolesIn{Failed: "no socket"}, rolesOut{Roles: system.Defaults(),
			Said: "chatlog: the system/ notes were not read (no socket): every role and text reads its default"}},
	} {
		if got := readRoles(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// TestInstructionsText: the texts in their order, the core rules after the first, each var filled from the roles, a
// blank line between parts; a list role with no prefix reads "none set".
func TestInstructionsText(t *testing.T) {
	notes := resolved(
		system.Note{Key: "system/cursor", Value: "mark/"},
		system.Note{Key: "system/stale", Value: "a/ b/"},
		system.Note{Key: "system/text/instructions-intro", Value: "intro", Body: "I {cursor}\n"},
		system.Note{Key: "system/text/instructions-notes", Value: "N {stale} {stale_after}"},
		system.Note{Key: "system/text/instructions-recall", Value: "R {lasting}"},
		system.Note{Key: "system/text/instructions-hooks", Value: "H {hooks}{situations}{wake}"},
	).Roles
	for _, c := range []struct {
		name string
		in   instructionsIn
		want instructionsOut
	}{
		{"made-up texts", instructionsIn{Roles: notes, Core: "CORE\n"},
			instructionsOut{Text: "I mark/\n\nCORE\n\nN a/ b/ 12h\n\nR none set\n\nH hook/situation/wake/\n"}},
	} {
		if got := instructionsText(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got.Text, c.want.Text)
		}
	}
}

// TestInstructionsDefaultFillsEveryVar: the general default leaves no var of the text table unfilled and names no
// prefix but the roles' defaults.
func TestInstructionsDefaultFillsEveryVar(t *testing.T) {
	got := instructionsText(instructionsIn{Core: "CORE"}).Text
	for _, name := range instructionTexts {
		row, _ := system.TextNamed(name)
		for _, v := range row.Accepts {
			if strings.Contains(got, "{"+v.Name+"}") {
				t.Errorf("%s: {%s} left unfilled", name, v.Name)
			}
		}
	}
	if !strings.Contains(got, "cursor note cursor/NAME") || !strings.Contains(got, "CORE\n\n") {
		t.Errorf("the default does not read the roles' defaults: %q", got)
	}
}

// TestChannelHint: a channel that is on with no prefix from the flag or the channel role says so on one line; a channel
// that is off, or has a prefix from either, says nothing.
func TestChannelHint(t *testing.T) {
	type in struct {
		on    bool
		given []string
		role  string
	}
	for _, c := range []struct {
		in  in
		out string
	}{
		{in{true, nil, ""}, "channel on, no prefixes: no queue push is sent; set system/channel or --channel-prefixes"},
		{in{false, nil, ""}, ""},
		{in{true, []string{"desk/"}, ""}, ""},
		{in{true, nil, "desk/ crew/"}, ""},
	} {
		var notes []system.Note
		if c.in.role != "" {
			notes = append(notes, system.Note{Key: "system/channel", Value: c.in.role})
		}
		if got := channelHint(c.in.on, c.in.given, resolved(notes...).Roles); got != c.out {
			t.Errorf("%+v: %q, want %q", c.in, got, c.out)
		}
	}
}
