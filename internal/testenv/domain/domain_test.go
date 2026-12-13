// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"strings"
	"testing"
)

func TestSockParent(t *testing.T) {
	for _, c := range []struct {
		name string
		in   SockParentIn
		want SockParentOut
	}{
		{"a long temp dir, like macOS's, goes to the fallback", SockParentIn{Tmp: "/var/folders/zz/zyxvpxvq6csfxvn_n0000000000000/T/TestClientSendsAWalkToKVReadWalk1234567890", Max: 70, Fallback: "/tmp"}, SockParentOut{Dir: "/tmp"}},
		{"a short temp dir is kept", SockParentIn{Tmp: "/tmp/x", Max: 70, Fallback: "/tmp"}, SockParentOut{Dir: "/tmp/x"}},
		{"the longest temp dir kept", SockParentIn{Tmp: strings.Repeat("d", 70-16), Max: 70, Fallback: "/tmp"}, SockParentOut{Dir: strings.Repeat("d", 70-16)}},
		{"one byte more goes to the fallback", SockParentIn{Tmp: strings.Repeat("d", 70-15), Max: 70, Fallback: "/tmp"}, SockParentOut{Dir: "/tmp"}},
		{"the fallback is the caller's", SockParentIn{Tmp: strings.Repeat("d", 100), Max: 70, Fallback: "/short"}, SockParentOut{Dir: "/short"}},
		{"an empty temp dir is kept", SockParentIn{Tmp: "", Max: 70, Fallback: "/tmp"}, SockParentOut{Dir: ""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SockParent(c.in); got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestBadSockLines(t *testing.T) {
	for _, c := range []struct {
		name string
		in   BadSockLinesIn
		want BadSockLinesOut
	}{
		{"a socket under t.TempDir", BadSockLinesIn{"\tsock := filepath.Join(t.TempDir(), \"old" + ".sock\")"}, BadSockLinesOut{[]int{1}}},
		{"a variable assigned from t.TempDir", BadSockLinesIn{"\tdir := t.TempDir()\n\tsock := filepath.Join(dir, \"s" + ".sock\")"}, BadSockLinesOut{[]int{2}}},
		{"a join onto an unknown variable", BadSockLinesIn{"\tsock := filepath.Join(h.dir, \"s" + ".sock\")"}, BadSockLinesOut{[]int{1}}},
		{"a join onto SockDir", BadSockLinesIn{"\tsock := filepath.Join(testenv.SockDir(t), \"s" + ".sock\")"}, BadSockLinesOut{}},
		{"two sockets joined onto a SockDir variable", BadSockLinesIn{"\tdir := testenv.SockDir(t)\n\ta, b := filepath.Join(dir, \"a" + ".sock\"), filepath.Join(dir, \"b" + ".sock\")"}, BadSockLinesOut{}},
		{"a variable counts only in its own function", BadSockLinesIn{"func A() {\n\tdir := testenv.SockDir(t)\n}\nfunc B() {\n\tdir := t.TempDir()\n\tsock := filepath.Join(dir, \"s" + ".sock\")\n}"}, BadSockLinesOut{[]int{6}}},
		{"a join split over lines", BadSockLinesIn{"\tsock := filepath.Join(\n\t\ttestenv.SockDir(t),\n\t\t\"s" + ".sock\")"}, BadSockLinesOut{}},
		{"a raw string name under t.TempDir", BadSockLinesIn{"\tsock := filepath.Join(t.TempDir(), `s.so" + "ck`)"}, BadSockLinesOut{[]int{1}}},
		{"SockDir and t.TempDir on one line", BadSockLinesIn{"\ta, b := filepath.Join(testenv.SockDir(t), \"a" + ".sock\"), filepath.Join(t.TempDir(), \"b" + ".sock\")"}, BadSockLinesOut{[]int{1}}},
		{"t.TempDir without a socket name", BadSockLinesIn{"\tdir := t.TempDir()\n\tp := filepath.Join(dir, \"data.db\")"}, BadSockLinesOut{}},
		{"empty source", BadSockLinesIn{""}, BadSockLinesOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := BadSockLines(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
