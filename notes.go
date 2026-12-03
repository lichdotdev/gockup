package gockup

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/lichdotdev/gockup/dsl"
	"github.com/lichdotdev/gockup/store"
)

// notesOn names the notes pinned to screen.
func notesOn(decls []dsl.Decl, screen string) []string {
	var names []string
	for _, d := range decls {
		if d.Kind != dsl.NoteDecl {
			continue
		}
		if f, err := dsl.Parse(d.Text); err == nil && len(f.Notes) == 1 && f.Notes[0].On == screen {
			names = append(names, d.Name)
		}
	}
	return names
}

// deleteScreen deletes a screen with the notes pinned to it, refused when
// the rest of the project needs the screen.
func deleteScreen(r *Registry, db *store.DB, project string, decls []dsl.Decl, assets map[string][]byte, screen string, notes []string) error {
	var rest []dsl.Decl
	for _, d := range decls {
		gone := d.Kind == dsl.ScreenDecl && d.Name == screen || d.Kind == dsl.NoteDecl && slices.Contains(notes, d.Name)
		if !gone {
			rest = append(rest, d)
		}
	}
	if _, err := r.checkDecls(rest, assets); err != nil {
		return fmt.Errorf("not deleted, the rest of the project needs it: %w", err)
	}
	return db.DeleteScreen(project, screen, notes)
}

// stampNote adds who wrote a note and when to its source, unless it says.
func stampNote(src, by string, at time.Time) string {
	f, err := dsl.Parse(src)
	if err != nil || len(f.Notes) != 1 {
		return src
	}
	if f.Notes[0].By == "" {
		src += " by=" + strconv.Quote(by)
	}
	if f.Notes[0].Date == "" {
		src += " date=" + strconv.Quote(at.Format(time.DateOnly))
	}
	return src
}

// noteSource writes a note's declaration.
func noteSource(n dsl.Note) string {
	src := "note " + strconv.Quote(n.Name)
	if n.On != "" {
		src += " on=" + strconv.Quote(n.On)
	}
	src += fmt.Sprintf(" status=%s x=%g y=%g", n.Status, math.Round(n.X), math.Round(n.Y))
	if n.By != "" {
		src += " by=" + strconv.Quote(n.By)
	}
	if n.Date != "" {
		src += " date=" + strconv.Quote(n.Date)
	}
	return src + " text=" + strconv.Quote(n.Text)
}

// newNoteName is the first "Note N" no note of decls has.
func newNoteName(decls []dsl.Decl) string {
	for i := 1; ; i++ {
		name := fmt.Sprintf("Note %d", i)
		if findDecl(decls, dsl.NoteDecl, name) < 0 {
			return name
		}
	}
}

// writeNotes writes what the board did to the notes: one written, moved or
// deleted. It reports whether anything changed.
func (a *studio) writeNotes() bool {
	b := &a.board
	saved, moved, deleted := b.noteSaved, b.noteMoved, b.noteDeleted
	b.noteSaved, b.noteMoved, b.noteDeleted = nil, nil, ""
	if saved != nil || moved != nil || deleted != "" {
		a.catchUp()
	}
	var err error
	switch {
	case saved != nil:
		err = a.saveNote(*saved)
	case moved != nil:
		err = a.changeNote(moved.name, func(n *dsl.Note) { n.On, n.X, n.Y = moved.on, float64(moved.at.X), float64(moved.at.Y) })
	case deleted != "":
		err = a.db.Delete(a.project, dsl.NoteDecl, deleted)
	default:
		return false
	}
	if err != nil {
		a.status = err.Error()
	}
	a.toast = nil
	a.refresh()
	return true
}

// saveNote writes a note from its field: a new one by the user today, an
// empty one dropped, or deleted when it was written before.
func (a *studio) saveNote(d noteDraft) error {
	if d.name != "" {
		if d.text == "" {
			return a.db.Delete(a.project, dsl.NoteDecl, d.name)
		}
		return a.changeNote(d.name, func(n *dsl.Note) { n.Status, n.Text = d.status, d.text })
	}
	if d.text == "" {
		return nil
	}
	n := dsl.Note{Name: newNoteName(a.decls), On: d.on, Status: d.status, X: float64(d.at.X), Y: float64(d.at.Y), By: "user", Date: time.Now().Format(time.DateOnly), Text: d.text}
	return a.putNote(n)
}

// changeNote rewrites the note named name with change applied.
func (a *studio) changeNote(name string, change func(*dsl.Note)) error {
	i := findDecl(a.decls, dsl.NoteDecl, name)
	if i < 0 {
		return fmt.Errorf("no note %q", name)
	}
	f, err := dsl.Parse(a.decls[i].Text)
	if err != nil {
		return err
	}
	n := *f.Notes[0]
	change(&n)
	return a.putNote(n)
}

func (a *studio) putNote(n dsl.Note) error {
	d := dsl.Decl{Kind: dsl.NoteDecl, Name: n.Name, Text: noteSource(n)}
	next := slices.Clone(a.decls)
	if i := findDecl(next, d.Kind, d.Name); i >= 0 {
		next[i] = d
	} else {
		next = append(next, d)
	}
	if _, err := a.reg.checkDecls(next, a.assets); err != nil {
		return fmt.Errorf("note not written: %w", err)
	}
	return a.db.Put(a.project, "", d)
}
