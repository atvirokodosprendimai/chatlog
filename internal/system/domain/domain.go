// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure core of internal/system, the one place chatlog asks which prefix, list, word or text plays a role (docs/system.md). The
// memory holds a note system/<role> = <value> for each role a user sets; a role with no note reads its general default,
// so a fresh store works with none. Texts the tool shows are notes system/text/<name> whose {var}s Fill replaces.
// Resolve is pure: notes in, roles out; the server reads the notes and serves the answer.
// internal/system/system_words.md says each branch in words.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Root is the fixed prefix of every role and text note; TextRoot the prefix of the texts under it. None is the explicit
// "none" of an optional role: a stored kv value is never empty.
const (
	Root     = "system/"
	TextRoot = Root + "text/"
	None     = "-"
)

// Kind is how a role's value is read.
type Kind int

const (
	KindPrefix   Kind = iota // one key prefix ending in "/"
	KindPrefixes             // prefixes split by spaces
	KindWord                 // one word
	KindWords                // words split by spaces
	KindDuration             // a Go duration or Nd
	KindPattern              // a Go regular expression
)

var kindNames = []string{"prefix", "prefixes", "word", "words", "duration", "pattern"}

func (k Kind) String() string { return kindNames[k] }

// Role is one row of the role table: its name, how its value is read, its general default, whether "-" (none) is a
// value it takes, and one line on what reads it.
type Role struct {
	Name     string
	Kind     Kind
	Default  string
	Optional bool
	Reads    string
}

// Var is a var a text accepts: {Name} or {Name:Source} in the text, filled from the value the caller has.
type Var struct {
	Name   string
	Source string
}

// Text is one row of the text table: the name of its note (system/text/<Name>), the vars the code fills, and the
// general default shown when no note holds it.
type Text struct {
	Name    string
	Accepts []Var
	Default string
}

// RoleTable is every role, in the order docs/system.md lists them. Each part of chatlog adds its rows in its own file
// (roles_*.go), so parallel work does not touch one list.
func RoleTable() []Role {
	return slices.Concat(append([][]Role{coreRoles}, partRoles...)...)
}

// TextTable is every text, from the same per-part files.
func TextTable() []Text {
	return slices.Concat(partTexts...)
}

// Note is a stored note under Root, global scope: its key as stored (system/hooks), head and body.
type Note struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Body  string `json:"body,omitempty"`
}

// Resolved is one role's answer: the value it reads and where it came from (note, default, or default with why).
type Resolved struct {
	Value  string `json:"value"`
	Source string `json:"source"`
}

// Roles is the resolved registry: every role of the table, every text with a note.
type Roles struct {
	Values map[string]Resolved `json:"roles"`
	Texts  map[string]string   `json:"texts,omitempty"`
}

// ResolveIn holds the notes under Root of the global scope (other keys are ignored).
type ResolveIn struct {
	Notes []Note
}

// ResolveOut is the registry and a line per note it could not use.
type ResolveOut struct {
	Roles    Roles
	Warnings []string
}

// Source words of a Resolved.
const (
	FromNote    = "note"
	FromDefault = "default"
)

// Resolve reads the notes into the registry: a role note that parses for its kind is the role's value, any other
// role reads its default; two single-prefix roles never share a prefix (the later role of the table falls back to its
// default, or to none when its default is the same prefix). A text note system/text/<name> gives the text: its body,
// else its value.
func Resolve(in ResolveIn) ResolveOut {
	out := ResolveOut{Roles: Roles{Values: map[string]Resolved{}, Texts: map[string]string{}}}
	byKey := map[string]Note{}
	for _, n := range in.Notes {
		if _, dup := byKey[n.Key]; dup {
			out.Warnings = append(out.Warnings, n.Key+": given twice; the last is read")
		}
		byKey[n.Key] = n
	}
	for _, r := range RoleTable() {
		res := Resolved{Value: r.Default, Source: FromDefault}
		if n, ok := byKey[Root+r.Name]; ok {
			if err := Check(r, n.Value); err != nil {
				out.Warnings = append(out.Warnings, Root+r.Name+": "+err.Error()+": the default "+r.Default+" is read")
				res.Source = FromDefault + " (invalid note: " + err.Error() + ")"
			} else {
				res = Resolved{Value: n.Value, Source: FromNote}
			}
		}
		out.Roles.Values[r.Name] = res
	}
	out.Warnings = append(out.Warnings, unshare(out.Roles.Values)...)
	for _, n := range in.Notes {
		rest, ok := strings.CutPrefix(n.Key, Root)
		if !ok || strings.HasPrefix(n.Key, TextRoot) {
			continue
		}
		if _, known := roleByName(rest); !known {
			out.Warnings = append(out.Warnings, n.Key+": no such role (docs/system.md lists them)")
		}
	}
	out.Roles.Texts = texts(in.Notes)
	return out
}

