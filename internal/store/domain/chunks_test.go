// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "testing"

func TestChunkCheck(t *testing.T) {
	base := ChunkCheckIn{KindA: "exchange", KindB: "kv", BlobLen: 8, Dim: 2}
	with := func(kind string, items ...ChunkItem) ChunkCheckIn {
		in := base
		in.Kind, in.Items = kind, items
		return in
	}
	for _, c := range []struct {
		name string
		in   ChunkCheckIn
		want ChunkCheckOut
	}{
		{"a good batch", with("exchange", ChunkItem{1, 8}, ChunkItem{2, 8}), ChunkCheckOut{}},
		{"a good batch of the other kind", with("kv", ChunkItem{1, 8}), ChunkCheckOut{}},
		{"an empty batch is fine whatever its kind", with("nosuch"), ChunkCheckOut{}},
		{"a kind that does not exist", with("nosuch", ChunkItem{1, 8}), ChunkCheckOut{Err: `chunks kind "nosuch": only "exchange" and "kv" exist`}},
		{"a parent given twice", with("exchange", ChunkItem{1, 8}, ChunkItem{1, 8}), ChunkCheckOut{Err: "vector of exchange 1 given twice in one write"}},
		{"a blob of another length", with("kv", ChunkItem{1, 8}, ChunkItem{7, 4}), ChunkCheckOut{Err: "vector of kv 7: 4 bytes, chatlog keeps 8 (2 float32, bge-m3)"}},
		{"a repeated parent is named before its length", with("exchange", ChunkItem{1, 8}, ChunkItem{1, 4}), ChunkCheckOut{Err: "vector of exchange 1 given twice in one write"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ChunkCheck(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestChunkNeedVec(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ChunkNeedVecIn
		want ChunkNeedVecOut
	}{
		{"every item has a vector", ChunkNeedVecIn{Kind: "exchange", Items: []ChunkItem{{1, 4}, {2, 4}}}, ChunkNeedVecOut{}},
		{"no items", ChunkNeedVecIn{Kind: "kv"}, ChunkNeedVecOut{}},
		{"the first without one is named", ChunkNeedVecIn{Kind: "kv", Items: []ChunkItem{{1, 4}, {9, 0}, {10, 0}}}, ChunkNeedVecOut{Err: "kv 9: marked embedded without a vector"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ChunkNeedVec(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
