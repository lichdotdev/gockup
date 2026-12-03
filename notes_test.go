package gockup

import (
	"image"
	"math"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

// noteStudio is the app on a project of one screen A, with a router to click
// and type in it.
type noteStudio struct {
	t      *testing.T
	a      *studio
	router input.Router
}

func newNoteStudio(t *testing.T, decls ...dsl.Decl) *noteStudio {
	return newStudioDrawing(t, NewRegistry(), decls...)
}

func newStudioDrawing(t *testing.T, reg *Registry, decls ...dsl.Decl) *noteStudio {
	db := testDB(t)
	all := append([]dsl.Decl{{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" width=360 height=640 { Spacer }`}}, decls...)
	if err := db.Replace("P", all, nil); err != nil {
		t.Fatal(err)
	}
	s := &noteStudio{t: t, a: newStudio(single(reg), db, func() {})}
	s.a.act("open:P")
	s.frame()
	s.frame()
	return s
}

func (s *noteStudio) frame() {
	// as the window: a snapshot's layout waits for it
	s.a.mu.Lock()
	defer s.a.mu.Unlock()
	ops := new(op.Ops)
	s.a.uiSess.Layout(layout.Context{Ops: ops, Source: s.router.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1200, 800))}, s.a.view)
	s.router.Frame(ops)
}

func (s *noteStudio) send(evs ...event.Event) {
	for _, e := range evs {
		s.router.Queue(e)
		s.frame()
	}
}

func (s *noteStudio) click(at f32.Point) {
	s.send(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
	)
}

// frameA is a point inside frame A, below its title.
func (s *noteStudio) frameA() f32.Point {
	r := s.a.board.frames[0].rect
	return f32.Pt(float32(r.Min.X+40), float32(r.Min.Y+80))
}

func (s *noteStudio) notes() []dsl.Decl {
	decls, err := s.a.db.Decls("P")
	if err != nil {
		s.t.Fatal(err)
	}
	var out []dsl.Decl
	for _, d := range decls {
		if d.Kind == dsl.NoteDecl {
			out = append(out, d)
		}
	}
	return out
}

func TestANoteWrittenWithTheNoteTool(t *testing.T) {
	s := newNoteStudio(t)
	s.a.act("tool:note")
	s.click(s.frameA())
	if s.a.board.edit == nil || s.a.board.edit.on != "A" {
		t.Fatalf("a click with Note on A opened %+v", s.a.board.edit)
	}
	if s.a.board.tool != toolMove {
		t.Error("the tool stays Note after placing one")
	}
	s.frame()
	s.send(key.EditEvent{Text: "Terms stay: legal asked"})
	s.click(f32.Pt(1150, 700))
	notes := s.notes()
	if len(notes) != 1 {
		t.Fatalf("notes = %v", notes)
	}
	f, err := dsl.Parse(notes[0].Text)
	if err != nil {
		t.Fatal(err)
	}
	n := f.Notes[0]
	if n.On != "A" || n.Text != "Terms stay: legal asked" || n.By != "user" || n.Date == "" || n.Status != dsl.NoteTodo {
		t.Errorf("note = %+v", n)
	}
	// a note's place is written in whole dp
	if want := s.a.board.toBoard(s.frameA(), 1).Sub(s.a.board.frames[0].place); n.X != math.Round(float64(want.X)) || n.Y != math.Round(float64(want.Y)) {
		t.Errorf("note at (%g, %g), want %v from A's corner", n.X, n.Y, want)
	}
}

func TestEscDropsANewNote(t *testing.T) {
	s := newNoteStudio(t)
	s.a.act("tool:note")
	s.click(f32.Pt(1150, 700))
	s.send(key.EditEvent{Text: "never mind"})
	s.send(key.Event{Name: key.NameEscape, State: key.Press})
	s.click(f32.Pt(1150, 650))
	if s.a.board.edit != nil || len(s.notes()) != 0 {
		t.Errorf("after Esc: editing %v, notes %v", s.a.board.edit, s.notes())
	}
}

func TestDraggingANoteOntoAFramePinsIt(t *testing.T) {
	s := newNoteStudio(t, dsl.Decl{Kind: dsl.NoteDecl, Name: "N", Text: `note "N" x=2000 y=0 text="free"`})
	s.a.board.zoom, s.a.board.offset = 0.3, f32.Pt(300, 100)
	s.frame()
	if len(s.a.board.notes) != 1 {
		t.Fatalf("notes on the board: %v", s.a.board.notes)
	}
	from := layout.FPt(s.a.board.notes[0].rect.Min).Add(f32.Pt(10, 10))
	to := s.frameA()
	s.send(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: from},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: to},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: to},
	)
	notes := s.notes()
	if len(notes) != 1 || !strings.Contains(notes[0].Text, `on="A"`) {
		t.Errorf("dropped on A: %v", notes)
	}
}

func TestDeleteDeletesTheSelectedNote(t *testing.T) {
	s := newNoteStudio(t, dsl.Decl{Kind: dsl.NoteDecl, Name: "N", Text: `note "N" on="A" x=20 y=20 text="pinned"`})
	if len(s.a.board.notes) != 1 {
		t.Fatalf("notes on the board: %v", s.a.board.notes)
	}
	s.click(layout.FPt(s.a.board.notes[0].rect.Min).Add(f32.Pt(10, 10)))
	s.send(key.Event{Name: key.NameDeleteBackward, State: key.Press})
	if len(s.notes()) != 0 {
		t.Errorf("notes after Delete: %v", s.notes())
	}
}

func TestATitleShowsItsNotesMostOpenStatus(t *testing.T) {
	notes := []*dsl.Note{
		{On: "A", Status: dsl.NoteDecided}, {On: "A", Status: dsl.NoteDoing}, {On: "A", Status: dsl.NoteTodo},
		{On: "B", Status: dsl.NoteDecided}, {Status: dsl.NoteDoing},
	}
	got := noteStatuses(notes)
	if got["A"] != dsl.NoteDoing || got["B"] != dsl.NoteDecided || len(got) != 2 {
		t.Errorf("statuses = %v", got)
	}
}

// The board's context comes with its whole size as the minimum: the status
// measured that wide and never fit beside a title.
func TestATitleStatusFitsBesideItsTitle(t *testing.T) {
	ops := new(op.Ops)
	gtx := layout.Context{Ops: ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1200, 800))}
	if !layoutTitleStatus(gtx, material.NewTheme(), dsl.NoteDoing, image.Pt(20, 30), 200) {
		t.Error("no status drawn in 200px of room")
	}
}
