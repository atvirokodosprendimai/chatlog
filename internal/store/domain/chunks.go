// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "fmt"

// ChunkItem is a vector to be written: its parent (the exchange or note) and the length of its blob.
type ChunkItem struct {
	Parent int64
	VecLen int
}

// ChunkCheckIn is a batch of vectors of one kind, the two kinds that exist and the blob length chatlog keeps (Dim
// float32 of the embedding model).
type ChunkCheckIn struct {
	Kind, KindA, KindB string
	Items              []ChunkItem
	BlobLen, Dim       int
}

// ChunkCheckOut is the first reason the batch is refused, "" when it is fine.
type ChunkCheckOut struct{ Err string }

// ChunkCheck refuses a batch with a kind other than the two, a parent given twice (its two vectors could differ, and
// one would be dropped), or a vector whose blob is not BlobLen bytes, naming its kind and parent.
func ChunkCheck(in ChunkCheckIn) ChunkCheckOut {
	if len(in.Items) == 0 {
		return ChunkCheckOut{}
	}
	if in.Kind != in.KindA && in.Kind != in.KindB {
		return ChunkCheckOut{Err: fmt.Sprintf("chunks kind %q: only %q and %q exist", in.Kind, in.KindA, in.KindB)}
	}
	seen := make(map[int64]bool, len(in.Items))
	for _, c := range in.Items {
		if seen[c.Parent] {
			return ChunkCheckOut{Err: fmt.Sprintf("vector of %s %d given twice in one write", in.Kind, c.Parent)}
		}
		seen[c.Parent] = true
		if c.VecLen != in.BlobLen {
			return ChunkCheckOut{Err: fmt.Sprintf("vector of %s %d: %d bytes, chatlog keeps %d (%d float32, bge-m3)", in.Kind, c.Parent, c.VecLen, in.BlobLen, in.Dim)}
		}
	}
	return ChunkCheckOut{}
}

// ChunkNeedVecIn is a batch marked embedded: for each item its id and the length of its vector.
type ChunkNeedVecIn struct {
	Kind  string
	Items []ChunkItem // Parent is the item's id
}

// ChunkNeedVecOut is the refusal text, "" when every item has a vector.
type ChunkNeedVecOut struct{ Err string }

// ChunkNeedVec refuses a batch in which an item has no vector, naming the first such item by its kind and id: marked
// embedded without one, the row would read as embedded with no vector anywhere, and nothing would make it again.
func ChunkNeedVec(in ChunkNeedVecIn) ChunkNeedVecOut {
	for _, p := range in.Items {
		if p.VecLen == 0 {
			return ChunkNeedVecOut{Err: fmt.Sprintf("%s %d: marked embedded without a vector", in.Kind, p.Parent)}
		}
	}
	return ChunkNeedVecOut{}
}
