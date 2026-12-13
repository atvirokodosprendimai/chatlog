// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// testCtx is the context every test of the package works in: its own default project is "p", the made-up literal most
// tests write under first (a project a caller does not name as its own must be one the store knows).
var testCtx = store.WithOwn(context.Background(), "p")

// Fuse and Window keep their API over the domain (the logic is tested in internal/search/domain).
func TestFuseAndWindowKeepTheirAPI(t *testing.T) {
	for _, c := range []struct {
		name  string
		lists [][]int64
		want  []int64
	}{
		{"both lists", [][]int64{{1, 2, 3}, {3, 4}}, []int64{3, 1, 2, 4}},
		{"one list keeps its order", [][]int64{{5, 6}, nil}, []int64{5, 6}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Fuse(c.lists...); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("%v, want %v", got, c.want)
			}
		})
	}
	if got := Window("xxxxxxxxxx cmd cmd yyyyyyyyyy", []string{"cmd"}, 12); got != " cmd cmd yyy" {
		t.Fatalf("%q", got)
	}
}

func TestRerankTextForms(t *testing.T) {
	c := candidate{words: "kur TEI", answer: "TEI ten", embed: "EMBEDTEXT", text: strings.Repeat("x ", 9000) + "bge endpoint"}
	if got := rerankText(FormHead, c, []string{"endpoint"}); !strings.HasPrefix(got, "EMBED") {
		t.Fatal(got)
	}
	if got := rerankText(FormWordsAnswer, c, nil); !strings.Contains(got, "kur TEI") || !strings.Contains(got, "TEI ten") {
		t.Fatal(got)
	}
	got := rerankText(FormWindow, c, []string{"endpoint"})
	if !strings.Contains(got, "kur TEI") || !strings.Contains(got, "bge endpoint") || len(got) > maxRerankBytes {
		t.Fatalf("%d", len(got))
	}
}
