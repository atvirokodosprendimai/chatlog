// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import (
	"slices"
	"testing"
)

func ids(hits []Hit) []int64 {
	var out []int64
	for _, h := range hits {
		out = append(out, h.ID)
	}
	return out
}

// The ranking is tested in internal/vector/domain; this is the shell: Unit, Nearest, Vec and NearestIn keep their API.
func TestNearestShellKeepsTheAPI(t *testing.T) {
	among := []Vec{{ID: 1, Unit: Unit([]float32{1, 0})}, {ID: 2, Unit: Unit([]float32{0, 1})}, {ID: 3, Unit: Unit([]float32{0, 0})}}
	q := Unit([]float32{1, 0})
	for _, c := range []struct {
		name string
		in   NearestIn
		want []int64
	}{
		{"the nearest, the zero vector near nothing", NearestIn{Query: q, Among: among, K: 5}, []int64{1, 2}},
		{"skip", NearestIn{Query: q, Among: among, K: 5, Skip: func(id int64) bool { return id == 1 }}, []int64{2}},
		{"K 0", NearestIn{Query: q, Among: among}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ids(Nearest(c.in)); !slices.Equal(got, c.want) {
				t.Errorf("%v, want %v", got, c.want)
			}
		})
	}
	if Unit([]float32{0, 0}) != nil {
		t.Error("a zero vector has no unit")
	}
}
