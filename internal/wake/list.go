// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/redact"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/wake/domain"
)

// The wake list (docs/wake.md) has two layers, under the wake role (<wake> below). The global notes' list comes first:
// global/<wake>file/<n> a path, global/<wake>prefix/<n> a kv prefix, global/<wake>step/<n> a free line,
// global/<wake>follow/<n> a prefix and a depth (follow.go): the thinking every project shares. Then the project's own
// <wake><kind>/<n> keys, the same kinds: that project's specifics. Keys sort as text, so numbers are zero-padded.
const (
	KindFile   = "file"
	KindPrefix = "prefix"
	KindStep   = "step"
	// FileMax is the most of one listed file that is read; a longer one is cut at a line end and says so.
	FileMax = 2 << 20
	// TotalMax is the most of all the listed files together: the notes can be written by an agent, so the load has a bound.
	TotalMax = 8 << 20
	// PageMax is the most bytes of one page of a dump: a page is read by a session in one call.
	PageMax = 24000
)

// secretDirs are path segments a listed file may not sit under, whatever the home says.
var secretDirs = map[string]bool{".ssh": true, ".gnupg": true, ".aws": true, ".kube": true, ".docker": true}

var pageName = regexp.MustCompile(`^page-\d+\.txt(\.tmp)?$`)

// List is one layer of the wake list as the notes hold it, each kind in key order.
type List struct {
	Files, Prefixes, Steps, Follows []string
}

// Empty says there is no list: `chatlog wake` then prints the digest, as it did before the list existed.
func (l List) Empty() bool { return len(l.Files)+len(l.Prefixes)+len(l.Steps)+len(l.Follows) == 0 }

// OffValue is the value of a project's own <wake><kind>/<n> key that turns the global entry of the same name off for that
// project, instead of adding an entry.
const OffValue = "off"

// ListPrefixFor is where the global layer of the list lives: global/ and the wake role. ProjectListPrefixFor is where a
// project's own layer lives, in that project's notes: the wake role.
func ListPrefixFor(roles system.Roles) string { return store.GlobalPrefix + roles.Prefix("wake") }

// ProjectListPrefixFor: see ListPrefixFor.
func ProjectListPrefixFor(roles system.Roles) string { return roles.Prefix("wake") }

// ListPrefix and ProjectListPrefix are the two layers' prefixes under the default roles.
var (
	ListPrefix        = ListPrefixFor(system.Roles{})
	ProjectListPrefix = ProjectListPrefixFor(system.Roles{})
)

// Off is a global entry a project turns off: its name under <wake> (kind/n) and the global value skipped, "" when the
// global list has no entry of that name (the off then turns nothing off, and the dump says so).
type Off struct{ Name, Value string }

// Layered is the wake list in its two layers, global first. Name is the project whose own keys make the Project layer,
// "" when only the global layer was read. Off lists the global entries the project turns off, in name order; Ignored
// the project's own <wake> keys that are no list kind (a typo such as <wake>files/01), so the dump can say them.
type Layered struct {
	Global, Project List
	Name            string
	Off             []Off
	Ignored         []string
}

// Empty says neither layer has an entry.
func (l Layered) Empty() bool { return l.Global.Empty() && l.Project.Empty() }

// ReadListIn is what ReadList reads: the store, the project whose own layer follows the global one ("" or the global
// project: the global layer only), and the roles (zero: the defaults) whose wake role places the list.
type ReadListIn struct {
	Store   *store.Store
	Project string
	Roles   system.Roles
}

// listEntry is one key of a layer: its name under <wake> (kind/n), its kind and its value.
type listEntry struct{ name, kind, value string }

// isKind says k is a kind of list entry.
func isKind(k string) bool {
	switch k {
	case KindFile, KindPrefix, KindStep, KindFollow:
		return true
	}
	return false
}

// entryName is a list key's name under the wake prefix (kind/n), whichever layer holds it.
func entryName(key, wake string) string {
	return strings.TrimPrefix(strings.TrimPrefix(key, store.GlobalPrefix), wake)
}

// layerEntries reads the entries of one layer: each key's name under the wake prefix, its kind and its trimmed value; an
// empty value is no entry, and a key of another kind (<wake>core, say) is none either: its name is in ignored. ownOnly
// keeps only the keys the project itself holds (a project's read also returns the global notes).
func layerEntries(kvs []store.KV, ownOnly bool, wake string) (out []listEntry, ignored []string) {
	for _, e := range kvs {
		if ownOnly && e.Project == store.GlobalProject {
			continue
		}
		name := entryName(e.Key, wake)
		kind, _, _ := strings.Cut(name, "/")
		v := strings.TrimSpace(e.Value)
		switch {
		case v == "":
			continue
		case !isKind(kind):
			ignored = append(ignored, name)
			continue
		}
		out = append(out, listEntry{name, kind, v})
	}
	return out, ignored
}

