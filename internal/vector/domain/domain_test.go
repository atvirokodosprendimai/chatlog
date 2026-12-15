// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"
)

// pad is a Dim-float vector whose first values are vs and the rest zero.
func pad(vs ...float32) []float32 {
	v := make([]float32, Dim)
	copy(v, vs)
	return v
}

// blob is a BlobLen-byte blob whose first bytes are bs and the rest zero.
func blob(bs ...byte) []byte {
	b := make([]byte, BlobLen)
	copy(b, bs)
	return b
}

// bits is the bit pattern of each float: NaN and negative zero compare by it.
func bits(v []float32) []uint32 {
	out := make([]uint32, len(v))
	for i, f := range v {
		out[i] = math.Float32bits(f)
	}
	return out
}

// specials is a vector of the awkward floats (1, -0.5, +Inf, -0, NaN, the largest, the smallest) then a ramp.
func specials() []float32 {
	v := pad(1, -0.5, float32(math.Inf(1)), float32(math.Copysign(0, -1)), math.Float32frombits(0x7fc00000), math.MaxFloat32, math.SmallestNonzeroFloat32)
	for i := 7; i < Dim; i++ {
		v[i] = float32(i) / 7
	}
	return v
}

func TestEncode(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      EncodeIn
		want    EncodeOut
		wantErr string
	}{
		{"1.0 and -0.5 little-endian, the rest zero", EncodeIn{pad(1, -0.5)}, EncodeOut{blob(0x00, 0x00, 0x80, 0x3f, 0x00, 0x00, 0x00, 0xbf)}, ""},
		{"all zero", EncodeIn{pad()}, EncodeOut{blob()}, ""},
		{"inf, negative zero, NaN, largest, smallest and a ramp", EncodeIn{specials()}, EncodeOut{blobOf(specials())}, ""},
		{"no floats", EncodeIn{}, EncodeOut{}, "a vector of 0 floats: chatlog keeps 1024"},
		{"one float", EncodeIn{make([]float32, 1)}, EncodeOut{}, "a vector of 1 floats: chatlog keeps 1024"},
		{"one short", EncodeIn{make([]float32, 1023)}, EncodeOut{}, "a vector of 1023 floats: chatlog keeps 1024"},
		{"one long", EncodeIn{make([]float32, 1025)}, EncodeOut{}, "a vector of 1025 floats: chatlog keeps 1024"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Encode(c.in)
			if (err == nil) != (c.wantErr == "") || err != nil && !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if !bytes.Equal(got.Blob, c.want.Blob) {
				t.Errorf("blob of %d bytes differs from the wanted %d bytes", len(got.Blob), len(c.want.Blob))
			}
		})
	}
}

// blobOf is the blob of a vector made another way than Encode: each float's bits written byte by byte, low byte first.
func blobOf(v []float32) []byte {
	b := make([]byte, 0, 4*len(v))
	for _, f := range v {
		u := math.Float32bits(f)
		b = append(b, byte(u), byte(u>>8), byte(u>>16), byte(u>>24))
	}
	return b
}

func TestDecode(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      DecodeIn
		want    DecodeOut
		wantErr string
	}{
		{"1.0 and -0.5, the rest zero", DecodeIn{blob(0x00, 0x00, 0x80, 0x3f, 0x00, 0x00, 0x00, 0xbf)}, DecodeOut{pad(1, -0.5)}, ""},
		{"all zero", DecodeIn{blob()}, DecodeOut{pad()}, ""},
		{"inf, negative zero, NaN, largest, smallest and a ramp", DecodeIn{blobOf(specials())}, DecodeOut{specials()}, ""},
		{"no bytes", DecodeIn{}, DecodeOut{}, "a vector blob of 0 bytes: chatlog keeps 4096"},
		{"one byte", DecodeIn{make([]byte, 1)}, DecodeOut{}, "a vector blob of 1 bytes: chatlog keeps 4096"},
		{"three bytes", DecodeIn{make([]byte, 3)}, DecodeOut{}, "a vector blob of 3 bytes: chatlog keeps 4096"},
		{"four short", DecodeIn{make([]byte, 4092)}, DecodeOut{}, "a vector blob of 4092 bytes: chatlog keeps 4096"},
		{"one long", DecodeIn{make([]byte, 4097)}, DecodeOut{}, "a vector blob of 4097 bytes: chatlog keeps 4096"},
		{"four long", DecodeIn{make([]byte, 4100)}, DecodeOut{}, "a vector blob of 4100 bytes: chatlog keeps 4096"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Decode(c.in)
			if (err == nil) != (c.wantErr == "") || err != nil && !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if !slices.Equal(bits(got.Vec), bits(c.want.Vec)) {
				t.Errorf("vector of %d floats differs bit for bit from the wanted %d", len(got.Vec), len(c.want.Vec))
			}
		})
	}
}

