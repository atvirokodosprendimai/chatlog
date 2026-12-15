// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// Note is a key a list file writes beside the list: the situation that arms the wake, say.
type Note struct{ Key, Value string }

// ParseListFile reads a list file, one entry a line: `file PATH`, `prefix P`, `follow PREFIX DEPTH`, `step TEXT`,
// `note KEY VALUE` (KEY under the situations role, or global/ and it); blank lines and lines starting with # are skipped.
// An error names the line, and the caller writes nothing.
func ParseListFile(r io.Reader, roles system.Roles) (List, []Note, error) {
	var l List
	var notes []Note
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		verb, rest, _ := strings.Cut(line, " ")
		rest = strings.TrimSpace(rest)
		if rest == "" {
			return l, notes, fmt.Errorf("line %d: %q has nothing after %s", n, line, verb)
		}
		switch verb {
		case KindFile:
			l.Files = append(l.Files, rest)
		case KindPrefix:
			if _, _, err := ParsePrefix(rest); err != nil {
				return l, notes, fmt.Errorf("line %d: %v", n, err)
			}
			l.Prefixes = append(l.Prefixes, rest)
		case KindFollow:
			if _, _, err := ParseFollow(rest); err != nil {
				return l, notes, fmt.Errorf("line %d: %v", n, err)
			}
			l.Follows = append(l.Follows, strings.Join(strings.Fields(rest), " "))
		case KindStep:
			l.Steps = append(l.Steps, rest)
		case "note":
			key, val, ok := strings.Cut(rest, " ")
			if !ok || strings.TrimSpace(val) == "" {
				return l, notes, fmt.Errorf("line %d: note takes a key and a value", n)
			}
			// the situation that arms a wake is all a list file has a reason to write; the list's own keys and the rules are not its to set
			sit := roles.Prefix("situations")
			if !strings.HasPrefix(key, sit) && !strings.HasPrefix(key, store.GlobalPrefix+sit) {
				return l, notes, fmt.Errorf("line %d: a note's key starts with %s or %s%s, not %q", n, sit, store.GlobalPrefix, sit, key)
			}
			notes = append(notes, Note{key, strings.TrimSpace(val)})
		default:
			return l, notes, fmt.Errorf("line %d: %q: a line starts with file, prefix, follow, step or note", n, verb)
		}
	}
	return l, notes, sc.Err()
}

// Layer names, as a list file's `layer` line and `chatlog wake load --layer` say them.
const (
	LayerGlobal  = "global"
	LayerProject = "project"
)

// ListFile is a list file read: its entries, its notes, the layer its `layer` line names ("" when it has none) and the
// names (kind/n) its `off` lines turn off.
type ListFile struct {
	List  List
	Notes []Note
	Layer string
	Off   []string
}

// ReadListFile is ReadListFileWith the default roles.
func ReadListFile(r io.Reader) (ListFile, error) { return ReadListFileWith(r, system.Roles{}) }

// ReadListFileWith reads a list file as ParseListFile does, and two more lines: `layer global|project` (at most one) says
// which layer the file is, and `off KIND/N` (a project layer's) turns the global entry <wake>KIND/N off for the project. The
// two are taken out before the entries are parsed, blank in their place, so an error names the file's own line.
func ReadListFileWith(r io.Reader, roles system.Roles) (ListFile, error) {
	var f ListFile
	var rest strings.Builder
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		verb, arg, _ := strings.Cut(line, " ")
		arg = strings.TrimSpace(arg)
		switch verb {
		case "layer":
			if f.Layer != "" {
				return f, fmt.Errorf("line %d: a second layer line: a file is one layer", n)
			}
			if arg != LayerGlobal && arg != LayerProject {
				return f, fmt.Errorf("line %d: layer is %s or %s, not %q", n, LayerGlobal, LayerProject, arg)
			}
			f.Layer = arg
			rest.WriteString("\n")
		case "off":
			kind, num, ok := strings.Cut(arg, "/")
			if !ok || num == "" || strings.ContainsAny(num, " \t/") || !isKind(kind) {
				return f, fmt.Errorf("line %d: off takes the name of a global entry, KIND/N (file/03, prefix/10), not %q", n, arg)
			}
			f.Off = append(f.Off, arg)
			rest.WriteString("\n")
		default:
			rest.WriteString(sc.Text() + "\n")
		}
	}
	if err := sc.Err(); err != nil {
		return f, err
	}
	l, notes, err := ParseListFile(strings.NewReader(rest.String()), roles)
	f.List, f.Notes = l, notes
	return f, err
}

