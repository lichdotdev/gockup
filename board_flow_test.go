package gockup

import (
	"image"
	"testing"

	"gioui.org/f32"
)

func TestCrosses(t *testing.T) {
	r := image.Rect(10, 10, 20, 20)
	for _, c := range []struct {
		a, b f32.Point
		want bool
	}{
		{f32.Pt(0, 15), f32.Pt(30, 15), true},  // through
		{f32.Pt(0, 0), f32.Pt(11, 11), true},   // into a corner
		{f32.Pt(0, 21), f32.Pt(21, 0), true},   // across a corner, by a hair
		{f32.Pt(0, 19), f32.Pt(9, 19), false},  // short of it
		{f32.Pt(0, 10), f32.Pt(30, 10), false}, // along its edge
		{f32.Pt(0, 0), f32.Pt(30, 0), false},   // past it
	} {
		if got := crosses(c.a, c.b, r); got != c.want {
			t.Errorf("crosses %v–%v = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestFlowArrowsGoFromEdgeToEdge(t *testing.T) {
	f, _, err := NewRegistry().LoadSource(`
fragment ToC { Box goto="C" { Spacer } }
screen "A" { Box goto="B" { Box goto="B" { ToC } } }
screen "B" { Box goto="A" { Box goto="B" { Box goto="Nowhere" { Spacer } } } }
screen "C" { Spacer }
`, "flow.gockup")
	if err != nil {
		t.Fatal(err)
	}
	rects := []image.Rectangle{
		image.Rect(0, 0, 100, 200),   // A
		image.Rect(200, 0, 300, 200), // B, right of A
		image.Rect(0, 300, 100, 500), // C, under A
	}
	got := flowArrows(f.Screens, rects, "C", 0)
	want := []flowArrow{
		{from: f32.Pt(100, 100), to: f32.Pt(200, 100)},          // A → B, once
		{from: f32.Pt(50, 200), to: f32.Pt(50, 300), lit: true}, // A → C, through a component; the selected
		{from: f32.Pt(200, 100), to: f32.Pt(100, 100)},          // B → A; not to itself
	}
	if len(got) != len(want) {
		t.Fatalf("arrows %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("arrow %d = %v, want %v", i, got[i], want[i])
		}
	}
	overlapping := []image.Rectangle{rects[0], image.Rect(50, 0, 150, 200), rects[2]}
	for _, a := range flowArrows(f.Screens, overlapping, "", 0) {
		if a.from == f32.Pt(100, 100) || a.to == f32.Pt(100, 100) {
			t.Errorf("an arrow between overlapping frames: %v", a)
		}
	}

	// two screens leading to each other: side by side, apart
	paired := flowArrows(f.Screens, rects, "", 4)
	if paired[0].from != f32.Pt(100, 104) || paired[2].from != f32.Pt(200, 96) {
		t.Errorf("A → B from %v, B → A from %v: want them 4 apart, each on its own side", paired[0].from, paired[2].from)
	}
	// C in the way from A to B: over the top
	inTheWay := []image.Rectangle{rects[0], image.Rect(400, 0, 500, 200), image.Rect(200, 0, 300, 200)}
	if a := flowArrows(f.Screens, inTheWay, "", 0)[0]; !a.arc || a.from != f32.Pt(50, 0) || a.to != f32.Pt(450, 0) || a.c1.Y >= 0 {
		t.Errorf("A → B past C = %+v, want an arc from A's top to B's", a)
	}
	if b := flowArrows(f.Screens, inTheWay, "", 0)[2]; !b.arc || b.from != f32.Pt(450, 200) || b.to != f32.Pt(50, 200) || b.c1.Y <= 200 {
		t.Errorf("B → A past C = %+v, want an arc from B's bottom to A's", b)
	}
}

func TestNavigationShowsOnlyFromTheSelectedScreen(t *testing.T) {
	f, _, err := NewRegistry().LoadSource(`
fragment Nav { Box goto="Home" { Spacer } }
screen "Home" { Box goto="A" { Spacer } }
screen "A" { Box goto="B" { Nav } }
screen "B" { Nav }
screen "C" { Nav }
screen "D" { Nav }
`, "nav.gockup")
	if err != nil {
		t.Fatal(err)
	}
	var rects []image.Rectangle
	for i := range f.Screens {
		rects = append(rects, image.Rect(i*200, 0, i*200+100, 100))
	}
	for _, c := range []struct {
		selected   string
		lit, plain int
	}{
		{"", 0, 2},     // Home → A, A → B
		{"C", 1, 2},    // and C → Home
		{"Home", 1, 1}, // Home → A, not the four that lead to Home
		{"A", 3, 0},    // Home → A, A → B, A → Home
	} {
		lit, plain := 0, 0
		for _, a := range flowArrows(f.Screens, rects, c.selected, 0) {
			if a.lit {
				lit++
			} else {
				plain++
			}
		}
		if lit != c.lit || plain != c.plain {
			t.Errorf("%q selected: %d lit arrows and %d others, want %d and %d", c.selected, lit, plain, c.lit, c.plain)
		}
	}
	if got := len(flowArrows(f.Screens[:4], rects[:4], "", 0)); got != 5 {
		t.Errorf("three screens leading to Home: %d arrows, want all 5", got)
	}
}