// add puts an entry's value under its kind.
func (l *List) add(e listEntry) {
	switch e.kind {
	case KindFile:
		l.Files = append(l.Files, e.value)
	case KindPrefix:
		l.Prefixes = append(l.Prefixes, e.value)
	case KindStep:
		l.Steps = append(l.Steps, e.value)
	case KindFollow:
		l.Follows = append(l.Follows, e.value)
	}
}

// ReadList reads the wake list: the global notes' entries, then the project's own <wake> keys of the same kinds. A project
// key with the name of a global one is an entry of its own (both are kept, the global first), unless its value is OffValue:
// then the global entry is skipped for this project and listed in Off, and the off key itself is no entry.
func ReadList(ctx context.Context, in ReadListIn) (Layered, error) {
	kvs, err := in.Store.KVRead(ctx, store.GlobalProject, nil, []string{ListPrefixFor(in.Roles)}, time.Time{})
	if err != nil {
		return Layered{}, err
	}
	lin := LayerIn{Global: kvs, Roles: in.Roles}
	if in.Project != "" && in.Project != store.GlobalProject {
		lin.Project = in.Project
		if lin.Own, err = in.Store.KVRead(ctx, in.Project, nil, []string{ProjectListPrefixFor(in.Roles)}, time.Time{}); err != nil {
			return Layered{}, err
		}
	}
	return Layer(lin), nil
}

// LayerIn is what Layer reads: the global notes under ListPrefixFor, and the project's read of ProjectListPrefixFor (it
// may hold global notes too: only the project's own count) with the project's name ("": the global layer only), and the
// roles (zero: the defaults) they were read under.
type LayerIn struct {
	Global, Own []store.KV
	Project     string
	Roles       system.Roles
}

