package gockup

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/lichdotdev/gockup/dsl"
)

func TestAlignPlaces(t *testing.T) {
	items := []alignItem{
		{"A", 0, 10, 100, 200},
		{"B", 300, 0, 50, 100},
		{"C", 150, 40, 100, 100},
	}
	for _, c := range []struct {
		how  string
		want map[string][2]float32
	}{
		{"left", map[string][2]float32{"A": {0, 10}, "B": {0, 0}, "C": {0, 40}}},
		{"right", map[string][2]float32{"A": {250, 10}, "B": {300, 0}, "C": {250, 40}}},
		{"hcenter", map[string][2]float32{"A": {125, 10}, "B": {150, 0}, "C": {125, 40}}},
		{"top", map[string][2]float32{"A": {0, 0}, "B": {300, 0}, "C": {150, 0}}},
		{"bottom", map[string][2]float32{"A": {0, 10}, "B": {300, 110}, "C": {150, 110}}},
		{"vcenter", map[string][2]float32{"A": {0, 5}, "B": {300, 55}, "C": {150, 55}}},
		// 350 across, 250 of frames: two gaps of 50, left to right A, C, B
		{"dist-h", map[string][2]float32{"A": {0, 10}, "C": {150, 40}, "B": {300, 0}}},
	} {
		if got := alignPlaces(items, c.how); !maps.Equal(got, c.want) {
			t.Errorf("%s = %v, want %v", c.how, got, c.want)
		}
	}
	uneven := []alignItem{{"A", 0, 0, 10, 10}, {"B", 0, 100, 10, 30}, {"C", 0, 30, 10, 10}}
	if got := alignPlaces(uneven, "dist-v"); got["C"] != [2]float32{0, 50} {
		t.Errorf("dist-v puts C at %v, want 50 down: 40 between each", got["C"])
	}
}

func TestPickingFramesOnTheBoard(t *testing.T) {
	s := newNoteStudio(t,
		dsl.Decl{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" width=360 height=640 { Spacer }`},
		dsl.Decl{Kind: dsl.ScreenDecl, Name: "C", Text: `screen "C" width=360 height=640 { Spacer }`},
	)
	s.a.act("sel:screen:A")
	s.frame()
	s.frame()
	inside := func(name string) f32.Point {
		for _, f := range s.a.board.frames {
			if f.name == name {
				return f32.Pt(float32(f.rect.Min.X+20), float32(f.rect.Min.Y+60))
			}
		}
		t.Fatalf("no frame %s", name)
		return f32.Point{}
	}
	shiftClick := func(at f32.Point) {
		s.send(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at, Modifiers: key.ModShift},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at, Modifiers: key.ModShift},
		)
	}
	shiftClick(inside("B"))
	if !slices.Equal(s.a.picked, []string{"A", "B"}) || s.a.selName != "B" {
		t.Fatalf("after Shift+click on B: picked %v, selected %q", s.a.picked, s.a.selName)
	}
	if src := s.a.projectScreen(); !strings.Contains(src, `AlignBar count="2 screens"`) || !strings.Contains(src, `Crumb text="2 screens"`) {
		t.Errorf("no align bar or crumb for two screens")
	}
	shiftClick(inside("B"))
	if s.a.picked != nil || s.a.selName != "A" {
		t.Fatalf("after a second Shift+click on B: picked %v, selected %q", s.a.picked, s.a.selName)
	}

	// a box from the bare board's corner over every frame
	var far f32.Point
	for _, f := range s.a.board.frames {
		far = f32.Pt(max(far.X, float32(f.rect.Max.X)), max(far.Y, float32(f.rect.Max.Y)))
	}
	corner := f32.Pt(float32(s.a.sidebarSpan())+20, far.Y+10)
	s.send(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: corner},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(far.X-5, 120)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(far.X-5, 120)},
	)
	if len(s.a.picked) != 3 {
		t.Fatalf("the box picked %v, want the three frames", s.a.picked)
	}

	// dragging one moves the three, one change
	before := map[string]f32.Point{}
	for _, f := range s.a.board.frames {
		before[f.name] = f.place
	}
	from := inside("B") // C is past the window's edge
	to := from.Add(f32.Pt(40, 30))
	s.send(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: from},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: to},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: to},
	)
	s.frame()
	places, err := s.a.db.Places("P")
	if err != nil {
		t.Fatal(err)
	}
	k := 1 / (s.a.board.zoom * 1) // the test window has 1px a dp
	for name, p := range before {
		want := p.Add(f32.Pt(40, 30).Mul(k))
		if got := places[name]; abs(got[0]-want.X) > 0.5 || abs(got[1]-want.Y) > 0.5 {
			t.Errorf("%s at %v after the drag, want %v", name, got, want)
		}
	}
	if len(s.a.picked) != 3 {
		t.Errorf("the drag dropped the picks: %v", s.a.picked)
	}

	s.a.act("align:top")
	places, _ = s.a.db.Places("P")
	if places["A"][1] != places["B"][1] || places["B"][1] != places["C"][1] {
		t.Errorf("not aligned to the top: %v", places)
	}
	s.a.escape()
	if s.a.picked != nil {
		t.Errorf("Esc kept the picks: %v", s.a.picked)
	}
}
