// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package vector is the persistent vector collection, behind which chromem-go sits. It keeps vectors only: the text is in SQLite.
package vector

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"

	chromem "github.com/philippgille/chromem-go"
)

// Index is one collection.
type Index struct {
	c *chromem.Collection
}

// Hit is one nearest neighbour.
type Hit struct {
	ID    int64
	Score float32
}

// noEmbed refuses: vectors come from TEI, so chromem must never try its default remote embedder.
func noEmbed(context.Context, string) ([]float32, error) {
	return nil, errors.New("vector: documents carry their own embeddings")
}

// Open loads the collection in dir; chromem reads every document into memory here.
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

// OpenRead loads the collection in dir for a reader beside its writer (the server): it creates neither the directory nor
// the collection, so it writes nothing there. A file the writer replaces while it loads can fail the load: run it again.
func OpenRead(dir string) (*Index, error) {
	if _, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("no vectors at %s (the server writes them as it embeds): %w", dir, err)
	}
	db, err := chromem.NewPersistentDB(dir, false)
	if err != nil {
		return nil, err
	}
	c := db.GetCollection("exchanges", noEmbed)
	if c == nil {
		return nil, fmt.Errorf("no vectors at %s yet: the server writes them as it embeds", dir)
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
type Vec struct {
	ID   int64
	Unit []float32
}

// Unit returns v scaled to length 1; nil for a zero vector or one of NaN, which is near nothing.
func Unit(v []float32) []float32 {
	var sum float64
	for _, f := range v {
		sum += float64(f) * float64(f)
	}
	n := math.Sqrt(sum)
	if n == 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return nil
	}
	out := make([]float32, len(v))
	for i, f := range v {
		out[i] = float32(float64(f) / n)
	}
	return out
}

// NearestIn is one look: the K vectors of Among nearest Query (all are unit vectors), leaving out those Skip names.
type NearestIn struct {
	Query []float32
	Among []Vec
	K     int
	Skip  func(id int64) bool
}

// Nearest returns, by cosine high to low and ties by id, at most K of Among; one of another length is near nothing.
// Pure: the same in gives the same out.
func Nearest(in NearestIn) []Hit {
	if in.K <= 0 || len(in.Query) == 0 {
		return nil
	}
	var hits []Hit
	for _, c := range in.Among {
		if len(c.Unit) != len(in.Query) || (in.Skip != nil && in.Skip(c.ID)) {
			continue
		}
		var dot float32
		for i, f := range in.Query {
			dot += f * c.Unit[i]
		}
		hits = append(hits, Hit{ID: c.ID, Score: dot})
	}
	slices.SortFunc(hits, func(a, b Hit) int { return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.ID, b.ID)) })
	return hits[:min(in.K, len(hits))]
}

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