// Layer is ReadList's pure step: the two layers from the notes read, with ReadList's rules (off, ignored).
func Layer(in LayerIn) Layered {
	wake := in.Roles.Prefix("wake")
	global, _ := layerEntries(in.Global, false, wake) // the global notes' other <wake> keys (<wake>core) sit beside the list by design
	var out Layered
	off := map[string]bool{}
	if in.Project != "" && in.Project != store.GlobalProject {
		out.Name = in.Project
		entries, ignored := layerEntries(in.Own, true, wake)
		out.Ignored = ignored
		for _, e := range entries {
			if e.value == OffValue {
				off[e.name] = true
				continue
			}
			out.Project.add(e)
		}
	}
	for _, e := range global {
		if off[e.name] {
			out.Off = append(out.Off, Off{e.name, e.value})
			delete(off, e.name)
			continue
		}
		out.Global.add(e)
	}
	for name := range off { // an off with no global entry of its name: said, so a misspelt name is seen
		out.Off = append(out.Off, Off{Name: name})
	}
	slices.SortFunc(out.Off, func(a, b Off) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// FollowPrefixes are the prefixes of both layers' follow lines that parse, global first: what this project's wake walks
// from, and the scope nodes it follows (scope.go). A line that does not parse is left out.
func (l Layered) FollowPrefixes() []string {
	var out []string
	for _, f := range append(slices.Clone(l.Global.Follows), l.Project.Follows...) {
		if p, _, err := ParseFollow(f); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// Expand makes a listed path: a leading ~ and the whole variables $HOME, ${HOME} are home, $PWD, ${PWD} the working
// directory. Nothing else is expanded (a note must not read the environment): another $NAME stays as written and so is
// MISSING; with no home a ~ and $HOME stay too.
func Expand(p, home, pwd string) string {
	return domain.Expand(domain.ExpandIn{Path: p, Home: home, Pwd: pwd}).Path
}

// File is one listed file as read. A Shared one is a file the global layer listed too: read once, there, and only named
// in the project layer.
type File struct {
	Path    string
	Lines   int
	Missing bool
	NotFile bool
	Cut     bool
	Over    bool   // the files before it already took TotalMax
	Refused string // why a file that is there is not read: outside the home and the project, or a secret by name
	Err     string // a read that failed
	Shared  bool
	Content string
}

// skipped says the file is not part of what was loaded.
func (f File) skipped() bool {
	return f.Missing || f.NotFile || f.Over || f.Refused != "" || f.Err != ""
}

// Prefix is one listed prefix as read: its notes, full. A filtered one (a list entry with fresh= or linked=) holds the
// notes the filter kept, of Total under the prefix. A heads one (a list entry with heads) holds each note's head without
// its body (HasBody still says it has one). A refused one is an entry whose filter does not parse (Refused why): nothing
// of it is read, and the LOADED line names it among the skipped. ScopeSkipped counts the global scope notes the scope
// filter left out (scope.go), Scopes the scope nodes they were linked to, sorted.
type Prefix struct {
	Prefix       string
	Notes        []store.KV
	Total        int
	Filtered     bool
	Heads        bool
	Refused      string
	ScopeSkipped int
	Scopes       []string
}

// older is what a dump and an outline say of the keys a filter left, "" when it left none.
func (p Prefix) older() string {
	if n := p.Total - len(p.Notes) - p.ScopeSkipped; p.Filtered && n > 0 {
		return fmt.Sprintf("; %d older keys not loaded (kv_search or a scout for them)", n)
	}
	return ""
}

// headsOnly is what a dump and an outline say of a heads prefix, "" for one read with its bodies.
func (p Prefix) headsOnly() string {
	if p.Heads {
		return ", heads only: kv_read a key with full 1 for its body before you use it"
	}
	return ""
}

// Report is everything a wake lists, read. A report of the two-layer list is the global layer's, with the project's
// layer in Project (Name its project, Off the global entries it turns off); a report with Project nil is one layer, as
// a report was before the layers, and prints as it did. roles are the roles it was built with (Build's).
type Report struct {
	Files    []File
	Prefixes []Prefix
	Follows  []Follow // the follow lines that load something or are refused; one walked 0 hops is left out
	Steps    []string
	Project  *Report
	Name     string
	Off      []Off
	Ignored  []string
	Session  string // the session segment whose done keys the answer names; "" the legacy per-project keys
	roles    system.Roles
}

// BuildIn is what Build reads: the project, the list, the home and working directory a listed path is under, the time a
// prefix filter's age is measured from, the depth that replaces every follow line's for this run (--follow), and the
// roles (zero: the defaults) that name the list's prefix, the scope filter's node and edge, and the situations' keys.
// Layered, when set, is read instead of List: both layers, global first.
type BuildIn struct {
	Project   string
	List      List
	Layered   *Layered
	Home, Pwd string
	Now       time.Time
	Follow    FollowOverride
	Roles     system.Roles
}

// layerBuilder reads the layers of one wake: the files seen (each with the number of the layer that listed it first)
// and the bytes used are counted across the layers, so a file both layers list is read once (in the global layer, the
// project's naming it as shared) and TotalMax bounds the two together. n is the layer being read, from 1. follows are
// the follow lines' prefixes of the whole list, the scope filter's (scope.go).
type layerBuilder struct {
	st      *store.Store
	in      BuildIn
	roots   []string
	seen    map[string]int
	used    int
	n       int
	follows []string
}

// Build reads the list: each file whole (a file at most FileMax, all of them at most TotalMax; a file listed twice, by
// whatever name, once), each prefix with full 1 for the project (a heads entry without, so no body is read), through its
// filter when it has one. A file is read only when it is under the home or the working directory and not a secret by
// name. A file that is not there is a line in the report, never an error; a prefix entry whose filter does not parse is.
// With in.Layered the global layer is read first, then the project's, into Report.Project.
func Build(ctx context.Context, st *store.Store, in BuildIn) (Report, error) {
	b := &layerBuilder{st: st, in: in, roots: realRoots(in.Home, in.Pwd), seen: map[string]int{}, n: 1}
	if in.Layered == nil {
		b.follows = Layered{Global: in.List}.FollowPrefixes()
		return b.layer(ctx, in.List)
	}
	b.follows = in.Layered.FollowPrefixes()
	r, err := b.layer(ctx, in.Layered.Global)
	if err != nil {
		return r, err
	}
	b.n = 2
	p, err := b.layer(ctx, in.Layered.Project)
	r.Project, r.Name, r.Off, r.Ignored = &p, in.Layered.Name, in.Layered.Off, in.Layered.Ignored
	return r, err
}

// layer reads one layer's entries into a report of its own.
func (b *layerBuilder) layer(ctx context.Context, l List) (Report, error) {
	r := Report{roles: b.in.Roles}
	in, st := b.in, b.st
	home, pwd := in.Home, in.Pwd
	for _, raw := range l.Files {
		p := filepath.Clean(Expand(raw, home, pwd))
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			if b.seen[p] == 0 {
				b.seen[p] = b.n
				r.Files = append(r.Files, File{Path: p, Missing: true})
			} else if b.seen[p] < b.n {
				r.Files = append(r.Files, File{Path: p, Shared: true})
			}
			continue
		}
		if b.seen[real] != 0 {
			if b.seen[real] < b.n {
				r.Files = append(r.Files, File{Path: p, Shared: true})
			}
			continue
		}
		b.seen[real] = b.n
		f := readFile(p, real, b.roots, TotalMax-b.used)
		b.used += len(f.Content)
		r.Files = append(r.Files, f)
	}
	for _, entry := range l.Prefixes {
		p, f, err := ParsePrefix(entry)
		if err != nil { // a line in the report, as a missing file is: the wake still finishes
			r.Prefixes = append(r.Prefixes, Prefix{Prefix: entry, Refused: err.Error()})
			continue
		}
		kvs, err := st.KVReadFull(ctx, in.Project, nil, []string{p}, time.Time{}, false, !f.Heads)
		if err != nil {
			return r, fmt.Errorf("prefix %q: %w", p, err)
		}
		got := Prefix{Prefix: p, Notes: kvs, Total: len(kvs), Filtered: f.On(), Heads: f.Heads}
		if got.Filtered {
			var out, into map[string][]store.Edge
			if len(f.Linked) > 0 {
				if out, into, err = edgesOf(ctx, st, in.Project, kvs); err != nil {
					return r, fmt.Errorf("prefix %q links: %w", p, err)
				}
			}
			got.Notes = keepFresh(kvs, out, into, f, in.Now)
		}
		if err := b.leaveOutScopes(ctx, &got); err != nil {
			return r, fmt.Errorf("prefix %q scopes: %w", p, err)
		}
		r.Prefixes = append(r.Prefixes, got)
	}
	for _, entry := range l.Follows {
		f, err := readFollow(ctx, st, in.Project, entry, in.Follow)
		if err != nil {
			return r, fmt.Errorf("follow %q: %w", entry, err)
		}
		if f.on() || f.Refused != "" {
			r.Follows = append(r.Follows, f)
		}
	}
	r.Steps = l.Steps
	return r, nil
}

func realRoots(dirs ...string) []string {
	var out []string
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if real, err := filepath.EvalSymlinks(d); err == nil {
			out = append(out, real)
		}
	}
	return out
}

// refusal says why a resolved path is not read, "" when it is.
func refusal(real string, roots []string) string {
	under := false
	for _, r := range roots {
		if rel, err := filepath.Rel(r, real); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			under = true
		}
	}
	if !under {
		return "not under the home or the working directory"
	}
	for _, seg := range strings.Split(real, string(filepath.Separator)) {
		if secretDirs[seg] {
			return "a secret by name (" + seg + ")"
		}
	}
	base := filepath.Base(real)
	if base == ".netrc" || len(redact.DotenvNames(base)) > 0 {
		return "a secret by name (" + base + ")"
	}
	return ""
}

func readFile(p, real string, roots []string, budget int) File {
	f := File{Path: p}
	if why := refusal(real, roots); why != "" {
		f.Refused = why
		return f
	}
	// opened without blocking and without following a link, and judged on the open descriptor: a FIFO swapped in after
	// the check cannot hold the load
	fh, err := os.OpenFile(real, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			f.Missing = true
		} else {
			f.Err = err.Error()
		}
		return f
	}
	defer fh.Close()
	if fi, err := fh.Stat(); err != nil || !fi.Mode().IsRegular() {
		f.NotFile = true
		return f
	}
	if budget <= 0 {
		f.Over = true
		return f
	}
	readBody(&f, fh, min(FileMax, budget))
	return f
}

