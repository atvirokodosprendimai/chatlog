// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// Edges beside the notes: a relation written as text in a value can be found only by a search and read only one way.
// A link is a triple (s, p, o) with the time it was written as its valid_from. Like kv it is append-only: a delete is a
// tombstone row, so a read at a time sees the edges as they stood.

// KVPredicate is one kind of link: its name, its name read from the object's side, and what it means in one line.
type KVPredicate struct {
	Name, Inverse, Meaning string
}

// KVPredicateTable is the one list of link kinds: the refusal, the MCP schema and texts, the CLI and the instructions all
// take their names from it, so they cannot drift apart. A closed list keeps the edges queryable by name. New kinds go at
// the end, so an older list is a prefix of the newer one.
var KVPredicateTable = []KVPredicate{
	{"affects", "affected_by", "A changes B"},
	{"blocked_by", "blocks", "A waits on B"},
	{"fixed_by", "fixes", "the older name of solved_by, read as the same relation"},
	{"decided_by", "decides", "whose word decided A (chat:<id>, a person's key)"},
	{"applies_to", "applied_by", "A is about B (its scope)"},
	{KVSupersedes, "superseded_by", "A replaces the older B"},
	{"see_also", "see_also", "related, nothing stronger fits"},
	{"problem_of", "has_problem", "a problem -> the situation, place or class it belongs to"},
	{KVSolvedBy, "solves", "a problem -> its solution (a note, file:line, a commit)"},
	{"uses", "used_by", "A depends on what B holds (a node -> a node), walked like any link"},
	{KVDocs, "docs_of", "A's documentation: a file path in a project (app/README.md), shown, never walked into"},
}

// KVPredicates is the names of KVPredicateTable, in its order: the list a link's predicate must come from.
var KVPredicates = func() []string {
	names := make([]string, len(KVPredicateTable))
	for i, p := range KVPredicateTable {
		names[i] = p.Name
	}
	return names
}()

// KVInverse names each predicate as read from its object's side: s supersedes o is, from o, o superseded_by s. An in-edge
// that shows only the forward name is easy to read backwards; see_also reads the same both ways.
var KVInverse = func() map[string]string {
	inv := make(map[string]string, len(KVPredicateTable))
	for _, p := range KVPredicateTable {
		inv[p.Name] = p.Inverse
	}
	return inv
}()

// KVSolvedBy is the predicate from a problem to its solution. fixed_by, older, means the same; it keeps its own name and
// its inverse fixes, so no edge written before is rewritten and no answer over them changes its words.
const KVSolvedBy = "solved_by"

// KVRelation is the relation a predicate names: fixed_by is solved_by, every other predicate is itself.
func KVRelation(p string) string {
	if p == "fixed_by" {
		return KVSolvedBy
	}
	return p
}

// kvPredRank orders the edges out of one key: a problem's solution (solved_by, fixed_by) first, so a recall that meets
// the problem reaches its fix first; the rest keep their order.
func kvPredRank(p string) int {
	if KVRelation(p) == KVSolvedBy {
		return 0
	}
	return 1
}

// KVPredicateHelp is every predicate with its meaning, "name (meaning)", joined by sep, in the table's order.
func KVPredicateHelp(sep string) string {
	lines := make([]string, len(KVPredicateTable))
	for i, p := range KVPredicateTable {
		lines[i] = p.Name + " (" + p.Meaning + ")"
	}
	return strings.Join(lines, sep)
}

// KVSupersedes is the predicate that makes its object old: a walk marks that key superseded_by its subject.
const KVSupersedes = "supersedes"

// KVDocs is the predicate whose object is a file path (a README in a project): a walk shows it and never reads it as a note.
const KVDocs = "docs"

// KVObjectMax is the longest link object in bytes: a longer one refuses the whole write.
const KVObjectMax = 256

