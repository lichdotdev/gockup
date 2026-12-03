package gockup

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// The top bar is against the window's edge: a tip over its buttons is cut.
func TestTopBarTipsOpenBelowIt(t *testing.T) {
	s := newJourneyStudio(t)
	s.act("sel:screen:Login")
	hovered := func() *tipState {
		for _, e := range s.a.uiSess.state[s.a.view.Name] {
			if h, ok := e.v.(*tipState); ok && h.hover {
				return h
			}
		}
		return nil
	}
	painted := func() (above, below int) {
		// laid out with the test's router: a render has no pointer over anything
		ops := new(op.Ops)
		size := image.Pt(1200, 800)
		s.a.uiSess.Layout(layout.Context{Ops: ops, Source: s.router.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(size)}, s.a.view)
		renderMu.Lock()
		defer renderMu.Unlock()
		w, err := offscreenOf(size)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Frame(ops); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rectangle{Max: w.Size()})
		if err := w.Screenshot(img); err != nil {
			t.Fatal(err)
		}
		for y := range 100 {
			for x := 800; x < 1200; x++ {
				if r, g, b, _ := img.At(x, y).RGBA(); r>>8 == uint32(tipBg.R) && g>>8 == uint32(tipBg.G) && b>>8 == uint32(tipBg.B) {
					if y < 8 {
						above++
					} else if y >= topSpan {
						below++
					}
				}
			}
		}
		return above, below
	}
	seen := map[*tipState]bool{}
	for x := float32(900); x < 1200; x += 8 {
		s.send(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(x, 30)})
		s.frame()
		h := hovered()
		if h == nil || seen[h] {
			continue
		}
		seen[h] = true
		if above, below := painted(); above > 0 || below == 0 {
			t.Errorf("tip of the button at %v: %d pixels above the bar, %d below", x, above, below)
		}
	}
	if len(seen) != 2 {
		t.Errorf("%d tips in the top bar, want the journeys' and Present's", len(seen))
	}
}
