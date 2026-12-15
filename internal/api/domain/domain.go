// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/api: the decisions and the shaping the socket makes over plain values, which
// answer shape a kv_read request gets, whether its parameters agree, which counters a write moves, which unknown fields
// a write carries, how a text is cut into a page, which projects a read also read and the lines that tell a write's
// nearest notes. It reads no store, clock, socket or file; the shell (internal/api) maps its types into the In values
// and the Out values back, and wraps a Refusal into store.ErrRefused.
//
// Intent: keep what the socket decides apart from the socket. Invariants: every exported func takes one In by value and
// returns one Out (and an error where it can fail); a refusal is a text without the refused prefix, the shell adds it.
// Promise: the same In gives the same Out.
package domain

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The answers a kv_read gives, by its request (Shape).
const (
	ShapeWalk  = "walk"
	ShapePage  = "page"
	ShapeSums  = "sums"
	ShapePlain = "plain"
)

// ShapeIn is the three fields of a kv_read request that pick its answer.
type ShapeIn struct {
	Follow, Limit int
	Sums          bool
}

// ShapeOut names the answer.
type ShapeOut struct{ Shape string }

// Shape names the answer a request gets: a walk when Follow is 2 or more, else a page when Limit is not 0 (a negative
// one is refused by the read), else {keys, sums} when Sums, else the plain array.
func Shape(in ShapeIn) ShapeOut {
	switch {
	case in.Follow >= 2:
		return ShapeOut{ShapeWalk}
	case in.Limit != 0:
		return ShapeOut{ShapePage}
	case in.Sums:
		return ShapeOut{ShapeSums}
	}
	return ShapeOut{ShapePlain}
}

// ReadsWithIn is the shape a client method reads and the request's own fields.
type ReadsWithIn struct {
	Want  string
	Shape ShapeIn
}

// RefusalOut is the text of a refusal, "" when there is none.
type RefusalOut struct{ Refusal string }

// ReadsWith refuses a request whose answer is not the shape a client method reads, naming the method that reads it.
func ReadsWith(in ReadsWithIn) RefusalOut {
	switch got := Shape(in.Shape).Shape; {
	case got == in.Want:
		return RefusalOut{}
	case got == ShapeWalk:
		return RefusalOut{fmt.Sprintf("follow %d answers {keys, reached}: read it with KVReadWalk", in.Shape.Follow)}
	case got == ShapePage:
		return RefusalOut{fmt.Sprintf("limit %d answers {keys, truncated, total}: read it with KVReadPage", in.Shape.Limit)}
	case got == ShapeSums:
		return RefusalOut{"sums answers {keys, sums}: read it with KVReadSums"}
	}
	return RefusalOut{"no limit answers the plain array: read it with KVRead"}
}

// FollowIn is a follow depth as a caller sent it (a float: the MCP server's numbers arrive so), the deepest one the
// store walks and the depth a recall is told to use.
type FollowIn struct {
	Follow           float64
	Max, Recommended int
}

// CheckFollow refuses a follow that is not a whole depth 0..Max, naming the range and the recommended depth.
func CheckFollow(in FollowIn) RefusalOut {
	if in.Follow < 0 || in.Follow > float64(in.Max) || in.Follow != float64(int(in.Follow)) {
		return RefusalOut{fmt.Sprintf("follow is a depth 0..%d (%d recommended), got %v: 0 no edges, 1 each key's edges, 2 or more also walks the links that far and returns each key met with its head",
			in.Max, in.Recommended, in.Follow)}
	}
	return RefusalOut{}
}

// CheckReadIn is the parameters of a kv_read request that must agree, and the numbers its texts name.
type CheckReadIn struct {
	Follow, Limit, Stale int
	Context              string
	Rerank               bool
	LinkedTo             string
	LinkedToProject      string
	MaxFollow            int // the deepest follow
	RecommendedFollow    int
	RankLimit            int // the default number of ranked keys
}

// CheckRead refuses a request whose parameters do not agree: a follow out of range, a rerank or context without the
// other, a negative limit, a linked_to_project without linked_to, a stale that is not 0 or 1; the first one in that order.
func CheckRead(in CheckReadIn) RefusalOut {
	if r := CheckFollow(FollowIn{Follow: float64(in.Follow), Max: in.MaxFollow, Recommended: in.RecommendedFollow}); r.Refusal != "" {
		return r
	}
	switch {
	case in.Context == "" && in.Rerank:
		return RefusalOut{"rerank orders keys by a context: give context too (limit alone needs none: it caps the plain answer)"}
	case in.Context != "" && in.Follow < 2:
		return RefusalOut{fmt.Sprintf("context ranks the keys a walk reached: give follow 2 or more (%d recommended)", in.RecommendedFollow)}
	case in.Limit < 0:
		return RefusalOut{fmt.Sprintf("limit is 1 or more (with context: default %d ranked keys; without: leave it out to read every key)", in.RankLimit)}
	case in.LinkedToProject != "" && in.LinkedTo == "":
		return RefusalOut{"linked_to_project names the project of linked_to: give linked_to too"}
	}
	if in.Stale != 0 && in.Stale != 1 {
		return RefusalOut{"stale is 0 or 1"}
	}
	return RefusalOut{}
}

