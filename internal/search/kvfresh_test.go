// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"reflect"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/search/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// freshIn is the roles (system notes; none is every default) and keys with the age of their last write in days.
type freshIn struct {
	System []system.Note
	Ages   map[string]float64
}

// freshOut is each key's freshness factor and the line rank_why says of it.
type freshOut struct {
	Factors map[string]float64
	Why     string
}

func freshOf(in freshIn) freshOut {
	roles := system.Resolve(system.ResolveIn{Notes: in.System}).Roles
	out := freshOut{Factors: map[string]float64{}, Why: kvFreshWhy(roles)}
	for k, d := range in.Ages {
		out.Factors[k] = domain.Factor(domain.FactorIn{Lasting: roles.List("lasting"), Key: k, GlobalPrefix: store.GlobalPrefix, Age: time.Duration(d * 24 * float64(time.Hour))}).F
	}
	return out
}

// A key under a lasting prefix of the roles ages six times slower; with none (the default) every key ages alike, and the
// why line names the lasting prefixes only when there are some.
func TestKVFreshReadsTheLastingRole(t *testing.T) {
	ages := map[string]float64{"a0/x": 30, "global/b0/y": 180, "c0/z": 30, "a0": 0}
	for _, c := range []struct {
		name string
		in   freshIn
		want freshOut
	}{
		{"no notes: no lasting prefix", freshIn{Ages: ages}, freshOut{
			Factors: map[string]float64{"a0/x": 0.5, "global/b0/y": 1.0 / 7, "c0/z": 0.5, "a0": 1},
			Why:     "fresh: each score x 1/(1 + age_days/30) by its key's last write; a negative score divided"}},
		{"made-up lasting prefixes", freshIn{System: []system.Note{{Key: "system/lasting", Value: "a0/ b0/"}}, Ages: ages}, freshOut{
			Factors: map[string]float64{"a0/x": 1 / (1 + 30.0/180), "global/b0/y": 0.5, "c0/z": 0.5, "a0": 1},
			Why:     "fresh: each score x 1/(1 + age_days/30) by its key's last write (a0/ b0/: age_days/180); a negative score divided"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := freshOf(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}
