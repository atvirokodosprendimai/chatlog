// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"
)

// pad is a Dim-float vector whose first values are vs and the rest zero: the length every stored vector has.
func pad(vs ...float32) []float32 {
	v := make([]float32, Dim)
	copy(v, vs)
	return v
}

// mustEncode is Encode for a vector a test knows is Dim floats long.
func mustEncode(t testing.TB, v []float32) []byte {
	t.Helper()
	b, err := Encode(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestCodecRoundTrip: Decode(Encode(v)) is v bit for bit, NaN, infinities and negative zero too, and the blob is the
// little-endian bytes of each float in order (the shape the table promises to any other reader), 4096 bytes.
func TestCodecRoundTrip(t *testing.T) {
	v := pad(1, -0.5, float32(math.Inf(1)), float32(math.Copysign(0, -1)), float32(math.NaN()), math.MaxFloat32, math.SmallestNonzeroFloat32)
	for i := 7; i < Dim; i++ {
		v[i] = float32(i) / 7
	}
	b := mustEncode(t, v)
	if len(b) != 4096 {
		t.Fatalf("blob %d bytes, want 4096", len(b))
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
		t.Fatalf("round trip differs")
	}
}

// TestCodecRefusesOtherLengths: chatlog's embedder is bge-m3, so a vector is exactly 1024 float32; Encode refuses any
// other length and Decode any blob that is not 4096 bytes, saying the length they got.
func TestCodecRefusesOtherLengths(t *testing.T) {
	if Dim != 1024 {
		t.Fatalf("Dim %d, want 1024 (bge-m3)", Dim)
	}
	for _, n := range []int{0, 1, 1023, 1025} {
		if _, err := Encode(make([]float32, n)); err == nil || !strings.Contains(err.Error(), "1024") {
			t.Errorf("Encode of %d floats: %v, want a refusal naming 1024", n, err)
		}
	}
	for _, n := range []int{0, 1, 3, 4092, 4097, 4100} {
		if _, err := Decode(make([]byte, n)); err == nil {
			t.Errorf("Decode of %d bytes: no error", n)
		}
	}
}
