// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Dim is the length of every vector chatlog keeps: its embedder is always bge-m3, 1024 float32. BlobLen is that vector
// as a blob, 4096 bytes. Encode, Decode, the store's write and doctor --fix all check against these two, so a vector of
// any other length never reaches the table.
const (
	Dim     = 1024
	BlobLen = 4 * Dim
)

// Encode is a vector as the blob the chunks table keeps: each float32 as its 4 bytes, little-endian, in order, nothing
// else. A vector that is not Dim floats long is refused, saying the length it had. Pure; Decode is its inverse.
func Encode(v []float32) ([]byte, error) {
	if len(v) != Dim {
		return nil, fmt.Errorf("a vector of %d floats: chatlog keeps %d (bge-m3)", len(v), Dim)
	}
	b := make([]byte, BlobLen)
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return b, nil
}

// Decode is the vector of a blob Encode made. A blob that is not BlobLen bytes was not written by Encode and is refused.
// Pure.
func Decode(b []byte) ([]float32, error) {
	if len(b) != BlobLen {
		return nil, fmt.Errorf("a vector blob of %d bytes: chatlog keeps %d (%d float32, bge-m3)", len(b), BlobLen, Dim)
	}
	v := make([]float32, Dim)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v, nil
}