// kvAge is a duration in one short unit: seconds under a minute, minutes under an hour, hours under two days, then days.
func kvAge(d time.Duration) string {
	switch d = max(d, 0); {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}

// Link is one edge: s is a key, o a key or a pointer (repo@0074db3, chat:<id>, file:line, a URL). By says who stated it
// (KVByOf: the owner's word, me the session, src a generator reading a pointer), empty when the writer did not say; it is
// not part of the edge's identity: (s, p, o, o_project) is. OProject names the project the object lives in (an alias, a
// short sha or a key as written; stored as the key): absent, the object is read in the reader's scope, as before it existed.
type Link struct {
	S        string `json:"s"`
	P        string `json:"p"`
	O        string `json:"o"`
	By       string `json:"by,omitempty"`
	OProject string `json:"o_project,omitempty"`
}

// Who stated a link: the owner (the word of the role owner_by; the owner's word binds), a source pointer in a value
// (chat:<id>, file:line, repo@sha, a URL, a key named: it holds until the source changes), or the session's own claim (it
// loses to both). A row keeps the by it was written with, whatever the role says later.
const (
	BySource = "src"
	ByMe     = "me"
)

// KVByOf is the closed list a link's by comes from, or empty (unknown): the owner's word as the roles name it, me, src.
func KVByOf(roles system.Roles) []string { return []string{roles.Word("owner_by"), ByMe, BySource} }

// KVBy is KVByOf at the general defaults (owner, me, src). A store checks a link against its own roles; a caller that
// lists the by values to a person (an MCP schema, a CLI flag) names KVByOf of the roles it was served.
var KVBy = KVByOf(system.Roles{})

// kvByRank is the by values strongest first, as a recall weighs them: the owner's word binds, a source holds until its
// sha changes, the session's claim loses to both; the plain string order would not.
func kvByRank(roles system.Roles) []string { return []string{roles.Word("owner_by"), BySource, ByMe} }

// Edge is a link seen from one of its ends: out of a key it is {p, o}, into a key {s, p}. Inverse, on an in-edge and only
// when the read asks, is p as read from this key's side (KVInverse). By is the link's by, left out when empty. OProject,
// on an out-edge only, is the project its object lives in as people read it (projectLabel: its path under the reader's
// workspace such as app/web, else its first alias, else its short key), left out when the object is in the
// reader's scope.
type Edge struct {
	S        string `json:"s,omitempty"`
	P        string `json:"p"`
	O        string `json:"o,omitempty"`
	Inverse  string `json:"inverse,omitempty"`
	By       string `json:"by,omitempty"`
	OProject string `json:"o_project,omitempty"`
}

func kvLinkShape(l Link, roles system.Roles) error {
	by := KVByOf(roles)
	switch {
	case !slices.Contains(KVPredicates, l.P):
		return refuse("link %s %s %s: predicate not one of %s", l.S, l.P, l.O, strings.Join(KVPredicates, ", "))
	case l.O == "" || len(l.O) > KVObjectMax:
		return refuse("link %s %s %q: an object of 1 to %d bytes", l.S, l.P, l.O, KVObjectMax)
	case strings.ContainsAny(l.O, " \t\r\n"):
		return refuse("link %s %s %q: no spaces in the object", l.S, l.P, l.O)
	case l.By != "" && !slices.Contains(by, l.By):
		return refuse("link %s %s %s: by %q is not one of %s (or left out); the owner's value is the role system/owner_by (docs/system.md)", l.S, l.P, l.O, l.By, strings.Join(by, ", "))
	}
	return kvKey(l.S)
}

// linkScope splits a link's subject as a caller wrote it, as scoped does a key; the object is a pointer and stays as written.
func linkScope(project string, l Link) (col string, stored Link) {
	col, l.S = scoped(project, l.S)
	return col, l
}

// KVKeyShape is an object that reads as a key (prefix/name), not a pointer: chat:<id>, alias@sha, file:line and URLs all
// hold a character it has no room for. A path such as docs/x.md has that shape too, so the shape alone does not make a key.
var KVKeyShape = regexp.MustCompile(`^[a-z]+(/[A-Za-z0-9._-]+)+$`)

// knownProject says whether key names a project the store has seen: an alias's key, a note's project or an exchange's.
func (s *Store) knownProject(ctx context.Context, key string) (bool, error) {
	return projectSeen(ctx, s.r, key)
}

// projectSeen is knownProject through a pool or a transaction: a write asks it inside its own transaction.
func projectSeen(ctx context.Context, q querier, key string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_alias WHERE key = ?1) OR EXISTS(SELECT 1 FROM kv WHERE project = ?1)
		OR EXISTS(SELECT 1 FROM exchanges WHERE pkey = ?1)`, key).Scan(&n)
	return n != 0, err
}

// OProjectMax is the longest o_project (a path with its subfolder, an alias, a key) a link takes, in bytes.
const OProjectMax = 256

// objectProject resolves the project a link's object lives in (o_project, as a caller named it: a path under the
// reader's workspace such as app/web, or an alias, a short sha or a key; projectpath_words.md) for a link
// whose subject is in the scope col, read with the reader's labels (its root cache, read once per call): "" when it is
// not named, or names col itself (the same edge as one without it, so an edge never has two identities; a subfolder of
// it is dropped), else the project's key, /<subfolder> after it when the path named one. "*" and global name no one
// project and are refused; so is an object under global/, which names its scope already, an object that is no key in
// shape (a pointer has no project), a path that names no known root (the refusal lists the known ones) and a name of
// two projects. A name the store knows as no project is refused too, on an add (the caller's own default passes
// ResolveProject unseen, so a link into it before it holds anything is refused) and on a read (KVLinked: a typo never
// answers an empty list). With lenient (a delete) a name that names no
// project now (refused, or a word no project is known by: an alias removed since, a root gone from the cache) finds the
// live edge instead (liveByLabel). l is the link as stored: its subject without global/.
func (s *Store) objectProject(ctx context.Context, labels *labelCache, col string, l Link, lenient bool) (string, error) {
	o, oproject := l.O, l.OProject
	if oproject == "" {
		return "", nil
	}
	if len(oproject) > OProjectMax {
		return "", refuse("object %s: o_project of %d bytes: at most %d", o, len(oproject), OProjectMax)
	}
	if strings.ContainsFunc(oproject, unicode.IsControl) {
		return "", refuse("object %s: o_project %q holds a control character", o, oproject)
	}
	if strings.HasPrefix(o, GlobalPrefix) {
		return "", refuse("object %s: o_project %q: an object under %s is in the global notes already; leave o_project out", o, oproject, GlobalPrefix)
	}
	if !KVKeyShape.MatchString(o) {
		return "", refuse("object %s: o_project %q: the object is no key (prefix/name), and a pointer lives in no project; leave o_project out", o, oproject)
	}
	paths, err := labels.projectPaths(ctx)
	if err != nil {
		return "", err
	}
	key, sub, found, err := s.projectNamed(ctx, paths, oproject)
	switch {
	case lenient && (errors.Is(err, ErrRefused) || err == nil && !found && key != AllProjects && key != GlobalProject && key != col):
		return s.liveByLabel(ctx, labels, col, l)
	case err != nil:
		return "", fmt.Errorf("object %s: o_project: %w", o, err)
	case key == AllProjects:
		return "", refuse(`object %s: o_project "*": a link names one project`, o)
	case key == GlobalProject:
		return "", refuse("object %s: o_project global: write the object as %s%s instead", o, GlobalPrefix, o)
	case key == col:
		return "", nil
	case sub != "" && !project.IsSha(key):
		return "", refuse("object %s: o_project %q: a subfolder is kept only in a repository's project (its key a root commit)", o, oproject)
	case !found: // an add or a read; a delete went to liveByLabel above
		msg := fmt.Sprintf("object %s: o_project %q names no project this store knows; list them with `chatlog project ls`", o, oproject)
		if paths.ws != "" {
			msg += "; the paths under the workspace " + paths.ws + ": " + paths.known()
		}
		return "", refuse("%s", msg)
	}
	return joinOProject(key, sub), nil
}

// liveByLabel is, for a delete whose o_project names no project now, the stored o_project of the subject's live edge
// (s, p, o) in col that reads as that name (its label, or the value as stored), so the delete cancels it. With no live
// edge of (s, p, o) naming a project the name is kept as written (its tombstone cancels nothing); with live ones none
// or several of which read so, it is refused, naming them.
func (s *Store) liveByLabel(ctx context.Context, labels *labelCache, col string, l Link) (string, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT o_project, deleted FROM kv_link WHERE s = ? AND p = ? AND o = ? AND project = ? AND o_project <> '' ORDER BY rid`,
		l.S, l.P, l.O, col)
	if err != nil {
		return "", err
	}
	live := map[string]bool{}
	var order []string
	for rows.Next() {
		var v string
		var del int
		if err := rows.Scan(&v, &del); err != nil {
			rows.Close()
			return "", err
		}
		if _, ok := live[v]; !ok {
			order = append(order, v)
		}
		live[v] = del == 0
	}
	rows.Close() // closed before the labels are read: a cursor held while another connection is taken can starve the pool
	if err := rows.Err(); err != nil {
		return "", err
	}
	name := strings.TrimSpace(l.OProject)
	var shown, match []string
	for _, v := range order {
		if !live[v] {
			continue
		}
		lb, err := labels.of(ctx, v)
		if err != nil {
			return "", err
		}
		shown = append(shown, lb)
		if lb == name || v == name {
			match = append(match, v)
		}
	}
	switch {
	case len(match) == 1:
		return match[0], nil
	case len(shown) == 0:
		return name, nil
	}
	return "", refuse("link %s %s %s: o_project %q names no project now, and its live edges read as %s: name one of them", l.S, l.P, l.O, name, strings.Join(shown, ", "))
}