// unshare keeps one single-prefix role per prefix. First the prefix a required (not optional) role reads with no note
// of its own is held for it, so a note never leaves such a role with none. Then, walking the table in order, a role
// whose prefix another holds reads its default instead (none when that is the same prefix, or taken too), and a
// warning names both.
func unshare(vals map[string]Resolved) []string {
	var warns []string
	held := map[string]string{}
	for _, r := range RoleTable() {
		if v := vals[r.Name]; r.Kind == KindPrefix && !r.Optional && v.Source != FromNote && v.Value != None {
			held[v.Value] = r.Name
		}
	}
	for _, r := range RoleTable() {
		v := vals[r.Name]
		if r.Kind != KindPrefix || v.Value == None {
			continue
		}
		owner, taken := held[v.Value]
		if !taken {
			held[v.Value] = r.Name
			continue
		}
		if owner == r.Name {
			continue
		}
		fallback := r.Default
		if o, t := held[fallback]; t && o != r.Name || fallback == v.Value || !r.Optional && fallback == None {
			fallback = None
		}
		warns = append(warns, fmt.Sprintf("%s%s = %s: %s holds that prefix; %s reads %s", Root, r.Name, v.Value, owner, r.Name, fallback))
		vals[r.Name] = Resolved{Value: fallback, Source: FromDefault + " (prefix held by " + owner + ")"}
		if fallback != None {
			held[fallback] = r.Name
		}
	}
	return warns
}

// texts gives each text name its text: the note system/text/<name>'s body when it has one, else its value. A key with
// one more segment under a text is not a text.
func texts(notes []Note) map[string]string {
	out := map[string]string{}
	for _, n := range notes {
		name, ok := strings.CutPrefix(n.Key, TextRoot)
		if !ok || name == "" || strings.Contains(name, "/") {
			continue
		}
		switch {
		case n.Body != "":
			out[name] = n.Body
		case n.Value != "":
			out[name] = n.Value
		}
	}
	return out
}

func roleByName(name string) (Role, bool) {
	for _, r := range RoleTable() {
		if r.Name == name {
			return r, true
		}
	}
	return Role{}, false
}

func textByName(name string) (Text, bool) {
	for _, t := range TextTable() {
		if t.Name == name {
			return t, true
		}
	}
	return Text{}, false
}

// RoleNamed is the table row of a role.
func RoleNamed(name string) (Role, bool) { return roleByName(name) }

// TextNamed is the table row of a text.
func TextNamed(name string) (Text, bool) { return textByName(name) }

var errEmpty = errors.New("an empty value")

// Check says whether value is a value of role r: its kind parses, and "-" only where the role is optional or a list.
func Check(r Role, value string) error {
	if value == "" {
		return errEmpty
	}
	if value == None {
		if r.Optional || r.Kind == KindPrefixes || r.Kind == KindWords || r.Kind == KindPattern {
			return nil
		}
		return fmt.Errorf("%s takes no %q (none): it always holds a %s", r.Name, None, r.Kind)
	}
	switch r.Kind {
	case KindPrefix:
		return checkPrefix(value)
	case KindPrefixes:
		for _, p := range strings.Fields(value) {
			if err := checkPrefix(p); err != nil {
				return err
			}
		}
	case KindWord:
		if strings.ContainsFunc(value, isSpace) {
			return fmt.Errorf("%q is not one word", value)
		}
	case KindWords:
		// any space-split words
	case KindDuration:
		if _, err := parseDuration(value); err != nil {
			return err
		}
	case KindPattern:
		if _, err := regexp.Compile(value); err != nil {
			return fmt.Errorf("%q is not a regular expression: %v", value, err)
		}
	}
	return nil
}