// readBody reads at most limit bytes of a file into f, cut at a line end when there is more, and counts its lines.
func readBody(f *File, r io.Reader, limit int) {
	b, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		f.Err = err.Error()
		return
	}
	if len(b) > limit {
		b = b[:limit]
		if i := strings.LastIndexByte(string(b), '\n'); i >= 0 {
			b = b[:i+1]
		}
		f.Cut = true
	}
	f.Content = string(b)
	f.Lines = strings.Count(f.Content, "\n")
	if f.Content != "" && !strings.HasSuffix(f.Content, "\n") {
		f.Lines++
	}
}

// kvName is a prefix as the LOADED line names it: rule/ is rule.
func kvName(p string) string { return strings.TrimSuffix(p, "/") }

// Loaded is the line a session answers with, the counts of what the list holds: files read of listed, their lines, the
// notes under each prefix (`heads` after the count of a heads prefix: its bodies were not loaded; ` scope-skipped=N` after
// that when the scope filter left N global notes out), follow=N the keys the
// follow lines printed (only when one is on), the files cut, and the files and entries skipped by name. A two-layer report
// counts each layer: `LOADED global: <counts> | project <name>: <counts>; skipped: ...`, the project's counts `none`
// when it lists nothing of its own, and ` off=N` after them when it turns N global entries off.
func (r Report) Loaded() string {
	c, skipped := r.counts()
	if r.Project != nil {
		pc := "none"
		if !r.Project.empty() {
			var ps []string
			pc, ps = r.Project.counts()
			skipped = append(skipped, ps...)
		}
		if len(r.Off) > 0 {
			pc += fmt.Sprintf(" off=%d", len(r.Off))
		}
		if len(r.Ignored) > 0 {
			pc += fmt.Sprintf(" ignored=%d", len(r.Ignored))
		}
		c = "global: " + c + " | project " + r.projectName() + ": " + pc
	}
	s := "none"
	if len(skipped) > 0 {
		s = strings.Join(skipped, " ")
	}
	return "LOADED " + c + "; skipped: " + s
}