// labelCache keeps, for one read by reader, each stored o_project as the reader is told it (projectLabel); the root
// cache is read at the first label asked, and each label once.
type labelCache struct {
	s      *Store
	reader string
	paths  *projectPaths
	m      map[string]string
}

// labelsFor is an empty labelCache for a read by reader (a resolved key).
func (s *Store) labelsFor(reader string) *labelCache {
	return &labelCache{s: s, reader: reader, m: map[string]string{}}
}

// projectPaths is the root cache as the reader sees it, read at the first call only.
func (c *labelCache) projectPaths(ctx context.Context) (projectPaths, error) {
	if c.paths == nil {
		p, err := c.s.pathsFor(ctx, c.reader)
		if err != nil {
			return projectPaths{}, err
		}
		c.paths = &p
	}
	return *c.paths, nil
}

// of is the label of a stored o_project, "" for "".
func (c *labelCache) of(ctx context.Context, stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if l, ok := c.m[stored]; ok {
		return l, nil
	}
	paths, err := c.projectPaths(ctx)
	if err != nil {
		return "", err
	}
	l, err := c.s.projectLabel(ctx, paths, stored)
	if err != nil {
		return "", err
	}
	c.m[stored] = l
	return l, nil
}

// KVLink adds and deletes links of a project in one transaction, after checking all of them: one bad link writes nothing.
// An added link's subject must be a live key in the link's scope (the project's, or the global notes), so an edge never
// hangs from nothing; a delete needs only the shape. A subject under global/ makes a global link.
func (s *Store) KVLink(ctx context.Context, project string, add, del []Link) error {
	_, err := s.KVLinkOut(ctx, project, add, del)
	return err
}

