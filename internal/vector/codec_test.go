// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import (
	"bytes"
	"math"
	"slices"
	"testing"
)

// TestCodecRoundTrip: Decode(Encode(v)) is v bit for bit, NaN, infinities and negative zero too, and the blob is the
// little-endian bytes of each float in order (the shape the table promises to any other reader).
func TestCodecRoundTrip(t *testing.T) {
	v := []float32{1, -0.5, float32(math.Inf(1)), float32(math.Copysign(0, -1)), float32(math.NaN()), math.MaxFloat32, math.SmallestNonzeroFloat32}
	b := Encode(v)
	if len(b) != 4*len(v) {
		t.Fatalf("blob %d bytes, want %d", len(b), 4*len(v))
	}
	if !bytes.Equal(b[:8], []byte{0x00, 0x00, 0x80, 0x3f, 0x00, 0x00, 0x00, 0xbf}) {
		t.Fatalf("first two floats encode as % x, want 1.0 and -0.5 little-endian", b[:8])
	}
	got, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	bits := func(v []float32) []uint32 {
		out := make([]uint32, len(v))
		for i, f := range v {
			out[i] = math.Float32bits(f)
		}
		return out
	}
	if !slices.Equal(bits(got), bits(v)) {
		t.Fatalf("round trip %v, want %v", got, v)
	}
	big := make([]float32, 1024)
	for i := range big {
		big[i] = float32(i) / 7
	}
	if b := Encode(big); len(b) != 4096 {
		t.Fatalf("a 1024-float vector is %d bytes, want 4 KiB", len(b))
	}
}

// TestDecodeRefusesTornBlob: a blob that is empty or not a whole number of floats was not made by Encode.
func TestDecodeRefusesTornBlob(t *testing.T) {
	for _, n := range []int{0, 1, 3, 4097} {
		if _, err := Decode(make([]byte, n)); err == nil {
			t.Errorf("Decode of %d bytes: no error", n)
		}
	}
}