func isSpace(r rune) bool { return unicode.IsSpace(r) }

func checkPrefix(p string) error {
	switch {
	case !strings.HasSuffix(p, "/"):
		return fmt.Errorf("prefix %q does not end in /", p)
	case strings.HasPrefix(p, "/") || strings.Contains(p, "//"):
		return fmt.Errorf("prefix %q has an empty segment", p)
	case strings.ContainsFunc(p, isSpace):
		return fmt.Errorf("prefix %q holds a space", p)
	case p == Root || strings.HasPrefix(p, Root):
		return fmt.Errorf("prefix %q is under %s, the registry itself", p, Root)
	}
	return nil
}

// parseDuration reads a Go duration or N days ("2d", at most maxDays so the product cannot wrap); it must be over zero.
func parseDuration(v string) (time.Duration, error) {
	var d time.Duration
	if n, ok := strings.CutSuffix(v, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil {
			return 0, fmt.Errorf("%q is not a duration (12h, 2d)", v)
		}
		if days > maxDays {
			return 0, fmt.Errorf("%q is over %d days", v, maxDays)
		}
		d = time.Duration(days) * 24 * time.Hour
	} else {
		var err error
		if d, err = time.ParseDuration(v); err != nil {
			return 0, fmt.Errorf("%q is not a duration (12h, 2d)", v)
		}
	}
	if d <= 0 {
		return 0, fmt.Errorf("%q is not over zero", v)
	}
	return d, nil
}

// maxDays bounds a duration given in days: 100 years, far under the 292 a time.Duration holds.
const maxDays = 36500

// Defaults is the registry of a store with no note: every role at its general default, no text note.
func Defaults() Roles { return Resolve(ResolveIn{}).Roles }

// Value is a role's value as stored ("-" for none); a name not in the table reads "".
func (r Roles) Value(name string) string {
	if v, ok := r.Values[name]; ok {
		return v.Value
	}
	if row, ok := roleByName(name); ok { // a zero Roles (no Resolve) reads the defaults
		return row.Default
	}
	return ""
}

// Prefix is a prefix or word role's value, "" when it holds none.
func (r Roles) Prefix(name string) string {
	if v := r.Value(name); v != None {
		return v
	}
	return ""
}

// Word is the same reading for a word role.
func (r Roles) Word(name string) string { return r.Prefix(name) }

// List is a list role's members, nil when it holds none.
func (r Roles) List(name string) []string {
	v := r.Value(name)
	if v == None || v == "" {
		return nil
	}
	return strings.Fields(v)
}

// Duration is a duration role's value; 0 when it does not parse (never, after Resolve).
func (r Roles) Duration(name string) time.Duration {
	d, err := parseDuration(r.Value(name))
	if err != nil {
		return 0
	}
	return d
}

// Pattern is a pattern role's compiled value, nil when it holds none.
func (r Roles) Pattern(name string) *regexp.Regexp {
	v := r.Value(name)
	if v == None || v == "" {
		return nil
	}
	re, err := regexp.Compile(v)
	if err != nil {
		return nil
	}
	return re
}

// HasPrefix says whether key is under any prefix of a list role.
func (r Roles) HasPrefix(name, key string) bool {
	return slices.ContainsFunc(r.List(name), func(p string) bool { return strings.HasPrefix(key, p) })
}

// Text is a text with its vars filled: the note's text when one holds it, else the table's default.
func (r Roles) Text(name string, vars map[string]string) string {
	t, ok := r.Texts[name]
	if !ok {
		row, _ := textByName(name)
		t = row.Default
	}
	return Fill(FillIn{Text: t, Vars: vars}).Text
}
