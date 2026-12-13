// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package ingest

import (
	"os"

	"github.com/atvirokodosprendimai/chatlog/internal/ingest/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// The store, the file system and the transcript are not pure, so the domain never sees them: these funcs map their
// values into its In and back from its Out.

// fileOf is what a stat of a listed path told.
func fileOf(path string, fi os.FileInfo) domain.File {
	return domain.File{Path: path, Mod: fi.ModTime(), Dir: fi.IsDir()}
}

func cursorIn(c store.Cursor) domain.Cursor { return domain.Cursor{Offset: c.Offset, ReadTo: c.ReadTo} }

func cursorOf(c domain.Cursor) store.Cursor { return store.Cursor{Offset: c.Offset, ReadTo: c.ReadTo} }

// keeps says whether an exchange is inside the Since bound of the ingester.
func (in *Ingester) keeps(e transcript.Exchange) bool {
	return domain.Keep(domain.KeepIn{Since: in.Since, Time: e.Time}).Keep
}
