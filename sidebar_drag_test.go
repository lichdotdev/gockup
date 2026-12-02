package gockup

import (
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/lichdotdev/gockup/dsl"
)

func TestDrop(t *testing.T) {
	items := []dsl.Decl{{Name: "A", Group: "G"}, {Name: "B", Group: "G"}, {Name: "C"}}
	targets := []dragTarget{
		{group: "G", y0: 0, y1: 10},
		{item: "A", group: "G", y0: 10, y1: 20},
		{item: "B", group: "G", y0: 20, y1: 30},
		{group: "", y0: 40, y1: 50}, // Ungrouped, after B's layers
		{item: "C", y0: 50, y1: 60},
	}
	for _, c := range []struct {
		item, group string
		y, to, line int
		ok          bool
	}{
		{"A", "", 12, 0, 0, false},  // on itself
		{"A", "G", 26, 1, 30, true}, // below B
		{"A", "G", 35, 1, 30, true}, // on B's layers: after B
		{"A", "", 56, 2, 60, true},  // below C, out of G
		{"C", "G", 5, 0, 10, true},  // on G's head: first in G
		{"C", "G", 22, 1, 20, true}, // above B
		{"B", "G", 26, 0, 0, false}, // below itself
		{"B", "G", 18, 0, 0, false}, // below A, where it is
		{"C", "", 45, 0, 0, false},  // on its own group's head, already first
	} {
		group, to, line, ok := drop(targets, items, c.item, c.y)
		if ok != c.ok || ok && (group != c.group || to != c.to || line != c.line) {
			t.Errorf("drop %s at %d = %q %d line %d %v, want %q %d line %d %v", c.item, c.y, group, to, line, ok, c.group, c.to, c.line, c.ok)
		}
	}
}

func TestDraggingARowReordersIt(t *testing.T) {
	s := newNoteStudio(t,
		dsl.Decl{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`},
		dsl.Decl{Kind: dsl.ScreenDecl, Name: "C", Text: `screen "C" { Spacer }`},
	)
	l := s.a.dragListOf("screen")
	if len(l.targets) == 0 {
		t.Fatal("the screens' rows are no DragList")
	}
	// find C's row: the list's targets are in its own pixels
	var at f32.Point
	const belowBackLink = 60 // a click on the link leaves the project
	for y := float32(belowBackLink); y < 800 && at == (f32.Point{}); y += 2 {
		p := f32.Pt(180, y) // right of the tabs
		s.send(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: p})
		if l.pressed == "C" {
			at = p
		}
		s.send(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: p})
		// a click on the search field opens the search over the rows
		s.a.act("dialog-close")
	}
	if at == (f32.Point{}) {
		t.Fatal("no press reached C's row")
	}
	// two clicks on a row in a row rename it
	s.a.act("rename-cancel")
	s.frame()
	rowH := float32(l.targets[2].y0 - l.targets[1].y0)
	s.send(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at.Sub(f32.Pt(0, rowH))},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at.Sub(f32.Pt(0, 2*rowH))},
	)
	if !l.drag || !strings.Contains(s.a.projectScreen(), `Drag item="C"`) {
		t.Fatalf("not dragging C: %+v", l)
	}
	s.send(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at.Sub(f32.Pt(0, 2*rowH))})
	decls, err := s.a.db.Decls("P")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range decls {
		if d.Kind == dsl.ScreenDecl {
			got = append(got, d.Name)
		}
	}
	if strings.Join(got, " ") != "C A B" {
		t.Errorf("screens after dragging C over A: %v", got)
	}
}
