// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "testing"

func TestSwitch(t *testing.T) {
	channel := SwitchIn{What: "the channel", Flag: "--channel / CHATLOG_CHANNEL"}
	knowledge := SwitchIn{What: "knowledge in the channel", Flag: "--channel-knowledge / CHATLOG_CHANNEL_KNOWLEDGE"}
	with := func(in SwitchIn, word string) SwitchIn {
		in.Word = word
		return in
	}
	for _, c := range []struct {
		name string
		in   SwitchIn
		want SwitchOut
	}{
		{"empty is on", with(channel, ""), SwitchOut{On: true}},
		{"on", with(channel, "on"), SwitchOut{On: true}},
		{"one", with(channel, "1"), SwitchOut{On: true}},
		{"true, any case", with(channel, "TRUE"), SwitchOut{On: true}},
		{"yes", with(channel, "yes"), SwitchOut{On: true}},
		{"spaces are ignored", with(channel, "  On "), SwitchOut{On: true}},
		{"off", with(channel, "off"), SwitchOut{}},
		{"zero", with(channel, "0"), SwitchOut{}},
		{"false", with(channel, "false"), SwitchOut{}},
		{"no with spaces and case", with(channel, " No "), SwitchOut{}},
		{"an unknown word is off with a warning", with(channel, "maybe"),
			SwitchOut{Warn: `chatlog mcp: the channel is off: --channel / CHATLOG_CHANNEL "maybe" is not on or off`}},
		{"the warning names the variable of the knowledge switch", with(knowledge, "perhaps"),
			SwitchOut{Warn: `chatlog mcp: knowledge in the channel is off: --channel-knowledge / CHATLOG_CHANNEL_KNOWLEDGE "perhaps" is not on or off`}},
		{"the warning quotes the word as given", with(channel, " Maybe "),
			SwitchOut{Warn: `chatlog mcp: the channel is off: --channel / CHATLOG_CHANNEL " Maybe " is not on or off`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Switch(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