// empty says a layer loaded nothing: no file, prefix, follow line or step.
func (r Report) empty() bool {
	return len(r.Files)+len(r.Prefixes)+len(r.Follows)+len(r.Steps) == 0
}

// projectName is the project layer's name as the dump says it.
func (r Report) projectName() string {
	if r.Name == "" {
		return "(none)"
	}
	return r.Name
}

// counts is one layer's part of the LOADED line, without the skipped list, and the entries it skipped.
func (r Report) counts() (string, []string) {
	read, listed, lines, cut := 0, 0, 0, 0
	var skipped []string
	for _, f := range r.Files {
		if f.Shared { // counted in the global layer
			continue
		}
		listed++
		if f.skipped() {
			skipped = append(skipped, f.Path)
			continue
		}
		read++
		lines += f.Lines
		if f.Cut {
			cut++
		}
	}
	var kvs []string
	for _, p := range r.Prefixes {
		var n string
		switch {
		case p.Refused != "":
			skipped = append(skipped, p.Prefix)
			continue
		case p.Filtered:
			n = fmt.Sprintf("%s=%d/%d", kvName(p.Prefix), len(p.Notes), p.Total)
		default:
			n = fmt.Sprintf("%s=%d", kvName(p.Prefix), len(p.Notes))
		}
		if p.Heads {
			n += " heads"
		}
		if p.ScopeSkipped > 0 {
			n += fmt.Sprintf(" scope-skipped=%d", p.ScopeSkipped)
		}
		kvs = append(kvs, n)
	}
	follow, on := 0, false
	for _, f := range r.Follows {
		if f.Refused != "" {
			skipped = append(skipped, "follow "+f.Prefix)
			continue
		}
		keys, _ := f.counts()
		follow, on = follow+keys, true
	}
	if on {
		kvs = append(kvs, fmt.Sprintf("follow=%d", follow))
	}
	c := ""
	if cut > 0 {
		c = fmt.Sprintf("; cut=%d", cut)
	}
	return fmt.Sprintf("files=%d/%d lines=%d kv %s%s", read, listed, lines, strings.Join(kvs, " "), c), skipped
}

// layerHeads are the section lines of a two-layer outline and dump; the project's name the list's project prefix.
const (
	globalHead  = "== GLOBAL: the wake list every project shares\n"
	projectHead = "== PROJECT %s: this project's own %s keys\n"
	projectNone = "  none: the project has no %s keys of its own\n"
)

// offLines says each global entry the project turns off, and an off that names no global entry.
func (r Report) offLines(lead string) string {
	var b strings.Builder
	own := ProjectListPrefixFor(r.roles)
	for _, o := range r.Off {
		if o.Value == "" {
			fmt.Fprintf(&b, "%sOFF %s%s: project %s turns it off, but the global list has no entry of that name\n", lead, own, o.Name, r.projectName())
			continue
		}
		fmt.Fprintf(&b, "%sOFF %s%s (%s): project %s turns it off (%s%s = %s)\n", lead, own, o.Name, o.Value, r.projectName(), own, o.Name, OffValue)
	}
	for _, name := range r.Ignored {
		fmt.Fprintf(&b, "%sIGNORED %s%s: not a list kind (file, prefix, step, follow), so it loads nothing\n", lead, own, name)
	}
	return b.String()
}

