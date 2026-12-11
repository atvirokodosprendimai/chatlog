// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Encode is a vector as the blob the chunks table keeps: each float32 as its 4 bytes, little-endian, in order, nothing
// else. Pure; Decode is its inverse. The store refuses an empty blob, so an empty vector never reaches the table.
func Encode(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return b
}

// Decode is the vector of a blob Encode made. A blob that is empty, or not a whole number of 4-byte floats, is refused:
// it was not written by Encode. Pure.
func Decode(b []byte) ([]float32, error) {
	if len(b) == 0 || len(b)%4 != 0 {
		return nil, fmt.Errorf("a vector blob of %d bytes is not a whole, non-empty number of 4-byte floats", len(b))
	}
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v, nil
}
