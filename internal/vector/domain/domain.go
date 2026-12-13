// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/vector: the one blob form of a vector (Encode, Decode), a vector scaled to
// unit length (Unit) and the K nearest of a set of unit vectors by cosine (Nearest). It reads no file, store or clock
// and calls nothing outside: internal/vector, the shell, reads the chunks table and the chromem files and hands it
// plain values.
//
// Intent: the numbers of a vector index (its stored bytes, its cosine, its ranking) decided in one place that tests
// offline. Invariants: the blob is each float32 as 4 little-endian bytes, 4096 bytes, exactly what the chunks table
// has always held; ties rank by the lower id; the same In gives the same Out. Promise: every exported func takes one In
// by value and returns one Out.
package domain

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
)

// Dim is the length of every vector chatlog keeps: its embedder is always bge-m3, 1024 float32. BlobLen is that vector
// as a blob, 4096 bytes. Encode and Decode check against these two, so a vector of any other length never reaches the
// table.
const (
	Dim     = 1024
	BlobLen = 4 * Dim
)

// EncodeIn is the vector to turn into its blob.
type EncodeIn struct{ Vec []float32 }

// EncodeOut is the blob the chunks table keeps.
type EncodeOut struct{ Blob []byte }

// Encode is a vector as the blob the chunks table keeps: each float32 as its 4 bytes, little-endian, in order, nothing
// else. A vector that is not Dim floats long is refused, saying the length it had. Decode is its inverse.
func Encode(in EncodeIn) (EncodeOut, error) {
	if len(in.Vec) != Dim {
		return EncodeOut{}, fmt.Errorf("a vector of %d floats: chatlog keeps %d (bge-m3)", len(in.Vec), Dim)
	}
	b := make([]byte, BlobLen)
	for i, f := range in.Vec {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return EncodeOut{Blob: b}, nil
}

// DecodeIn is a blob of the chunks table.
type DecodeIn struct{ Blob []byte }

// DecodeOut is the vector of the blob.
type DecodeOut struct{ Vec []float32 }

// Decode is the vector of a blob Encode made. A blob that is not BlobLen bytes was not written by Encode and is refused.
func Decode(in DecodeIn) (DecodeOut, error) {
	if len(in.Blob) != BlobLen {
		return DecodeOut{}, fmt.Errorf("a vector blob of %d bytes: chatlog keeps %d (%d float32, bge-m3)", len(in.Blob), BlobLen, Dim)
	}
	v := make([]float32, Dim)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(in.Blob[4*i:]))
	}
	return DecodeOut{Vec: v}, nil
}

// UnitIn is the vector to scale.
type UnitIn struct{ Vec []float32 }

// UnitOut is the vector scaled to length 1; nil for a zero vector or one of NaN or infinity, which is near nothing.
type UnitOut struct{ Unit []float32 }

// Unit returns the vector scaled to length 1, so a dot product of two is their cosine.
func Unit(in UnitIn) UnitOut {
	var sum float64
	for _, f := range in.Vec {
		sum += float64(f) * float64(f)
	}
	n := math.Sqrt(sum)
	if n == 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return UnitOut{}
	}
	out := make([]float32, len(in.Vec))
	for i, f := range in.Vec {
		out[i] = float32(float64(f) / n)
	}
	return UnitOut{Unit: out}
}

// Hit is one nearest neighbour.
type Hit struct {
	ID    int64
	Score float32
}

// Vec is one vector by its id, of unit length (Unit makes it so), so a dot product is its cosine.
type Vec struct {
	ID   int64
	Unit []float32
}

// NearestIn is one look: the K vectors of Among nearest Query (all are unit vectors), leaving out those Skip names.
type NearestIn struct {
	Query []float32
	Among []Vec
	K     int
	Skip  func(id int64) bool
}

// NearestOut is the hits, best first.
type NearestOut struct{ Hits []Hit }

// Nearest returns, by cosine high to low and ties by id, at most K of Among; one of another length is near nothing.
// It keeps only the K best so far, and asks Skip only of one that would enter them.
func Nearest(in NearestIn) NearestOut {
	if in.K <= 0 || len(in.Query) == 0 {
		return NearestOut{}
	}
	q := in.Query
	hits := make([]Hit, 0, min(in.K, len(in.Among))+1) // a huge K costs no more than the vectors there are
	for _, c := range in.Among {
		if len(c.Unit) != len(q) {
			continue
		}
		h := Hit{ID: c.ID, Score: dot(q, c.Unit)}
		if len(hits) == in.K && !before(h, hits[len(hits)-1]) {
			continue
		}
		if in.Skip != nil && in.Skip(c.ID) {
			continue
		}
		i, _ := slices.BinarySearchFunc(hits, h, func(a, b Hit) int {
			if before(a, b) {
				return -1
			}
			return 1
		})
		hits = slices.Insert(hits, i, h)[:min(len(hits)+1, in.K)]
	}
	return NearestOut{Hits: hits}
}

// before says a ranks above b: a higher score, or the same score and a lower id.
func before(a, b Hit) bool {
	return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.ID, b.ID)) < 0
}

// dot is the dot product of two vectors of one length, four at a time.
func dot(a, b []float32) float32 {
	b = b[:len(a)]
	var s0, s1, s2, s3 float32
	i := 0
	for ; i+4 <= len(a); i += 4 {
		s0 += a[i] * b[i]
		s1 += a[i+1] * b[i+1]
		s2 += a[i+2] * b[i+2]
		s3 += a[i+3] * b[i+3]
	}
	for ; i < len(a); i++ {
		s0 += a[i] * b[i]
	}
	return (s0 + s1) + (s2 + s3)
}