// DeltasIn is a write's inc and dec and the largest N one takes.
type DeltasIn struct {
	Inc, Dec map[string]json.Number
	Max      int64
}

// DeltasOut is one map of signed deltas (nil when both inputs are empty), or the refusal.
type DeltasOut struct {
	Deltas  map[string]int64
	Refusal string
}

// Deltas turns a write's inc and dec into one map of signed deltas: each N is a whole number 1..Max in plain digits
// ("+5" or "007" would fail later in the client's json.Marshal), dec negated; a key in both is refused.
func Deltas(in DeltasIn) DeltasOut {
	if len(in.Inc)+len(in.Dec) == 0 {
		return DeltasOut{}
	}
	out := make(map[string]int64, len(in.Inc)+len(in.Dec))
	for _, side := range []struct {
		name string
		m    map[string]json.Number
		sign int64
	}{{"inc", in.Inc, 1}, {"dec", in.Dec, -1}} {
		keys := make([]string, 0, len(side.m))
		for k := range side.m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			n, err := strconv.ParseInt(string(side.m[k]), 10, 64)
			if err != nil || n < 1 || n > in.Max || strconv.FormatInt(n, 10) != string(side.m[k]) {
				return DeltasOut{Refusal: fmt.Sprintf("%s.%s: N is a whole number from 1 to %d, got %q", side.name, k, in.Max, side.m[k])}
			}
			if _, both := out[k]; both {
				return DeltasOut{Refusal: fmt.Sprintf("key %q is in both inc and dec: nothing written", k)}
			}
			out[k] = side.sign * n
		}
	}
	return DeltasOut{Deltas: out}
}

// GuardIn is the name of an unknown field of a write.
type GuardIn struct{ Field string }

// GuardOut says the field could be a condition.
type GuardOut struct{ Guard bool }

// LooksLikeGuard says whether an unknown field of /kv/write could be a condition in another spelling (if-absent,
// IfValue, absent).
func LooksLikeGuard(in GuardIn) GuardOut {
	n := strings.ToLower(strings.NewReplacer("-", "", "_", "", " ", "").Replace(in.Field))
	return GuardOut{strings.HasPrefix(n, "if") || strings.Contains(n, "absent")}
}

// UnknownIn is a JSON body and the field names its struct knows (as tagged; case is not told apart, as encoding/json reads them).
type UnknownIn struct {
	Body  []byte
	Known []string
}

// UnknownOut is the top-level fields of the body the struct has no name for, sorted.
type UnknownOut struct{ Fields []string }