// TestRoundTrip: Decode(Encode(v)) is v bit for bit.
func TestRoundTrip(t *testing.T) {
	for _, c := range []struct {
		name string
		in   []float32
		want []uint32
	}{
		{"zero", pad(), bits(pad())},
		{"two floats", pad(1, -0.5), bits(pad(1, -0.5))},
		{"the awkward floats and a ramp", specials(), bits(specials())},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, err := Encode(EncodeIn{Vec: c.in})
			if err != nil {
				t.Fatal(err)
			}
			d, err := Decode(DecodeIn{Blob: e.Blob})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(bits(d.Vec), c.want) {
				t.Errorf("round trip differs")
			}
		})
	}
}

func TestUnit(t *testing.T) {
	for _, c := range []struct {
		name string
		in   UnitIn
		want UnitOut
	}{
		{"3 4 scales to 0.6 0.8", UnitIn{[]float32{3, 4}}, UnitOut{[]float32{0.6, 0.8}}},
		{"a unit stays", UnitIn{[]float32{1, 0}}, UnitOut{[]float32{1, 0}}},
		{"a negative", UnitIn{[]float32{0, -2}}, UnitOut{[]float32{0, -1}}},
		{"zero has no unit", UnitIn{[]float32{0, 0}}, UnitOut{}},
		{"empty has no unit", UnitIn{}, UnitOut{}},
		{"NaN has no unit", UnitIn{[]float32{float32(math.NaN()), 1}}, UnitOut{}},
		{"infinity has no unit", UnitIn{[]float32{float32(math.Inf(1)), 1}}, UnitOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Unit(c.in)
			if (got.Unit == nil) != (c.want.Unit == nil) || len(got.Unit) != len(c.want.Unit) {
				t.Fatalf("%v, want %v", got.Unit, c.want.Unit)
			}
			for i := range got.Unit {
				if math.Abs(float64(got.Unit[i]-c.want.Unit[i])) > 1e-6 {
					t.Errorf("%v, want %v", got.Unit, c.want.Unit)
				}
			}
		})
	}
}

func TestNearest(t *testing.T) {
	u := func(v ...float32) []float32 { return Unit(UnitIn{Vec: v}).Unit }
	among := []Vec{{1, u(1, 0)}, {2, u(0.8, 0.6)}, {3, u(0.8, -0.6)}, {4, u(0, 1)}, {5, u(-1, 0)}, {6, u(1, 0, 0)}, {7, u(0, 0)}}
	q := u(1, 0)
	onlyFirstTwo := func(id int64) bool {
		if id > 2 {
			panic("Skip asked of an id that cannot enter the K best")
		}
		return false
	}
	for _, c := range []struct {
		name string
		in   NearestIn
		want NearestOut
	}{
		{"the 3 best, the tie at 0.8 to the lower id", NearestIn{Query: q, Among: among, K: 3}, NearestOut{[]Hit{{1, 1}, {2, 0.8}, {3, 0.8}}}},
		{"skip leaves one out", NearestIn{Query: q, Among: among, K: 2, Skip: func(id int64) bool { return id == 1 }}, NearestOut{[]Hit{{2, 0.8}, {3, 0.8}}}},
		{"skip is asked only of one that would enter", NearestIn{Query: q, Among: among, K: 2, Skip: onlyFirstTwo}, NearestOut{[]Hit{{1, 1}, {2, 0.8}}}},
		{"K above the count gives all of one length, the zero and the long one left out", NearestIn{Query: q, Among: among, K: 10},
			NearestOut{[]Hit{{1, 1}, {2, 0.8}, {3, 0.8}, {4, 0}, {5, -1}}}},
		{"K 0 is nothing", NearestIn{Query: q, Among: among, K: 0}, NearestOut{}},
		{"negative K is nothing", NearestIn{Query: q, Among: among, K: -1}, NearestOut{}},
		{"no query is nothing", NearestIn{Among: among, K: 3}, NearestOut{}},
		{"nothing to search", NearestIn{Query: q, K: 3}, NearestOut{}},
		{"a query of another length finds the one of that length", NearestIn{Query: u(1, 0, 0), Among: among, K: 3}, NearestOut{[]Hit{{6, 1}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Nearest(c.in).Hits
			if len(got) != len(c.want.Hits) {
				t.Fatalf("%v, want %v", got, c.want.Hits)
			}
			for i, h := range got {
				if h.ID != c.want.Hits[i].ID || math.Abs(float64(h.Score-c.want.Hits[i].Score)) > 1e-6 {
					t.Errorf("%v, want %v", got, c.want.Hits)
				}
			}
		})
	}
}
