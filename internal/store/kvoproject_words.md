# kv_link o_project: words before code (task/tunnel-B)

Intent: a link may name the project its object lives in (o_project), so kv_read follow from project B reaches a note
of project A, read-only. Absent o_project: every stored row, SQL result and JSON byte as before.

Invariants
- An edge's identity is (s, p, o, o_project) in its scope (project column). Same (s, p, o) with and without o_project
  are two edges.
- o_project is stored as the project KEY (ResolveProject), never an alias; '' means "the object is read in the reader's
  own scope", as every row before this change.
- A link with o_project set never matches a key of the reading scope on its object side: B's rule/a is not A's rule/a.

PROMISE (what a caller may believe on success)
- kv_link add {s, p, o, o_project: X}: X named one project, not "*", not global; the row holds X's key, or '' when X is
  the subject's own scope (same edge as without o_project; stored '' so one edge never has two identities).
- kv_read follow 1 of s: its out-edge carries o_project (the project's label: first alias, else short key).
- kv_read follow 2+ from s's project: the object is reached with its head read in X's own+global scope, Project = label.
- linked_to o + linked_to_project X: the subjects whose live link points at o in X; without linked_to_project only links
  whose o_project is '' (as before).

DEFERRED on purpose
- Walking on from a cross-project reached key into A's own links: reached, not walked on (one scope per walk level keeps
  levelLinks one query; a per-project frontier is a second mechanism).
- The in-direction (from A, links stored in other projects whose o_project = A): it needs the subject side in the reader's
  scope and the object side in every project naming it, two scopes in one liveLinks query, and the pick of liveLinks
  belongs to another agent's change now.
- superseded_by of a cross-project reached key: it would be read in B's scope, which is wrong; it is left unset.
- The CLI `chatlog kv link` gets no flag (single edge from a shell; the MCP/api carry the field).

Compatibility (an older binary on the same file)
- An older binary does not know o_project: it reads a cross link as a local (s, p, o) link of its scope, in-edges
  included (B's rule/a would show an in-edge that is A's), and a walk there reaches B's key of that name, if any.
- Its delete of (s, p, o) writes a tombstone with o_project '' (the column default): it cancels the plain edge only,
  never the cross edge, which stays live for this binary; remove a cross link with a binary that knows o_project.

Code in plain English
Write (kvLink):
1. Resolve the project of the write (writeScope) as before.
2. For each add and del link, copy it; if its o_project is empty keep the copy unchanged.
3. Else: if the object starts with global/, refuse (the global notes are named by the prefix, not by o_project); if the
   object is no key in shape (KVKeyShape: a pointer such as chat:12 or repo@sha), refuse: a pointer lives in no project.
4. Resolve o_project with ResolveProject; an error returns.
5. If the result is "*", refuse: a link names one project.
6. If the result is "global", refuse with the hint: write the object as global/<o>.
7. If the result equals the subject's scope column (scoped(project, s)), store '' (the subject's own project).
8. Else, on an add only: if the key names no project the store knows (no alias key, no note's project, no exchange's
   pkey), refuse, naming the name and `chatlog project ls` (ResolveProject takes an unknown word for a new project, so a
   typo would link into an empty one); a delete whose name names no project now finds the live edge by its label
   (projectpath_words.md, PROMISE), so a link written wrong can be removed. Store the key.
9. The shape check, "both added and deleted" check (now also comparing OProject, and naming o_project when set), the
   live-subject check run on the copies.
10. The "is it new" query and liveBy match o_project = copy's OProject besides s, p, o, project.
11. INSERT writes the o_project column; New keeps the link as the caller wrote it.
Read (liveLinks):
12. last groups by s, p, o, o_project, project; the pick compares o_project too; SELECT returns k.o_project;
    order adds k.o_project after k.o; the one-per-edge skip compares OProject too.
KVEdges:
13. An out-edge of s carries OProject as the label of the stored key (cached per call); '' stays ''.
14. An in-edge into o counts only when the link's OProject is '' (a cross link's object is another project's key).
KVLinkedTo (KVLinked with KVLinkedIn{Project, O, OProject, At}):
15. OProject '' -> keep links whose OProject is ''; else resolve it as in steps 4-7 (subject scope = the read's project
    column) and keep links whose OProject equals the resolved key ('' when it is the reader's own).
KVSupersededBy: 16. keep only links whose OProject is '' (as before for every old row).
KVWalk:
17. Every end is (project, key); project '' is the walk's own scope. seen and via are keyed by the pair.
18. For each level link: the object end is far when the subject is near: its project is the link's OProject.
19. The subject end is far only when the object is near AND the link's OProject is '' (a cross link does not touch
    this scope's key of that name).
20. Heads are read per end project: '' in the walk's scope, else in that project (KVReadFull with that key).
21. A cross end that is a key: Reached{Key, Head, Depth, Via (Inverse as before), Project: label}; not added to next.
22. A cross end that is no key: an Object (when asked) with Project set; never walked on, as every object.
api kvReadWalk: 23. names for KVSupersededBy skip reached ends with Project != ''; their SupersededBy stays unset.

Since task/tunnel-F (projectpath_words.md): o_project may be a path (`deployments/etar_lt`, `../deployments`), stored
`<key>` or `<key>/<sub>`; an unknown path is refused listing the known ones; every label above is projectLabel (the path,
else the first alias, else the short key).
