// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
)

func TestKvLinkOrder(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvLinkOrderIn
		want KvLinkOrderOut
	}{
		{"nothing", KvLinkOrderIn{}, KvLinkOrderOut{}},
		{"by subject, a solution first, then predicate and object; a repeat once", KvLinkOrderIn{Links: []KvLink{
			{S: "b", P: "uses", O: "x"},
			{S: "a", P: "see_also", O: "z"},
			{S: "a", P: "solved_by", O: "y"},
			{S: "a", P: "fixed_by", O: "x"},
			{S: "a", P: "see_also", O: "z"},
			{S: "a", P: "see_also", O: "z", OProject: "k1"},
		}}, KvLinkOrderOut{Links: []KvLink{
			{S: "a", P: "fixed_by", O: "x"},
			{S: "a", P: "solved_by", O: "y"},
			{S: "a", P: "see_also", O: "z"},
			{S: "a", P: "see_also", O: "z", OProject: "k1"},
			{S: "b", P: "uses", O: "x"},
		}}},
	} {
		if got := KvLinkOrder(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvWalkLevel(t *testing.T) {
	inverse := map[string]string{"uses": "used_by", "supersedes": "superseded_by", "docs": "docs_of"}
	links := []KvLink{
		{S: "a", P: "uses", O: "b"},
		{S: "c", P: "supersedes", O: "a"},
		{S: "a", P: "docs", O: "README.md"},
		{S: "a", P: "see_also", O: "p/q", OProject: "other"},
	}
	for _, c := range []struct {
		name string
		in   KvWalkLevelIn
		want KvWalkLevelOut
	}{
		{"the far ends of each link, the first link that names one", KvWalkLevelIn{Links: links, Frontier: []string{"a"}, Inverse: inverse}, KvWalkLevelOut{
			Cand: []KvEnd{{Key: "b"}, {Key: "c"}, {Key: "README.md"}, {Project: "other", Key: "p/q"}},
			Via: map[KvEnd]KvVia{
				{Key: "b"}:                     {S: "a", P: "uses", O: "b", Inverse: "used_by"},
				{Key: "c"}:                     {S: "c", P: "supersedes", O: "a"},
				{Key: "README.md"}:             {S: "a", P: "docs", O: "README.md", Inverse: "docs_of"},
				{Project: "other", Key: "p/q"}: {S: "a", P: "see_also", O: "p/q"},
			},
			Docs: map[KvEnd]bool{{Key: "b"}: false, {Key: "c"}: false, {Key: "README.md"}: true, {Project: "other", Key: "p/q"}: false},
		}},
		{"an end met before is not met again", KvWalkLevelIn{Links: links[:2], Frontier: []string{"a"}, Seen: map[KvEnd]bool{{Key: "b"}: true}, Inverse: inverse}, KvWalkLevelOut{
			Cand: []KvEnd{{Key: "c"}},
			Via:  map[KvEnd]KvVia{{Key: "c"}: {S: "c", P: "supersedes", O: "a"}},
			Docs: map[KvEnd]bool{{Key: "c"}: false},
		}},
		{"a link that names its object's project does not touch this scope's key", KvWalkLevelIn{
			Links: []KvLink{{S: "x", P: "uses", O: "a", OProject: "other"}}, Frontier: []string{"a"}, Inverse: inverse,
		}, KvWalkLevelOut{Via: map[KvEnd]KvVia{}, Docs: map[KvEnd]bool{}}},
		{"no frontier, no far end", KvWalkLevelIn{Links: links, Inverse: inverse}, KvWalkLevelOut{Via: map[KvEnd]KvVia{}, Docs: map[KvEnd]bool{}}},
	} {
		if got := KvWalkLevel(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvWalkPart(t *testing.T) {
	k1, k2 := KvEnd{Key: "k1"}, KvEnd{Key: "k2"}
	g := KvEnd{Key: "global/rule/g"}
	gStored := KvEnd{Key: "rule/g"}
	other := KvEnd{Project: "other", Key: "k1"}
	for _, c := range []struct {
		name string
		in   KvWalkPartIn
		want KvWalkPartOut
	}{
		{"a key with its head is returned and walked on", KvWalkPartIn{Part: []KvEnd{k1}, Heads: map[KvEnd]string{k1: "h1"}, Cap: 10},
			KvWalkPartOut{Items: []KvWalkItem{{End: k1, Head: "h1"}}, Next: []string{"k1"}, Mark: []KvEnd{k1}}},
		{"keys only leaves the head out", KvWalkPartIn{Part: []KvEnd{k1}, Heads: map[KvEnd]string{k1: "h1"}, KeysOnly: true, Cap: 10},
			KvWalkPartOut{Items: []KvWalkItem{{End: k1}}, Next: []string{"k1"}, Mark: []KvEnd{k1}}},
		{"a pointer is dropped unless objects are asked", KvWalkPartIn{Part: []KvEnd{k1}, Cap: 10},
			KvWalkPartOut{Mark: []KvEnd{k1}}},
		{"a pointer is an object when asked, never walked on", KvWalkPartIn{Part: []KvEnd{k1}, Objects: true, Cap: 10},
			KvWalkPartOut{Items: []KvWalkItem{{End: k1, Object: true}}, Mark: []KvEnd{k1}}},
		{"a deleted key is no object", KvWalkPartIn{Part: []KvEnd{k1}, Dead: map[KvEnd]bool{k1: true}, Objects: true, Cap: 10},
			KvWalkPartOut{Mark: []KvEnd{k1}}},
		{"a docs path is an object even where a key has its name", KvWalkPartIn{Part: []KvEnd{k1}, Heads: map[KvEnd]string{k1: "h1"}, Docs: map[KvEnd]bool{k1: true}, Objects: true, Cap: 10},
			KvWalkPartOut{Items: []KvWalkItem{{End: k1, Object: true}}, Mark: []KvEnd{k1}}},
		{"a docs path is shown even where a deleted key had its name", KvWalkPartIn{Part: []KvEnd{k1}, Dead: map[KvEnd]bool{k1: true}, Docs: map[KvEnd]bool{k1: true}, Objects: true, Cap: 10},
			KvWalkPartOut{Items: []KvWalkItem{{End: k1, Object: true}}, Mark: []KvEnd{k1}}},
		{"another project's key is reached, not walked on", KvWalkPartIn{Part: []KvEnd{other}, Heads: map[KvEnd]string{other: "h"}, Cap: 10},
			KvWalkPartOut{Items: []KvWalkItem{{End: other, Head: "h"}}, Mark: []KvEnd{other}}},
		{"a global note is walked on as its stored name too", KvWalkPartIn{Part: []KvEnd{g}, Heads: map[KvEnd]string{g: "h"}, Cap: 10},
			KvWalkPartOut{Items: []KvWalkItem{{End: g, Head: "h"}}, Next: []string{"global/rule/g", "rule/g"}, Mark: []KvEnd{g, gStored}}},
		{"unless the stored name was met", KvWalkPartIn{Part: []KvEnd{g}, Heads: map[KvEnd]string{g: "h"}, Seen: map[KvEnd]bool{gStored: true}, Cap: 10},
			KvWalkPartOut{Items: []KvWalkItem{{End: g, Head: "h"}}, Next: []string{"global/rule/g"}, Mark: []KvEnd{g}}},
		{"or came earlier in the same part", KvWalkPartIn{Part: []KvEnd{gStored, g}, Heads: map[KvEnd]string{g: "h", gStored: "s"}, Cap: 10},
			KvWalkPartOut{Items: []KvWalkItem{{End: gStored, Head: "s"}, {End: g, Head: "h"}}, Next: []string{"rule/g", "global/rule/g"}, Mark: []KvEnd{gStored, g}}},
		{"the cap stops the walk inside the part", KvWalkPartIn{Part: []KvEnd{k1, k2}, Heads: map[KvEnd]string{k1: "h1", k2: "h2"}, Cap: 1},
			KvWalkPartOut{Items: []KvWalkItem{{End: k1, Head: "h1"}}, Next: []string{"k1"}, Mark: []KvEnd{k1, k2}, Truncated: true}},
		{"a part that starts at the cap returns nothing", KvWalkPartIn{Part: []KvEnd{k1}, Heads: map[KvEnd]string{k1: "h1"}, Cap: 3, Have: 3},
			KvWalkPartOut{Mark: []KvEnd{k1}, Truncated: true}},
		{"an end that is dropped does not count against the cap", KvWalkPartIn{Part: []KvEnd{k1, k2}, Heads: map[KvEnd]string{k2: "h2"}, Cap: 1},
			KvWalkPartOut{Items: []KvWalkItem{{End: k2, Head: "h2"}}, Next: []string{"k2"}, Mark: []KvEnd{k1, k2}}},
	} {
		if got := KvWalkPart(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvHeads(t *testing.T) {
	rows := []KvHeadRow{{Key: "a", Value: "1"}, {Key: "b", Value: "2", Deleted: true}}
	for _, c := range []struct {
		name string
		in   KvHeadsIn
		want KvHeadsOut
	}{
		{"nothing", KvHeadsIn{}, KvHeadsOut{Heads: map[string]string{}, Dead: map[string]bool{}}},
		{"a deleted key is dead", KvHeadsIn{Rows: rows}, KvHeadsOut{Heads: map[string]string{"a": "1"}, Dead: map[string]bool{"b": true}}},
		{"with deleted its last value is its head", KvHeadsIn{Rows: rows, WithDeleted: true}, KvHeadsOut{Heads: map[string]string{"a": "1", "b": "2"}, Dead: map[string]bool{}}},
		{"the global names get their prefix back", KvHeadsIn{Prefix: "global/", Rows: rows}, KvHeadsOut{Heads: map[string]string{"global/a": "1"}, Dead: map[string]bool{"global/b": true}}},
	} {
		if got := KvHeads(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}
