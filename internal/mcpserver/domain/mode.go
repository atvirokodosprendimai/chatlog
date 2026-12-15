// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

// Row is one row of a kv read: the label of the project it came from and its value. A row does not say over the wire
// whether it is the session project's own or a used project's, only the label it carries.
type Row struct {
	Project, Value string
}

// OwnRowIn is the rows of a read and the label of the global project.
type OwnRowIn struct {
	Rows          []Row
	GlobalProject string
}

// OwnRowOut is the value of the first row that is not the global one (Found false: none).
type OwnRowOut struct {
	Value string
	Found bool
}

// OwnRow finds the project's own row in a plain read: any row that is not of the global project.
func OwnRow(in OwnRowIn) OwnRowOut {
	for _, r := range in.Rows {
		if r.Project != in.GlobalProject {
			return OwnRowOut{Value: r.Value, Found: true}
		}
	}
	return OwnRowOut{}
}

// PickModeIn is the mode note's two reads: Plain (the own row, else the global row) and WithUses (the used projects'
// rows added).
type PickModeIn struct {
	Plain, WithUses []Row
	GlobalProject   string
}

// PickModeOut is the mode note's value, "" when no read has it.
type PickModeOut struct {
	Value string
}

// PickMode picks the mode note's value: the own row of the plain read, else the first used project's row (the own row
// of the read with uses), else the global row of the plain read, else "".
func PickMode(in PickModeIn) PickModeOut {
	if o := OwnRow(OwnRowIn{Rows: in.Plain, GlobalProject: in.GlobalProject}); o.Found {
		return PickModeOut{Value: o.Value}
	}
	if o := OwnRow(OwnRowIn{Rows: in.WithUses, GlobalProject: in.GlobalProject}); o.Found {
		return PickModeOut{Value: o.Value}
	}
	for _, r := range in.Plain {
		if r.Project == in.GlobalProject {
			return PickModeOut{Value: r.Value}
		}
	}
	return PickModeOut{}
}
