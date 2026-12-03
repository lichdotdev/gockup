package gockup

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/lichdotdev/gockup/dsl"
)

func TestPresenting(t *testing.T) {
	s := newNoteStudio(t,
		dsl.Decl{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" width=360 height=640 { Box goto="A" { Spacer } }`},
		dsl.Decl{Kind: dsl.ScreenDecl, Name: "C", Text: `screen "C" width=360 height=640 { Spacer }`},
	)
	s.a.act("sel:screen:A")
	s.a.act("present")
	if s.a.presenting != "A" || !strings.Contains(s.a.presentScreen(), `Text text="1 / 3"`) {
		t.Fatalf("present: presenting %q", s.a.presenting)
	}
	s.a.act("present-prev")
	if s.a.presenting != "A" {
		t.Errorf("before the first: presenting %q", s.a.presenting)
	}
	s.a.act("present-next")
	s.a.act("present-next")
	s.a.act("present-next")
	if s.a.presenting != "C" {
		t.Errorf("past the last: presenting %q, want C", s.a.presenting)
	}
	// a goto in the presented screen presents its target
	s.a.act("present-prev")
	s.a.sess.Goto("A")
	if s.a.presenting != "A" {
		t.Errorf("goto from B: presenting %q, want A", s.a.presenting)
	}
	s.a.act("present-next")
	s.a.escape()
	if s.a.presenting != "" || s.a.selName != "B" {
		t.Errorf("Esc: presenting %q, selected %q; want the board, B selected", s.a.presenting, s.a.selName)
	}
	s.frame()
}

// A screen as light as the window's ground still shows where it ends in the
// light theme, presented or tried.
func TestAScreenAloneHasAnEdgeInTheLight(t *testing.T) {
	// what the eye takes for a line, in levels of a color's channel
	const seen = 8
	t.Cleanup(func() { applyTheme(false) })
	reg := NewRegistry()
	reg.Background = color.NRGBA{R: 0xfa, G: 0xf7, B: 0xf1, A: 0xff}
	s := newStudioDrawing(t, reg, dsl.Decl{Kind: dsl.JourneyDecl, Name: "Look", Text: `journey "Look" from="A"`})
	s.a.setTheme(true)
	s.act("sel:screen:A")
	for _, c := range []struct {
		action string
		left   int
	}{{"present", 0}, {"try:Look", s.a.sidebarSpan()}} {
		s.act(c.action)
		window := *s.a.view
		window.Width, window.Height = 1200, 800
		img, err := s.a.uiSess.render(&window, 1)
		if err != nil {
			t.Fatal(err)
		}
		x, y := c.left+(1200-c.left-360)/2, (800-640)/2
		if got := img.RGBAAt(x+180, y+320); got != color.RGBA(reg.Background) {
			t.Fatalf("%s: the middle of the screen is %v", c.action, got)
		}
		ground := img.RGBAAt(x-20, y+320)
		for side, at := range map[string][2]image.Point{
			"left":   {{X: x, Y: y + 320}, {X: 1}},
			"right":  {{X: x + 360, Y: y + 320}, {X: 1}},
			"top":    {{X: x + 180, Y: y}, {Y: 1}},
			"bottom": {{X: x + 180, Y: y + 640}, {Y: 1}},
		} {
			most := 0
			for d := -2; d <= 2; d++ {
				p := img.RGBAAt(at[0].X+d*at[1].X, at[0].Y+d*at[1].Y)
				most = max(most, min(int(ground.B), int(reg.Background.B))-int(p.B))
			}
			if most < seen {
				t.Errorf("%s: the %s edge is %d levels from the ground, want %d", c.action, side, most, seen)
			}
		}
	}
}
