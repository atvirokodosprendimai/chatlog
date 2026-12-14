// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

// TailPickIn is one exchange of a tail met newest first: its text, the budget of the page, how many exchanges the page
// holds already and how many bytes of text they use.
type TailPickIn struct {
	Text         string
	Budget, Have int
	Used         int
}

// TailPickOut is what to do with the exchange: stop the page before it (Stop), or keep it with Text (cut to the budget
// at a character edge when it alone is larger) and the bytes now used.
type TailPickOut struct {
	Stop bool
	Text string
	Used int
}

// TailPick fills a page until its texts use the budget: the newest exchange always comes, cut to the budget when it
// alone is larger; a later one that would overflow ends the page.
func TailPick(in TailPickIn) TailPickOut {
	if in.Have > 0 && in.Used+len(in.Text) > in.Budget {
		return TailPickOut{Stop: true}
	}
	text := in.Text
	if len(text) > in.Budget {
		end := in.Budget
		for end > 0 && text[end]&0xC0 == 0x80 {
			end--
		}
		text = text[:end]
	}
	return TailPickOut{Text: text, Used: in.Used + len(text)}
}
