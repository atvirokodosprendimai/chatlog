// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import (
	"slices"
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

// The codec is tested in internal/vector/domain; this is the shell: Encode and Decode keep their signatures and give
// what the domain gives.
func TestCodecShellKeepsTheAPI(t *testing.T) {
	for _, c := range []struct {
		name string
		in   []float32
		want []float32 // nil: Encode refuses
	}{
		{"a stored vector comes back as it went", pad(1, -0.5), pad(1, -0.5)},
		{"another length is refused", make([]float32, 3), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, err := Encode(c.in)
			if (err != nil) != (c.want == nil) {
				t.Fatalf("Encode error %v, want refusal %v", err, c.want == nil)
			}
			if c.want == nil {
				return
			}
			got, err := Decode(b)
			if err != nil || !slices.Equal(got, c.want) || len(b) != BlobLen {
				t.Errorf("Decode %v, %v (blob %d bytes), want %d floats equal", len(got), err, len(b), len(c.want))
			}
		})
	}
}
