// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package attention

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// sentenceSplit cuts a prompt into the sentences counted for repeats.
var sentenceSplit = regexp.MustCompile(`[.!?\n]+`)

// Score weighs every point the events hit, in the order of in.Points, then every prompt sentence the person repeated,
// sorted by its text.
func Score(in In) Out {
	var out Out
	for _, p := range in.Points {
		hits, top := 0, 0
		for _, e := range in.Events {
			if e.Kind != KindHis && e.Kind != KindError && e.Kind != KindDeny {
				continue
			}
			if p.RX == nil || !p.RX.MatchString(e.Text) {
				continue
			}
			if hits == 0 || in.Src[e.Kind] > top {
				top = in.Src[e.Kind]
			}
			hits++
		}
		if hits == 0 {
			continue
		}
		turns := in.Turn
		for _, e := range in.Events {
			if e.Kind == KindSaid && strings.Contains(e.Text, p.Name) {
				turns = in.Turn - e.Turn
			}
		}
		out.Items = append(out.Items, Item{Name: p.Name, Weight: min(100, top+min(30, 3*hits)+p.Cons), Turns: turns})
	}
	seen := map[string]int{}
	for _, e := range in.Events {
		if e.Kind != KindHis {
			continue
		}
		for _, s := range sentenceSplit.Split(strings.ToLower(e.Text), -1) {
			if s = strings.TrimSpace(s); len(s) > 12 {
				seen[s]++
			}
		}
	}
	var repeated []string
	for s, k := range seen {
		if k > 1 {
			repeated = append(repeated, s)
		}
	}
	sort.Strings(repeated)
	for _, s := range repeated {
		out.Items = append(out.Items, Item{Name: "his: " + cut(s, 60), Weight: min(100, 40+min(30, 3*seen[s])+30), Turns: in.Turn})
	}
	return out
}

// cut returns the first n bytes of s, shortened to the last whole rune.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// Lines makes the two context lines of an Out: the attention line (weight 60 or more, heaviest first, at most 5) and
// the neglected line (weight times turns, largest first, at most 5).
func Lines(o Out) LinesOut {
	var lo LinesOut
	for _, it := range o.Items {
		if it.Weight >= 60 {
			lo.Top = append(lo.Top, it)
		}
	}
	sort.SliceStable(lo.Top, func(i, j int) bool {
		a, b := lo.Top[i], lo.Top[j]
		if a.Weight != b.Weight {
			return a.Weight > b.Weight
		}
		return a.Name < b.Name
	})
	if len(lo.Top) > 5 {
		lo.Top = lo.Top[:5]
	}
	lo.Attention = "attention: none from hook"
	if len(lo.Top) > 0 {
		parts := make([]string, len(lo.Top))
		for i, it := range lo.Top {
			parts[i] = fmt.Sprintf("%d %s", it.Weight, it.Name)
		}
		lo.Attention = "attention: " + strings.Join(parts, " | ")
	}
	neg := append([]Item(nil), o.Items...)
	sort.SliceStable(neg, func(i, j int) bool {
		a, b := neg[i], neg[j]
		if a.Weight*a.Turns != b.Weight*b.Turns {
			return a.Weight*a.Turns > b.Weight*b.Turns
		}
		if a.Weight != b.Weight {
			return a.Weight > b.Weight
		}
		return a.Name < b.Name
	})
	if len(neg) > 5 {
		neg = neg[:5]
	}
	lo.Neglected = "neglected: none"
	if len(neg) > 0 {
		parts := make([]string, len(neg))
		for i, it := range neg {
			parts[i] = fmt.Sprintf("%d %s (%d)", it.Weight, it.Name, it.Turns)
		}
		lo.Neglected = "neglected: " + strings.Join(parts, " | ")
	}
	return lo
}

// Check names what the answer lacks of the lines: "attention:" when it has no attention line, then each top point
// whose name it does not hold, in Top order.
func Check(in CheckIn) CheckOut {
	var out CheckOut
	if !strings.Contains(in.Answer, "attention:") {
		out.Missing = append(out.Missing, "attention:")
	}
	for _, it := range in.Lines.Top {
		if !strings.Contains(in.Answer, it.Name) {
			out.Missing = append(out.Missing, it.Name)
		}
	}
	return out
}
