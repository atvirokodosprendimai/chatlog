// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import "github.com/atvirokodosprendimai/chatlog/internal/vector/domain"

// Dim is the length of every vector chatlog keeps: its embedder is always bge-m3, 1024 float32. BlobLen is that vector
// as a blob, 4096 bytes. Encode, Decode, the store's write and doctor --fix all check against these two, so a vector of
// any other length never reaches the table.
const (
	Dim     = domain.Dim
	BlobLen = domain.BlobLen
)

// Encode is a vector as the blob the chunks table keeps: each float32 as its 4 bytes, little-endian, in order, nothing
// else. A vector that is not Dim floats long is refused, saying the length it had. Pure (the T is in
// internal/vector/domain); Decode is its inverse.
func Encode(v []float32) ([]byte, error) {
	out, err := domain.Encode(domain.EncodeIn{Vec: v})
	return out.Blob, err
}

// Decode is the vector of a blob Encode made. A blob that is not BlobLen bytes was not written by Encode and is refused.
func Decode(b []byte) ([]float32, error) {
	out, err := domain.Decode(domain.DecodeIn{Blob: b})
	return out.Vec, err
}
