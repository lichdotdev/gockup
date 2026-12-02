package gockup

import (
	"image"
	"sync"
	"testing"

	"gioui.org/layout"

	"github.com/lichdotdev/gockup/dsl"
)

// EGL crashed (SIGSEGV in eglInitialize) when a board snapshot and another
// render made their GPU contexts at the same time.
func TestRendersAtTheSameTimeDoNotCrash(t *testing.T) {
	f, err := dsl.Parse(`screen "A" width=120 height=200 { Spacer }`)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if _, err := NewSession(NewRegistry()).render(f.Screens[0], 1); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

// a snapshot at scale 0 (a context with no PxPerDp) made the GPU panic on an
// empty framebuffer
func TestRenderOfNothingIsAnError(t *testing.T) {
	f, err := dsl.Parse(`screen "A" width=120 height=200 { Spacer }`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewSession(NewRegistry()).render(f.Screens[0], 0); err == nil {
		t.Error("a render at scale 0 gave an image")
	}
}

// A board snapshot at a small zoom laid the screen out at that zoom's pixels
// per dp, rounding every dp to whole pixels and wrapping text otherwise: the
// frame changed its look when its sharper snapshot came in. A snapshot is
// laid out as the window lays the frame out, and only drawn smaller.
func TestSnapshotsLayOutAsTheWindowDoes(t *testing.T) {
	var seen []layout.Constraints
	r := NewRegistry()
	r.Register("Probe", Component{Layout: func(c *Ctx) layout.Dimensions {
		seen = append(seen, c.Gtx.Constraints)
		return layout.Dimensions{Size: c.Gtx.Constraints.Min}
	}})
	f, err := dsl.Parse(`screen "A" width=120 height=200 { Inset all=3 { Probe } }`)
	if err != nil {
		t.Fatal(err)
	}
	for _, scale := range []float32{0.25, 1} {
		seen = nil
		img, err := NewSession(r).renderLaidOutAt(f.Screens[0], 1, scale)
		if err != nil {
			t.Fatal(err)
		}
		if got := img.Bounds().Size(); got != image.Pt(int(120*scale), int(200*scale)) {
			t.Errorf("scale %v: image of %v", scale, got)
		}
		if want := (layout.Constraints{Max: image.Pt(114, 194)}); len(seen) == 0 || seen[len(seen)-1] != want {
			t.Errorf("scale %v: laid out in %v, want %v as the window", scale, seen, want)
		}
	}
}

// The off-screen window is reused between renders: one leaves nothing in the
// next, of the same size or another.
func TestRendersStartFromAClearWindow(t *testing.T) {
	f, err := dsl.Parse(`
screen "Red" width=40 height=40 { Box color="#ff0000" { Spacer width=40 height=40 } }
screen "Empty" width=40 height=40 { Spacer }
screen "Wide" width=60 height=40 { Spacer }`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(NewRegistry())
	for _, sc := range []*dsl.Screen{f.Screens[0], f.Screens[1], f.Screens[0], f.Screens[2]} {
		img, err := s.render(sc, 1)
		if err != nil {
			t.Fatal(err)
		}
		r, g, _, _ := img.At(20, 20).RGBA()
		if red := sc.Name == "Red"; (r > 0 && g == 0) != red {
			t.Errorf("%s: pixel %v", sc.Name, img.At(20, 20))
		}
	}
}

// The off-screen window only grows: a smaller render takes its top left
// corner, the right way up.
func TestASmallRenderInABigWindow(t *testing.T) {
	f, err := dsl.Parse(`
screen "Big" width=300 height=200 { Spacer }
screen "Corner" width=40 height=40 { Flex axis=vertical { Box color="#ff0000" { Spacer width=20 height=20 } } }`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(NewRegistry())
	if _, err := s.render(f.Screens[0], 1); err != nil {
		t.Fatal(err)
	}
	img, err := s.render(f.Screens[1], 1)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Size() != image.Pt(40, 40) {
		t.Fatalf("image of %v", img.Bounds().Size())
	}
	red := func(x, y int) bool { r, g, _, _ := img.At(x, y).RGBA(); return r > 0 && g == 0 }
	if !red(5, 5) || red(30, 30) || red(5, 30) {
		t.Errorf("red at (5,5) %v (30,30) %v (5,30) %v, want only the top left", red(5, 5), red(30, 30), red(5, 30))
	}
}
