// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"embed"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The tests of the domain are offline: a value in, a value out, the sibling packages' helpers faked here.

//go:embed testdata/similar/*.txt
var samples embed.FS

// sample is a real error text (bind and missing file under a mktemp directory, a git object id) kept as a file.
func sample(t *testing.T, name string) string {
	t.Helper()
	b, err := samples.ReadFile("testdata/similar/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func toolRX(s string) (*regexp.Regexp, error) {
	if _, err := regexp.Compile(s); err != nil {
		return nil, err
	}
	return regexp.Compile(`^(?:` + s + `)$`)
}

func inRX(s string) (*regexp.Regexp, error) { return regexp.Compile(`(?im)` + s) }

// checkKey is a stand-in for the kv's rule: segments not empty, none with a space, at most testSyntax.KVDepth of them.
func checkKey(k string) error {
	segs := strings.Split(strings.TrimPrefix(k, "global/"), "/")
	if len(segs) > 5 || slices.Contains(segs, "") || strings.Contains(k, " ") {
		return errors.New("not a key")
	}
	return nil
}

var testSyntax = Syntax{ToolRX: toolRX, InputRX: inRX, CheckKey: checkKey, GlobalPrefix: "global/", GlobalProject: "global", KVDepth: 5}

func fillText(text string, vars map[string]string) string {
	return strings.NewReplacer("{count}", vars["count"], "{key}", vars["key"]).Replace(text)
}

// seenHead is the rule of transcript.SeenHead without its length bound: the text up to its first ": ", the colon kept.
func seenHead(text string) string {
	if i := strings.Index(text, ": "); i >= 0 {
		return text[:i+1]
	}
	return text
}

func seenCount(line, marker string) string { return line + " (seen " + marker + ")" }

func kvs(pairs ...string) []KV {
	var out []KV
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, KV{Key: pairs[i], Value: pairs[i+1]})
	}
	return out
}

func parse(pairs ...string) ParseOut {
	return Parse(ParseIn{Prefix: "hook/on/", KVs: kvs(pairs...), Syntax: testSyntax})
}

func notesOf(t *testing.T, pairs ...string) []Note {
	t.Helper()
	p := parse(pairs...)
	if len(p.Bad) > 0 {
		t.Fatalf("bad: %v", p.Bad)
	}
	return p.Notes
}

func names(ns []Note) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.Event+"/"+n.Name)
	}
	return out
}

// ckey is the counter key of a note's counter for a session and a key text.
func ckey(counter, session, text string) string {
	return "counter/hook/" + counter + "/" + session + "/" + hash(text)
}