// KVLinkResult is what one link call did: New are the added links that were not live in their scope before it, as the
// caller wrote them, with Global set when the link landed in the global notes. Deleted counts the deletes that ended a live
// edge; NotFound names the others (no tombstone is written for them).
type KVLinkResult struct {
	New      []KVNewLink
	Deleted  int
	NotFound []KVLinkMiss
}

// KVNewLink is one added link that is new: as written, its subject as stored (no global/), and its scope.
type KVNewLink struct {
	Link
	Stored string
	Global bool
}

// KVLinkOut is KVLink that also says which added links are new; the check runs in the link's own transaction.
func (s *Store) KVLinkOut(ctx context.Context, project string, add, del []Link) (KVLinkResult, error) {
	var out KVLinkResult
	err := s.kvLink(ctx, project, add, del, &out)
	if err != nil {
		return KVLinkResult{}, err
	}
	return out, nil
}

// refuseLoops feeds linkLoops and refuses the first loop it finds, naming the link as written and the path. Per scope of
// the added links (a project's, or the global notes) it reads, as a reader there sees them, only the live supersedes
// edges reachable from the new supersedes objects: one indexed query per hop (subjects in the frontier), at most
// LoopDepth hops, without the edges this call deletes. Keys are qualified by the scope they live in: global/ on a key of
// the global notes (an added link's in the global scope, its object too when written without it; a live edge's whose row
// is global), so global/x and x are one key in the global notes and two keys elsewhere, and a global edge read from a
// project never stands in for the project's own key of that name (no false cycle). A project chain that reaches a key
// only through the global notes is not followed there (a missed cycle, never a false one). Reading every live supersedes edge
// of the scope instead cost 38 ms per call with 5000 edges (measured once, 2026-12-13); a 64-hop chain over them, the
// worst case, is 64 small queries, measured 14 ms (about 0.2 ms a hop; a usual 1-3 hop chain is under 1 ms). written is
// add as the caller wrote it, stored the same links with each object's project resolved.
// The reads run on tx, the write transaction of the call: the writer is one connection, so no other write can close a
// cycle between this check and the commit.
func refuseLoops(ctx context.Context, tx *sql.Tx, roles system.Roles, project string, written, stored, del []Link) error {
	qualify := func(col string, l Link) Link {
		if col == "" {
			l.S, l.O = GlobalPrefix+strings.TrimPrefix(l.S, GlobalPrefix), GlobalPrefix+strings.TrimPrefix(l.O, GlobalPrefix)
		}
		return l
	}
	var cols []string
	adds, at := map[string][]Link{}, map[string][]int{}
	for j, l := range stored {
		col, st := linkScope(project, l)
		if _, ok := adds[col]; !ok {
			cols = append(cols, col)
		}
		st.By = ""
		adds[col], at[col] = append(adds[col], qualify(col, st)), append(at[col], j)
	}
	for _, col := range cols {
		in := LoopsIn{Add: adds[col]}
		if slices.ContainsFunc(in.Add, func(l Link) bool { return l.P == KVSupersedes && l.OProject == "" && l.S != l.O }) {
			view := project
			if col == "" {
				view = GlobalProject
			}
			gone := map[Link]bool{}
			for _, l := range del {
				if c, st := linkScope(project, l); c == col {
					st.By = ""
					gone[qualify(col, st)] = true
				}
			}
			var frontier []string
			queried := map[string]bool{}
			reach := func(k string) {
				if k = strings.TrimPrefix(k, GlobalPrefix); !queried[k] {
					queried[k] = true
					frontier = append(frontier, k)
				}
			}
			for _, l := range in.Add {
				if l.P == KVSupersedes && l.OProject == "" {
					reach(l.O)
				}
			}
			for hop := 0; hop < LoopDepth && len(frontier) > 0; hop++ {
				cur := frontier
				frontier = nil
				for part := range slices.Chunk(cur, 400) {
					live, rowCols, err := liveLinksOn(ctx, tx, roles, view, `p = '`+KVSupersedes+`' AND s IN (%s)`, part, time.Time{})
					if err != nil {
						return err
					}
					for i, l := range live {
						l.By = ""
						if l = qualify(rowCols[i], l); l.OProject != "" || gone[l] {
							continue
						}
						in.Live = append(in.Live, l)
						reach(l.O)
					}
				}
			}
		}
		out := linkLoops(in)
		if len(out.Refused) == 0 {
			continue
		}
		loop := out.Refused[0]
		w := written[at[col][loop.Index]]
		if loop.Link.S == loop.Link.O {
			return refuse("link %s %s %s: a key never links to itself (its history keeps the old value)", w.S, w.P, w.O)
		}
		return refuse("link %s %s %s: closes the cycle %s; a key never replaces itself (supersedes chains are checked %d edges deep); delete the edge that leads back first", w.S, w.P, w.O, loop.Text(), LoopDepth)
	}
	return nil
}