// Outline is what the wake lists, for a session to read: the files with their line counts, the prefixes with their sizes,
// the steps, and the line to answer with. groups are the owed situations, whose done keys the last line names. A
// two-layer report outlines the global layer, then the project's, each under its section line.
func (r Report) Outline(groups ...string) string {
	var b strings.Builder
	if r.Project == nil {
		r.outlineBody(&b)
	} else {
		b.WriteString(globalHead)
		r.outlineBody(&b)
		fmt.Fprintf(&b, projectHead, r.projectName(), ProjectListPrefixFor(r.roles))
		b.WriteString(r.offLines("  "))
		if r.Project.empty() {
			fmt.Fprintf(&b, projectNone, ProjectListPrefixFor(r.roles))
		} else {
			r.Project.outlineBody(&b)
		}
	}
	b.WriteString(r.Answer(groups...))
	fmt.Fprintf(&b, "== FASTER: chatlog wake --dump DIR writes all of the above into pages of at most %d bytes: read every page in ONE turn, in parallel\n", PageMax)
	return b.String()
}

// outlineBody is one layer's part of the outline.
func (r Report) outlineBody(b *strings.Builder) {
	b.WriteString("== FILES: read each WHOLE (all pages)\n")
	total := 0
	for _, f := range r.Files {
		switch {
		case f.Missing:
			fmt.Fprintf(b, "  MISSING %s\n", f.Path)
		case f.NotFile:
			fmt.Fprintf(b, "  NOT A FILE %s\n", f.Path)
		case f.Refused != "":
			fmt.Fprintf(b, "  REFUSED %s (%s)\n", f.Path, f.Refused)
		case f.Err != "":
			fmt.Fprintf(b, "  READ ERROR %s (%s)\n", f.Path, f.Err)
		case f.Shared:
			fmt.Fprintf(b, "  ALSO GLOBAL %s (read once, in the global layer)\n", f.Path)
		case f.Over:
			fmt.Fprintf(b, "  OVER BUDGET %s (the files before it took %d bytes)\n", f.Path, TotalMax)
		default:
			total += f.Lines
			cut := ""
			if f.Cut {
				cut = fmt.Sprintf("  (CUT at %d bytes)", FileMax)
			}
			fmt.Fprintf(b, "  %5d  %s%s\n", f.Lines, f.Path, cut)
		}
	}
	fmt.Fprintf(b, "   total lines: %d\n== KV: kv_read each prefix with full 1 (whole)\n", total)
	for _, p := range r.Prefixes {
		if p.Refused != "" {
			fmt.Fprintf(b, "  REFUSED %s (%s): fix the entry with chatlog wake load\n", p.Prefix, p.Refused)
			continue
		}
		fmt.Fprintf(b, "  %s (%d notes%s%s%s)\n", p.Prefix, len(p.Notes), p.headsOnly(), p.older(), p.scopesLeft())
	}
	for _, f := range r.Follows {
		if f.Refused != "" {
			fmt.Fprintf(b, "  REFUSED follow %s (%s): fix the entry with chatlog wake load\n", f.Prefix, f.Refused)
			continue
		}
		keys, objects := f.counts()
		fmt.Fprintf(b, "  follow %s %d hops (%d keys, %d objects reached over kv_link, both ways): %s\n", f.Prefix, f.Hops, keys, objects, f.call())
	}
	if len(r.Steps) > 0 {
		b.WriteString("== STEPS:\n")
		for _, s := range r.Steps {
			fmt.Fprintf(b, "  %s\n", s)
		}
	}
}

// Answer is the line to answer with and the key that ends the wake, for each owed situation.
func (r Report) Answer(groups ...string) string {
	return AnswerSession(AnswerSessionIn{Roles: r.roles, Loaded: r.Loaded(), Session: r.Session, Groups: groups}).Text
}

// AnswerWith is AnswerFor with the default roles.
func AnswerWith(loaded string, groups ...string) string {
	return AnswerFor(system.Roles{}, loaded, groups...)
}

// AnswerFor is Answer for a LOADED line made elsewhere (a dump's, which counts the parts beside the list), for no session:
// the legacy per-project done keys.
func AnswerFor(roles system.Roles, loaded string, groups ...string) string {
	return AnswerSession(AnswerSessionIn{Roles: roles, Loaded: loaded, Groups: groups}).Text
}

