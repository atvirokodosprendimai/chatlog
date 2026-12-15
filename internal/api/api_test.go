// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"testing"
	"unicode/utf8"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The logic of the page is tested in internal/api/domain; this is the shell: a row in, a page out.
func TestPaginateMapsARowIntoAPage(t *testing.T) {
	for _, c := range []struct {
		name      string
		row       store.Row
		offset, n int
		text      string
		offsetOut int
		next      int
	}{
		{name: "starts and ends inside a rune", row: store.Row{Text: "àéèêîôûü"}, offset: 1, n: 3, text: "é", offsetOut: 2, next: 4},
		{name: "the words and the answer are not carried beside the text", row: store.Row{Words: "question", Answer: "answer", Text: "Q: question\n\nA: answer"}, offset: 0, n: 5, text: "Q: qu", next: 5},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := Paginate(c.row, c.offset, c.n)
			if !utf8.ValidString(p.Text) {
				t.Fatalf("text %q is not valid UTF-8", p.Text)
			}
			if p.Text != c.text || p.Offset != c.offsetOut || p.NextOffset != c.next || p.TotalBytes != len(c.row.Text) {
				t.Fatalf("got offset %d text %q next %d total %d, want %d %q %d %d", p.Offset, p.Text, p.NextOffset, p.TotalBytes, c.offsetOut, c.text, c.next, len(c.row.Text))
			}
			if p.Words != "" || p.Answer != "" {
				t.Fatalf("words %q answer %q beside the text: a range would carry the whole exchange", p.Words, p.Answer)
			}
		})
	}
	for _, c := range []struct {
		asked string
		want  int
	}{{"100", 100}, {"999999", GetDefault}, {"", GetDefault}} {
		if got := pageLen(c.asked); got != c.want {
			t.Errorf("pageLen(%q) = %d, want %d", c.asked, got, c.want)
		}
	}
}
