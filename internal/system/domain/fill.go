// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"strings"
)

// FillIn is a text and the values the caller has, by var name.
type FillIn struct {
	Text string
	Vars map[string]string
}

// FillOut is the text with every var the caller had replaced, and the names of the vars it had not (sorted, once).
type FillOut struct {
	Text    string
	Unknown []string
}

// Fill replaces each {name} and {name:source} whose name is in Vars by its value; a var not in Vars stays as written and
// is named in Unknown. {{ and }} are a literal brace. A brace that does not open a var (no name, a space) is text.
// A name is a letter or _ then letters, digits or _; a source is any text up to the closing brace without a brace.
func Fill(in FillIn) FillOut {
	var b strings.Builder
	var unknown []string
	s := in.Text
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '{' && i+1 < len(s) && s[i+1] == '{':
			b.WriteByte('{')
			i += 2
		case c == '}' && i+1 < len(s) && s[i+1] == '}':
			b.WriteByte('}')
			i += 2
		case c == '{':
			name, n := varAt(s[i:])
			if n == 0 {
				b.WriteByte(c)
				i++
				continue
			}
			if v, ok := in.Vars[name]; ok {
				b.WriteString(v)
			} else {
				b.WriteString(s[i : i+n])
				if !slices.Contains(unknown, name) {
					unknown = append(unknown, name)
				}
			}
			i += n
		default:
			b.WriteByte(c)
			i++
		}
	}
	slices.Sort(unknown)
	return FillOut{Text: b.String(), Unknown: unknown}
}

// varAt reads a var at the start of s ("{name}" or "{name:source}"): its name and its length, 0 when s does not
// start with one.
func varAt(s string) (string, int) {
	end := strings.IndexByte(s, '}')
	if end < 2 {
		return "", 0
	}
	inner := s[1:end]
	if strings.ContainsAny(inner, "{") {
		return "", 0
	}
	name, _, _ := strings.Cut(inner, ":")
	if !isName(name) {
		return "", 0
	}
	return name, end + 1
}

func isName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		letter := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !letter && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return true
}