// AnswerSessionIn is a LOADED line, the owed groups and the session (an id or its segment) whose done keys end the wake.
type AnswerSessionIn struct {
	Roles   system.Roles
	Loaded  string
	Session string
	Groups  []string
}

// AnswerSessionOut is the answer lines.
type AnswerSessionOut struct{ Text string }

// AnswerSession is AnswerFor for one session.
func AnswerSession(in AnswerSessionIn) AnswerSessionOut {
	return AnswerSessionOut{Text: "== ANSWER with (the counts you really read, if they differ): " + in.Loaded + "\n" +
		FinishSession(FinishSessionIn{Roles: in.Roles, Session: in.Session, Groups: in.Groups}).Text}
}

// Finish is the line that ends a wake: the key to write with the LOADED line, for each owed situation (the text
// wake-done-reminder, naming a generic key, when the reader did not find any owed for this project). The keys are the
// situations role's, the legacy per-project ones.
func Finish(roles system.Roles, groups ...string) string {
	return FinishSession(FinishSessionIn{Roles: roles, Groups: groups}).Text
}

// FinishSessionIn is the owed groups and the session (an id or its segment) whose done keys end the wake.
type FinishSessionIn struct {
	Roles   system.Roles
	Session string
	Groups  []string
}

// FinishSessionOut is the closing lines.
type FinishSessionOut struct{ Text string }

// FinishSession is Finish for one session: its done key is <situations><g>/done/<S>.
func FinishSession(in FinishSessionIn) FinishSessionOut {
	if len(in.Groups) == 0 {
		return FinishSessionOut{Text: in.Roles.Text("wake-done-reminder", map[string]string{"done_key": doneKey(in.Roles, "<g>", in.Session)}) + "\n"}
	}
	var b strings.Builder
	for _, g := range in.Groups {
		fmt.Fprintf(&b, "== THEN: kv_write %s = \"<that LOADED line>\"; that ends the reminder\n", doneKey(in.Roles, g, in.Session))
	}
	return FinishSessionOut{Text: b.String()}
}

// Content is everything the list holds, as the text a dump pages: a header line, then the text, per file, prefix and step.
// A two-layer report writes the global layer under "== GLOBAL", then the project's under "== PROJECT <name>", that
// section starting with the global entries the project turns off.
func (r Report) Content() string {
	if r.Project == nil {
		return r.contentBody()
	}
	var b strings.Builder
	b.WriteString(globalHead)
	b.WriteString(r.contentBody())
	fmt.Fprintf(&b, projectHead, r.projectName(), ProjectListPrefixFor(r.roles))
	b.WriteString(r.offLines("=== "))
	if r.Project.empty() {
		fmt.Fprintf(&b, projectNone, ProjectListPrefixFor(r.roles))
	} else {
		b.WriteString(r.Project.contentBody())
	}
	return b.String()
}

// contentBody is one layer's part of the content.
func (r Report) contentBody() string {
	var b strings.Builder
	for _, f := range r.Files {
		switch {
		case f.Missing:
			fmt.Fprintf(&b, "=== MISSING %s\n", f.Path)
			continue
		case f.NotFile:
			fmt.Fprintf(&b, "=== NOT A FILE %s\n", f.Path)
			continue
		case f.Refused != "":
			fmt.Fprintf(&b, "=== REFUSED %s (%s)\n", f.Path, f.Refused)
			continue
		case f.Err != "":
			fmt.Fprintf(&b, "=== READ ERROR %s (%s)\n", f.Path, f.Err)
			continue
		case f.Shared:
			fmt.Fprintf(&b, "=== ALSO GLOBAL %s (read once, in the global layer above)\n", f.Path)
			continue
		case f.Over:
			fmt.Fprintf(&b, "=== OVER BUDGET %s (the files before it took %d bytes)\n", f.Path, TotalMax)
			continue
		}
		fmt.Fprintf(&b, "=== FILE %s (%d lines)\n%s", f.Path, f.Lines, f.Content)
		if f.Content != "" && !strings.HasSuffix(f.Content, "\n") {
			b.WriteString("\n")
		}
		if f.Cut {
			fmt.Fprintf(&b, "=== CUT at %d bytes: the file is longer, read the rest from the file\n", FileMax)
		}
	}
	for _, p := range r.Prefixes {
		if p.Refused != "" {
			fmt.Fprintf(&b, "=== REFUSED KV %s (%s): fix the entry with chatlog wake load\n", p.Prefix, p.Refused)
			continue
		}
		fmt.Fprintf(&b, "=== KV %s (%d notes%s%s%s)\n", p.Prefix, len(p.Notes), p.headsOnly(), p.older(), p.scopesLeft())
		for _, n := range p.Notes {
			if p.Heads && n.HasBody {
				fmt.Fprintf(&b, "%s: %s [body %d B]\n", n.Key, n.Value, n.BodyLen)
				continue
			}
			fmt.Fprintf(&b, "%s: %s\n", n.Key, n.Value)
			if n.Body != "" {
				b.WriteString(n.Body)
				if !strings.HasSuffix(n.Body, "\n") {
					b.WriteString("\n")
				}
			}
		}
	}
	for _, f := range r.Follows {
		b.WriteString(f.content())
	}
	for _, s := range r.Steps {
		fmt.Fprintf(&b, "=== STEP %s\n", s)
	}
	return b.String()
}