// LayerKeys is the keys the file writes under prefix (ListPrefixFor for the global layer, ProjectListPrefixFor for a project's):
// the entries numbered as Keys numbers them, and each off name = OffValue. An off whose name an entry of the file also
// numbers is an error: one key cannot be both.
func (f ListFile) LayerKeys(prefix string) (map[string]string, error) {
	set := f.List.KeysUnder(prefix)
	for _, name := range f.Off {
		k := prefix + name
		if _, dup := set[k]; dup {
			return nil, fmt.Errorf("off %s: the file's own entries number %s too; renumber the off or the entry", name, k)
		}
		set[k] = OffValue
	}
	return set, nil
}

// Keys is the list as the global notes hold it under the default roles: ListPrefix<kind>/<NN>, numbered in order,
// zero-padded to two digits (more when a kind has more than 99) so the keys sort as the list reads.
func (l List) Keys() map[string]string { return l.KeysUnder(ListPrefix) }

// KeysUnder is Keys under another prefix: ListPrefixFor or ProjectListPrefixFor of the roles read.
func (l List) KeysUnder(prefix string) map[string]string {
	set := map[string]string{}
	for kind, vals := range map[string][]string{KindFile: l.Files, KindPrefix: l.Prefixes, KindStep: l.Steps, KindFollow: l.Follows} {
		width := max(2, len(strconv.Itoa(len(vals))))
		for i, v := range vals {
			set[fmt.Sprintf("%s%s/%0*d", prefix, kind, width, i+1)] = v
		}
	}
	return set
}

// PlanReplace is the write that makes set the global list: the keys of the list the set does not carry are deleted, each
// on the condition that it still holds the value this read saw, so a key written meanwhile refuses the whole write instead
// of being deleted or merged into the new list.
func PlanReplace(ctx context.Context, st *store.Store, set map[string]string) (store.KVPlan, error) {
	return PlanReplaceLayer(ctx, PlanIn{Store: st, Set: set})
}

// PlanIn is a layer to replace: the store, the project whose own layer it is ("" or the global project: the global
// list), the keys the layer is to hold, and the roles (zero: the defaults) that place the list.
type PlanIn struct {
	Store   *store.Store
	Project string
	Set     map[string]string
	Roles   system.Roles
}

// PlanReplaceLayer is PlanReplace for either layer: a project's plan writes that project's notes and deletes only the
// list keys it holds itself, never a global one.
func PlanReplaceLayer(ctx context.Context, in PlanIn) (store.KVPlan, error) {
	project, prefix := store.GlobalProject, ListPrefixFor(in.Roles)
	if in.Project != "" && in.Project != store.GlobalProject {
		project, prefix = in.Project, ProjectListPrefixFor(in.Roles)
	}
	kvs, err := in.Store.KVRead(ctx, project, nil, []string{prefix}, time.Time{})
	if err != nil {
		return store.KVPlan{}, err
	}
	plan := store.KVPlan{Project: project, Set: in.Set, IfValue: map[string]string{}}
	for _, e := range kvs {
		k := e.Key
		if project == store.GlobalProject {
			k = store.GlobalPrefix + strings.TrimPrefix(e.Key, store.GlobalPrefix)
		} else if e.Project == store.GlobalProject {
			continue // a project's read returns the global list too: not this layer's to delete
		}
		if kind, _, _ := strings.Cut(entryName(k, in.Roles.Prefix("wake")), "/"); !isKind(kind) {
			continue // a note beside the list (<wake>core) is not the list's to delete
		}
		if in.Set[k] == "" {
			plan.Del = append(plan.Del, k)
			plan.IfValue[k] = e.Value
		}
	}
	slices.Sort(plan.Del)
	return plan, nil
}

// OwedWith is the owed situations of the merged read kvs (a project's and the global notes under the situations role of
// roles) for the session (an id or its segment), once the global notes' own done rows are counted: the project's merged
// read hides a global done behind the project's older one.
func OwedWith(ctx context.Context, st *store.Store, roles system.Roles, kvs []store.KV, session string) ([]know.Arm, error) {
	sh := know.Shelves{Roles: roles}
	owed := sh.Owed(kvs, session)
	if len(owed) == 0 {
		return nil, nil
	}
	global, err := st.KVRead(ctx, store.GlobalProject, nil, []string{store.GlobalPrefix + sh.Sit()}, time.Time{})
	return sh.Owed(append(slices.Clone(kvs), global...), session), err
}