// UnknownFields names the top-level JSON fields of the body that no known name matches; a body that is not an object names none.
func UnknownFields(in UnknownIn) UnknownOut {
	var raw map[string]json.RawMessage
	if json.Unmarshal(in.Body, &raw) != nil {
		return UnknownOut{}
	}
	known := map[string]bool{}
	for _, k := range in.Known {
		known[strings.ToLower(k)] = true
	}
	var out []string
	for f := range raw {
		if !known[strings.ToLower(f)] {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return UnknownOut{out}
}

// OwnIn is the value of the own-project header and the longest project name.
type OwnIn struct {
	Own string
	Max int
}

// OwnOut says the value could be a project name.
type OwnOut struct{ Shaped bool }

// OwnShaped reports whether a header value could be a project name: at most Max bytes, valid UTF-8, and no control or
// format character (a zero-width space or a direction override makes a word that prints as another).
func OwnShaped(in OwnIn) OwnOut {
	return OwnOut{len(in.Own) <= in.Max && utf8.ValidString(in.Own) &&
		!strings.ContainsFunc(in.Own, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })}
}

// PageLenIn is the length a get asked for as text, and the largest page.
type PageLenIn struct {
	Asked   string
	Default int
}

// PageLenOut is the length to serve.
type PageLenOut struct{ N int }

// PageLen is the length a get asked for, bounded by Default: a caller reading a byte range from its notes asks for
// less, never for more; a missing, zero, negative or non-numeric one gets Default.
func PageLen(in PageLenIn) PageLenOut {
	if n, err := strconv.Atoi(in.Asked); err == nil && n > 0 && n < in.Default {
		return PageLenOut{n}
	}
	return PageLenOut{in.Default}
}

// PaginateIn is a whole text and the range wanted: N bytes from Offset.
type PaginateIn struct {
	Text      string
	Offset, N int
}

// PaginateOut is the part cut out, the whole text's size, the offset it starts at and where the next part starts (0 at the end).
type PaginateOut struct {
	Text                           string
	TotalBytes, Offset, NextOffset int
}

// Paginate cuts the range Offset..Offset+N out of the text, widened to rune boundaries: an offset from a note can fall
// inside a rune.
func Paginate(in PaginateIn) PaginateOut {
	text, offset := in.Text, in.Offset
	end := min(offset+in.N, len(text))
	for offset < len(text) && text[offset]&0xC0 == 0x80 {
		offset++
	}
	out := PaginateOut{TotalBytes: len(text), Offset: offset}
	if offset >= len(text) {
		return out
	}
	for end < len(text) && text[end]&0xC0 == 0x80 {
		end++
	}
	out.Text = text[offset:end]
	if end < len(text) {
		out.NextOffset = end
	}
	return out
}

// CutAtIn is items and a limit.
type CutAtIn[T any] struct {
	Xs    []T
	Limit int
}

// CutAtOut is the items kept and whether the cut dropped some.
type CutAtOut[T any] struct {
	Xs  []T
	Cut bool
}

// CutAt keeps the first Limit items when there are more and says it cut; a limit of 0 or less, or one the items fit in,
// keeps them all.
func CutAt[T any](in CutAtIn[T]) CutAtOut[T] {
	if in.Limit > 0 && len(in.Xs) > in.Limit {
		return CutAtOut[T]{in.Xs[:in.Limit], true}
	}
	return CutAtOut[T]{in.Xs, false}
}

// ReadsUsesIn is whether a read asked for uses, its linked_to, the keys and prefixes it names and the global prefix.
type ReadsUsesIn struct {
	Uses         bool
	LinkedTo     string
	Names        []string
	GlobalPrefix string
}

// ReadsUsesOut says the read names anything a uses project can hold.
type ReadsUsesOut struct{ Reads bool }

// ReadsUses says whether a read asked for uses and names anything a uses project can hold: a key or prefix not under
// the global prefix, or linked_to.
func ReadsUses(in ReadsUsesIn) ReadsUsesOut {
	if !in.Uses {
		return ReadsUsesOut{}
	}
	if in.LinkedTo != "" {
		return ReadsUsesOut{true}
	}
	for _, k := range in.Names {
		if !strings.HasPrefix(k, in.GlobalPrefix) {
			return ReadsUsesOut{true}
		}
	}
	return ReadsUsesOut{}
}

// ParseUsesIn is the name of a uses header and its value.
type ParseUsesIn struct{ Name, Value string }

// ParseUsesOut is the labels the header holds (nil when it is absent).
type ParseUsesOut struct{ List []string }

// ParseUses reads a JSON array header of an answer; absent is none, anything but an array of strings is an error naming the header.
func ParseUses(in ParseUsesIn) (ParseUsesOut, error) {
	if in.Value == "" {
		return ParseUsesOut{}, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(in.Value), &out); err != nil {
		return ParseUsesOut{}, fmt.Errorf("the %s header %q: %w", in.Name, in.Value, err)
	}
	return ParseUsesOut{out}, nil
}

// StatedIn is the by of each added link of a request.
type StatedIn struct{ Bys []string }

// StatedOut is how many say who stated them.
type StatedOut struct{ N int }

// Stated counts the added links of a request that say who stated them (a delete's by is not kept: it ends the edge).
func Stated(in StatedIn) StatedOut {
	n := 0
	for _, by := range in.Bys {
		if by != "" {
			n++
		}
	}
	return StatedOut{n}
}

// NearSelectIn is the watched keys a write changed and how many of them are looked up.
type NearSelectIn struct {
	Keys []string
	Max  int
}

// NearSelectOut is the keys looked up, sorted, and the ones past the cap.
type NearSelectOut struct{ Keys, Skipped []string }

// NearSelect sorts the keys and cuts them at Max: the rest are named in a line, never dropped in silence.
func NearSelect(in NearSelectIn) NearSelectOut {
	keys := slices.Clone(in.Keys)
	slices.Sort(keys)
	if len(keys) > in.Max {
		return NearSelectOut{keys[:in.Max], keys[in.Max:]}
	}
	return NearSelectOut{Keys: keys}
}

// NearTailIn is whether the nearest notes came by words (with why the meaning was not asked), the keys not looked up and the cap.
type NearTailIn struct {
	ByWords bool
	Why     []string
	Skipped []string
	Max     int
}

// NearTailOut is the lines that come after the line of each key.
type NearTailOut struct{ Lines []string }

// NearTail is the lines that say how the nearest notes were found, when by words, and which keys were not looked up.
func NearTail(in NearTailIn) NearTailOut {
	var lines []string
	if in.ByWords {
		lines = append(lines, "near: by words, "+strings.Join(in.Why, "; "))
	}
	if len(in.Skipped) > 0 {
		lines = append(lines, fmt.Sprintf("near: not looked up (at most %d keys a write): %s", in.Max, strings.Join(in.Skipped, " ")))
	}
	return NearTailOut{lines}
}
