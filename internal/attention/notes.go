// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package attention

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	pointName = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
	srcKind   = regexp.MustCompile(`^[a-z]{1,16}$`)
)

// ParseNotes reads the notes under the attention prefix: "p/<name>" = "<cons> :: <regex>" is a point, "src/<kind>" =
// "<weight>" a source weight; any other key ("00" included) is not read. A p/ or src/ note that does not read is named
// in Bad and skipped. Points come sorted by name.
func ParseNotes(in NotesIn) NotesOut {
	out := NotesOut{Src: map[string]int{}}
	for _, n := range in.Notes {
		switch {
		case strings.HasPrefix(n.Key, "p/"):
			p, ok := parsePoint(strings.TrimPrefix(n.Key, "p/"), n.Value)
			if !ok {
				out.Bad = append(out.Bad, n.Key)
				continue
			}
			out.Points = append(out.Points, p)
		case strings.HasPrefix(n.Key, "src/"):
			kind := strings.TrimPrefix(n.Key, "src/")
			w, ok := percent(n.Value)
			if !srcKind.MatchString(kind) || !ok {
				out.Bad = append(out.Bad, n.Key)
				continue
			}
			out.Src[kind] = w
		}
	}
	sort.SliceStable(out.Points, func(i, j int) bool { return out.Points[i].Name < out.Points[j].Name })
	return out
}

// parsePoint reads one point note: its name, and its value "<cons> :: <regex>" split on the first " :: ".
func parsePoint(name, value string) (Point, bool) {
	if !pointName.MatchString(name) {
		return Point{}, false
	}
	c, rx, found := strings.Cut(value, " :: ")
	if !found {
		return Point{}, false
	}
	cons, ok := percent(c)
	rx = strings.TrimSpace(rx)
	if !ok || rx == "" {
		return Point{}, false
	}
	re, err := regexp.Compile("(?i)" + rx)
	if err != nil {
		return Point{}, false
	}
	return Point{Name: name, Cons: cons, RX: re}, true
}

// percent reads a decimal int 0..100.
func percent(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil && n >= 0 && n <= 100
}
