// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package vector is the search index of vectors in memory, behind which chromem-go sits, and the one blob form of a
// vector (Encode/Decode). The vectors themselves live in SQLite (the chunks table); Load builds an index from them.
package vector

import (
	"context"
	"errors"
	"strconv"

	chromem "github.com/philippgille/chromem-go"

	"github.com/atvirokodosprendimai/chatlog/internal/vector/domain"
)

// Index is one collection.
type Index struct {
	c *chromem.Collection
}

// Hit is one nearest neighbour.
type Hit = domain.Hit

// noEmbed refuses: vectors come from TEI, so chromem must never try its default remote embedder.
func noEmbed(context.Context, string) ([]float32, error) {
	return nil, errors.New("vector: documents carry their own embeddings")
}

// Open loads the collection in a chromem directory, the form vectors were kept in before the chunks table; an Add then
// writes a gob file there. Only forget (cleaning the old directory) and test fixtures use it: the server builds its
// index with Load.
func Open(dir string) (*Index, error) {
	db, err := chromem.NewPersistentDB(dir, false)
	if err != nil {
		return nil, err
	}
	c, err := db.GetOrCreateCollection("exchanges", nil, noEmbed)
	if err != nil {
		return nil, err
	}
	return &Index{c: c}, nil
}

// Get returns the stored vector of each id that has one; an id without one is left out.
func (x *Index) Get(ctx context.Context, ids []int64) (map[int64][]float32, error) {
	out := make(map[int64][]float32, len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if d, err := x.c.GetByID(ctx, strconv.FormatInt(id, 10)); err == nil { // chromem's only error for an id given is "not found"
			out[id] = d.Embedding
		}
	}
	return out, nil
}

// Vec is one vector by its id, of unit length (Unit makes it so), so a dot product is its cosine.
type Vec = domain.Vec

// Unit returns v scaled to length 1; nil for a zero vector or one of NaN, which is near nothing. The T is in
// internal/vector/domain.
func Unit(v []float32) []float32 { return domain.Unit(domain.UnitIn{Vec: v}).Unit }

// NearestIn is one look: the K vectors of Among nearest Query (all are unit vectors), leaving out those Skip names.
type NearestIn = domain.NearestIn

// Nearest returns, by cosine high to low and ties by id, at most K of Among; one of another length is near nothing.
// It keeps only the K best so far, and asks Skip only of one that would enter them. Pure: the same in gives the same out.
func Nearest(in NearestIn) []Hit { return domain.Nearest(in).Hits }

// Add stores or replaces one vector. The only content is the id: chromem refuses neither, and no text is duplicated on disk.
func (x *Index) Add(ctx context.Context, id int64, v []float32) error {
	return x.c.AddDocument(ctx, chromem.Document{ID: strconv.FormatInt(id, 10), Embedding: v})
}

// Count is the number of vectors.
func (x *Index) Count() int { return x.c.Count() }

// Delete removes the vectors of these ids; an id without one is not an error.
func (x *Index) Delete(ctx context.Context, ids ...int64) error {
	if len(ids) == 0 {
		return nil
	}
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = strconv.FormatInt(id, 10)
	}
	return x.c.Delete(ctx, nil, nil, s...)
}

// Query returns the n nearest; fewer when the collection is smaller.
func (x *Index) Query(ctx context.Context, v []float32, n int) ([]Hit, error) {
	n = min(n, x.c.Count())
	if n == 0 {
		return nil, nil
	}
	res, err := x.c.QueryEmbedding(ctx, v, n, nil, nil)
	if err != nil {
		return nil, err
	}
	out := make([]Hit, 0, len(res))
	for _, r := range res {
		id, err := strconv.ParseInt(r.ID, 10, 64)
		if err != nil {
			return nil, err
		}
		out = append(out, Hit{ID: id, Score: r.Similarity})
	}
	return out, nil
}