// Paginate cuts s into pages of at most max bytes, at line ends; a line longer than a page is cut on a rune boundary.
// The pages joined are s.
func Paginate(s string, max int) []string {
	return domain.Paginate(domain.PaginateIn{Text: s, Max: max}).Pages
}

// Page is one written page.
type Page struct {
	Path  string
	Bytes int
}

// Dump writes content into dir as page-NN.txt, each at most PageMax bytes (NN has as many digits as the page count needs,
// two at least, so the names sort as the pages read). A dir that is not there is made 0700; one that is must be a real
// directory of this user and closed to others (a link, another user's, or an open one is refused: the pages hold the
// user's notes). Writers are serialised by a lock in the dir; a page is written whole under a temporary name and renamed
// into place, and only then are the pages of an earlier dump that the new one does not replace removed. Other files in the dir
// are left alone.
func Dump(dir, content string) ([]Page, error) { return dump(dir, content, nil) }

// DumpWithManifest is Dump that also writes the manifest m beside the pages, under the same lock: the old manifest goes
// first, the new one comes last with each page and its sum filled in, so a manifest never names pages of another dump and a
// dump that fails half way leaves none.
func DumpWithManifest(dir, content string, m Manifest) ([]Page, error) { return dump(dir, content, &m) }

// private refuses a dump dir that is not a real directory of this user, closed to others: the pages hold the user's notes.
func private(dir string, fi fs.FileInfo) error {
	if !fi.IsDir() {
		return fmt.Errorf("dump dir %s is not a directory (a link is refused too)", dir)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("dump dir %s belongs to another user: name another with --dump", dir)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("dump dir %s is open to other users: chmod 700 it, or name another with --dump", dir)
	}
	return nil
}

func dump(dir, content string, m *Manifest) ([]Page, error) {
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if err := private(dir, fi); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return nil, err
	}
	manifest := filepath.Join(dir, ManifestName)
	if m != nil {
		if err := os.Remove(manifest); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	pages := Paginate(content, PageMax)
	width := max(2, len(strconv.Itoa(len(pages))))
	var out []Page
	keep := map[string]bool{}
	for i, pg := range pages {
		name := fmt.Sprintf("page-%0*d.txt", width, i+1)
		p := filepath.Join(dir, name)
		if err := writeAtomic(p, pg); err != nil {
			return out, err
		}
		keep[name] = true
		out = append(out, Page{p, len(pg)})
		if m != nil {
			sum := sha256.Sum256([]byte(pg))
			m.Sums = append(m.Sums, hex.EncodeToString(sum[:]))
		}
	}
	es, err := os.ReadDir(dir)
	if err != nil {
		return out, err
	}
	for _, e := range es {
		if pageName.MatchString(e.Name()) && !keep[e.Name()] && e.Type().IsRegular() {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return out, err
			}
		}
	}
	if m != nil {
		m.Pages = out
		b, err := json.Marshal(m)
		if err != nil {
			return out, err
		}
		if err := writeAtomic(manifest, string(b)+"\n"); err != nil {
			return out, fmt.Errorf("the pages are written but not the manifest %s, so chatlog wake done will refuse them: %w", manifest, err)
		}
	}
	return out, nil
}

// writeAtomic writes p whole: a temporary file beside it, renamed over it, so a reader sees the old page or the new one.
func writeAtomic(p, s string) error {
	tmp := p + ".tmp"
	os.Remove(tmp) // ours: the dir lock is held
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(s)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, p)
}