func (s *Store) kvLink(ctx context.Context, project string, add, del []Link, out *KVLinkResult) error {
	if len(add)+len(del) == 0 {
		return refuse("nothing to link")
	}
	project, err := s.writeScope(ctx, project)
	if err != nil {
		return err
	}
	roles, err := s.Roles(ctx)
	if err != nil {
		return err
	}
	// the links as stored: each object's project resolved to a key ("" for the subject's own); add stays as written for New
	sets := [2][]Link{slices.Clone(add), slices.Clone(del)}
	labels := s.labelsFor(project) // the root cache, read once for every link of the call
	for i, ls := range sets {
		for j, l := range ls {
			col, st := linkScope(project, l)
			if err := kvLinkShape(st, roles); err != nil {
				return err
			}
			if ls[j].OProject, err = s.objectProject(ctx, labels, col, st, i == 1); err != nil {
				return err
			}
		}
	}
	for j, l := range sets[1] {
		if slices.ContainsFunc(sets[0], func(a Link) bool { return a.S == l.S && a.P == l.P && a.O == l.O && a.OProject == l.OProject }) {
			if del[j].OProject != "" {
				return refuse("link %s %s %s (o_project %s): both added and deleted", l.S, l.P, l.O, del[j].OProject)
			}
			return refuse("link %s %s %s: both added and deleted", l.S, l.P, l.O)
		}
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := refuseLoops(ctx, tx, roles, project, add, sets[0], sets[1]); err != nil {
		return err
	}
	for _, l := range sets[0] {
		col, st := linkScope(project, l)
		if ok, err := liveKey(ctx, tx, col, st.S); err != nil {
			return err
		} else if !ok {
			return refuse("link %s %s %s: %q is not a key; write it first", l.S, l.P, l.O, l.S)
		}
	}
	probes := make([]LinkDelProbe, len(sets[1]))
	for j, l := range sets[1] {
		col, st := linkScope(project, l)
		probes[j] = LinkDelProbe{Link: del[j]}
		if probes[j].Here, err = liveLinkRow(ctx, tx, col, st); err != nil {
			return err
		}
		if !probes[j].Here && col != "" { // a project reads a global edge, but a delete there cannot end it
			if probes[j].Global, err = liveLinkRow(ctx, tx, "", st); err != nil {
				return err
			}
		}
	}
	dec := decideLinkDel(LinkDelIn{Probes: probes})
	ended := map[int]bool{}
	for _, j := range dec.Ended {
		ended[j] = true
	}
	out.Deleted, out.NotFound = len(dec.Ended), dec.NotFound
	now := time.Now().UTC().Format(kvStamp)
	for i, ls := range sets {
		for j, l := range ls {
			col, st := linkScope(project, l)
			if i == 1 && !ended[j] {
				continue
			}
			if i == 0 {
				var gone int
				err := tx.QueryRowContext(ctx, `SELECT deleted FROM kv_link WHERE s = ? AND p = ? AND o = ? AND o_project = ? AND project = ? ORDER BY rid DESC LIMIT 1`, st.S, st.P, st.O, st.OProject, col).Scan(&gone)
				switch {
				case errors.Is(err, sql.ErrNoRows), err == nil && gone != 0:
					out.New = append(out.New, KVNewLink{Link: add[j], Stored: st.S, Global: col == ""})
				case err != nil:
					return err
				}
			}
			if i == 0 && st.By == "" { // an add that does not say who keeps what the live edge says: unknown never erases a known by
				if st.By, err = liveBy(ctx, tx, col, st); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO kv_link(s, p, o, time, deleted, project, stated_by, o_project) VALUES(?,?,?,?,?,?,?,?)`, st.S, st.P, st.O, now, i, col, st.By, st.OProject); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// liveBy is the by of the edge's last live row in the scope col, or, for a project whose last row of it is missing or a
// tombstone, in the global scope; "" when neither is live.
func liveBy(ctx context.Context, tx *sql.Tx, col string, l Link) (string, error) {
	scopes := []string{col}
	if col != "" {
		scopes = append(scopes, "") // a project reads a global edge where it has no live one of its own, as liveLinks does
	}
	for _, c := range scopes {
		var by string
		var deleted int
		switch err := tx.QueryRowContext(ctx, `SELECT stated_by, deleted FROM kv_link WHERE s = ? AND p = ? AND o = ? AND o_project = ? AND project = ? ORDER BY rid DESC LIMIT 1`,
			l.S, l.P, l.O, l.OProject, c).Scan(&by, &deleted); {
		case errors.Is(err, sql.ErrNoRows), err == nil && deleted != 0:
			continue // no row, or a tombstone: the next scope decides
		case err != nil:
			return "", err
		}
		return by, nil
	}
	return "", nil
}

// liveKey says whether key is live in the scope col: the column's own last row when it is live, else (a project with no
// row of the key or a deleted one) the global notes' last row.
func liveKey(ctx context.Context, tx *sql.Tx, col, key string) (bool, error) {
	scopes := []string{col}
	if col != "" {
		scopes = append(scopes, "")
	}
	for _, c := range scopes {
		var deleted int
		switch err := tx.QueryRowContext(ctx, `SELECT deleted FROM kv WHERE key = ? AND project = ? ORDER BY rid DESC LIMIT 1`, key, c).Scan(&deleted); {
		case err == nil && deleted == 0:
			return true, nil
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return false, err
		}
	}
	return false, nil
}

// liveLinks returns the links standing at at (zero is now) whose subject or object, as cond names it, is one of vals, in
// the scope of project: its own and the global ones, the project's own row of a link winning while it is live (a
// project's deleted row lets a live global link show); "*": all.
// Each link comes once with the by of its last row; where several projects hold one (s, p, o) ("*"), the strongest by is
// read: the owner's word (the role owner_by), then a source's (src), then the session's claim (me), then any other.
func (s *Store) liveLinks(ctx context.Context, project, cond string, vals []string, at time.Time) ([]Link, error) {
	roles, err := s.Roles(ctx)
	if err != nil {
		return nil, err
	}
	out, _, err := liveLinksOn(ctx, s.r, roles, project, cond, vals, at)
	return out, err
}

// queryer is what liveLinksOn reads through: the reader pool, or the write transaction of a call that checks before it
// writes.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// liveLinksOn is liveLinks read through q, the by values ranked by roles; cols says, for each link, the project column of
// the row it was read from ("" for the global notes), so a caller can tell a project's own edge from a global one shown in
// its scope.
func liveLinksOn(ctx context.Context, q queryer, roles system.Roles, project, cond string, vals []string, at time.Time) ([]Link, []string, error) {
	args := make([]any, 0, 2*len(vals)+5)
	in := strings.TrimSuffix(strings.Repeat("?,", len(vals)), ",")
	for range strings.Count(cond, "%s") {
		for _, v := range vals {
			args = append(args, v)
		}
	}
	scope, pick := `1`, `1`
	if project != AllProjects {
		scope = `project IN (?, '')`
		args = append(args, colOf(project))
		pick = `(l.project <> '' OR NOT EXISTS (SELECT 1 FROM last o JOIN kv_link ok ON ok.rid = o.rid
			WHERE o.s = l.s AND o.p = l.p AND o.o = l.o AND o.o_project = l.o_project AND o.project <> '' AND ok.deleted = 0))`
	}
	query := `WITH last AS (SELECT s, p, o, o_project, project, max(rid) AS rid FROM kv_link WHERE (` + strings.ReplaceAll(cond, "%s", in) + `) AND ` + scope
	if !at.IsZero() {
		query += ` AND time <= ?`
		args = append(args, at.UTC().Format(kvStamp))
	}
	rank := kvByRank(roles)
	rows, err := q.QueryContext(ctx, query+` GROUP BY s, p, o, o_project, project)
		SELECT DISTINCT k.s, k.p, k.o, k.o_project, k.stated_by, k.project FROM last l JOIN kv_link k ON k.rid = l.rid WHERE k.deleted = 0 AND `+pick+` ORDER BY k.s, k.p, k.o, k.o_project, `+byRank,
		append(args, rank[0], rank[1], rank[2])...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []Link
	var cols []string
	for rows.Next() {
		var l Link
		var col string
		if err := rows.Scan(&l.S, &l.P, &l.O, &l.OProject, &l.By, &col); err != nil {
			return nil, nil, err
		}
		if n := len(out); n > 0 && out[n-1].S == l.S && out[n-1].P == l.P && out[n-1].O == l.O && out[n-1].OProject == l.OProject {
			continue
		}
		out, cols = append(out, l), append(cols, col)
	}
	return out, cols, rows.Err()
}

// byRank orders the by of rows of one (s, p, o) strongest first, its three values kvByRank's, bound last.
const byRank = `CASE k.stated_by WHEN ? THEN 0 WHEN ? THEN 1 WHEN ? THEN 2 ELSE 3 END`

// KVEdges returns, one hop, the edges out of and into each of keys as they stood at at (zero is now), in the scope of project.
func (s *Store) KVEdges(ctx context.Context, project string, keys []string, at time.Time) (out, in map[string][]Edge, err error) {
	out, in = map[string][]Edge{}, map[string][]Edge{}
	if len(keys) == 0 {
		return out, in, nil
	}
	if project, err = s.ResolveProject(ctx, project); err != nil {
		return nil, nil, err
	}
	links, err := s.liveLinks(ctx, project, `s IN (%s) OR o IN (%s)`, keys, at)
	if err != nil {
		return nil, nil, err
	}
	labels := s.labelsFor(project)
	for _, l := range links {
		if slices.Contains(keys, l.S) {
			oproject, err := labels.of(ctx, l.OProject)
			if err != nil {
				return nil, nil, err
			}
			out[l.S] = append(out[l.S], Edge{P: l.P, O: l.O, By: l.By, OProject: oproject})
		}
		// a link that names its object's project points at that project's key, not at this scope's key of the name
		if slices.Contains(keys, l.O) && l.OProject == "" {
			in[l.O] = append(in[l.O], Edge{S: l.S, P: l.P, By: l.By})
		}
	}
	// a problem's solution first among a key's out-edges; the rest stay in (p, o) order
	for k := range out {
		slices.SortStableFunc(out[k], func(a, b Edge) int { return cmp.Compare(kvPredRank(a.P), kvPredRank(b.P)) })
	}
	return out, in, nil
}

// KVLinkedTo returns, sorted, the subjects of the links into o standing at at (zero is now), in the scope of project.
func (s *Store) KVLinkedTo(ctx context.Context, project, o string, at time.Time) ([]string, error) {
	return s.KVLinked(ctx, KVLinkedIn{Project: project, O: o, At: at})
}

// KVLinkedIn names the object whose subjects KVLinked returns: O in the project OProject (empty: the reader's own scope,
// as KVLinkedTo), the links read in the scope of Project as they stood at At (zero is now).
type KVLinkedIn struct {
	Project, O, OProject string
	At                   time.Time
}

// KVLinked returns, sorted, the subjects of the links into in.O standing at in.At, in the scope of in.Project, whose object
// lives in in.OProject: resolved as a link's o_project is, so naming the reader's own project is the same as naming none.
func (s *Store) KVLinked(ctx context.Context, in KVLinkedIn) ([]string, error) {
	project, err := s.ResolveProject(ctx, in.Project)
	if err != nil {
		return nil, err
	}
	want, err := s.objectProject(ctx, s.labelsFor(project), colOf(project), Link{O: in.O, OProject: in.OProject}, false)
	if err != nil {
		return nil, err
	}
	links, err := s.liveLinks(ctx, project, `o IN (%s)`, []string{in.O}, in.At)
	if err != nil {
		return nil, err
	}
	var subj []string
	for _, l := range links {
		if l.OProject == want {
			subj = append(subj, l.S)
		}
	}
	slices.Sort(subj)
	return slices.Compact(subj), nil
}

// KVSupersededBy returns, for each of names that is the object of a live supersedes link as links stood at at (zero is
// now), the sorted subjects of those links, in the scope of project: the newer keys that replaced it. Names are read in
// parts, so a wide walk does not pass SQLite's bound on variables.
func (s *Store) KVSupersededBy(ctx context.Context, project string, names []string, at time.Time) (map[string][]string, error) {
	out := map[string][]string{}
	if len(names) == 0 {
		return out, nil
	}
	project, err := s.ResolveProject(ctx, project)
	if err != nil {
		return nil, err
	}
	for part := range slices.Chunk(names, 400) {
		links, err := s.liveLinks(ctx, project, `p = '`+KVSupersedes+`' AND o IN (%s)`, part, at)
		if err != nil {
			return nil, err
		}
		for _, l := range links {
			if l.OProject != "" { // a link into another project's key does not make this scope's key of the name old
				continue
			}
			out[l.O] = append(out[l.O], l.S)
		}
	}
	for k, v := range out {
		slices.Sort(v)
		out[k] = slices.Compact(v)
	}
	return out, nil
}
