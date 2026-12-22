package gockup

import (
	"fmt"
	"image"
	"image/color"
	"sync/atomic"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

// gestureBoard is a board of 100x100 screens under a pointer and a clock the
// test moves.
type gestureBoard struct {
	t       *testing.T
	b       *board
	sess    *Session
	screens []*dsl.Screen
	router  input.Router
	now     time.Time
}

var gestureWindow = image.Pt(800, 600)

func newGestureBoard(t *testing.T, r *Registry, body string, screens int, b *board) *gestureBoard {
	g := &gestureBoard{t: t, b: b, sess: NewSession(r), now: time.Now()}
	for i := range screens {
		f, err := dsl.Parse(fmt.Sprintf(`screen "%d" width=100 height=100 { %s }`, i, body))
		if err != nil {
			t.Fatal(err)
		}
		g.screens = append(g.screens, f.Screens...)
	}
	return g
}

func (g *gestureBoard) frame(selected string) *op.Ops {
	ops := new(op.Ops)
	g.b.layout(layout.Context{Ops: ops, Now: g.now, Source: g.router.Source(), Constraints: layout.Exact(gestureWindow)},
		material.NewTheme(), g.sess, g.screens, nil, nil, selected)
	g.router.Frame(ops)
	return ops
}

func (g *gestureBoard) scroll(by f32.Point, held key.Modifiers) {
	g.now = g.now.Add(16 * time.Millisecond)
	g.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(700, 500), Scroll: by, Modifiers: held})
}

// A zoom rendered every frame of the window again at each step, on the CPU
// where the off-screen GPU is a software one.
func TestAZoomRendersOnceItRests(t *testing.T) {
	var renders atomic.Int32
	b := &board{zoom: 0.9, render: func(*dsl.Screen, float32, float32) (*image.RGBA, error) {
		renders.Add(1)
		return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
	}}
	g := newGestureBoard(t, NewRegistry(), "Spacer", 4, b)
	settle := func() {
		for range 30 {
			g.frame("")
			time.Sleep(2 * time.Millisecond)
		}
	}
	settle()
	before := renders.Load()
	for range 6 {
		g.scroll(f32.Pt(0, 1), key.ModShortcut)
		settle()
	}
	if b.zoom >= 0.5 {
		t.Fatalf("zoom %v: the scroll did not zoom out", b.zoom)
	}
	if n := renders.Load() - before; n != 0 {
		t.Errorf("%d renders while zooming, want none", n)
	}
	g.now = g.now.Add(time.Second)
	settle()
	if n := renders.Load() - before; n != 4 {
		t.Errorf("%d renders once at rest, want one a screen", n)
	}
}

// The selected frame drew its widgets again at every step of a pan, 14ms of
// GPU for a rich screen. Its picture shows what its own widgets did, not the
// screen as it opens.
func TestTheSelectedFrameMovesAsAPicture(t *testing.T) {
	testMovesAsAPicture(t, 0.8, "0")
}

// From 100% up every frame of the window is live.
func TestEveryFrameMovesAsAPictureZoomedIn(t *testing.T) {
	testMovesAsAPicture(t, 1.5, "")
}

func testMovesAsAPicture(t *testing.T, zoom float32, selected string) {
	red, blue := color.NRGBA{R: 0xff, A: 0xff}, color.NRGBA{B: 0xff, A: 0xff}
	live := red
	r := NewRegistry()
	r.Register("Fill", Component{Layout: func(c *Ctx) layout.Dimensions {
		size := c.Gtx.Constraints.Max
		paint.FillShape(c.Gtx.Ops, live, clip.Rect{Max: size}.Op())
		return layout.Dimensions{Size: size}
	}})
	b := &board{zoom: zoom, render: func(*dsl.Screen, float32, float32) (*image.RGBA, error) {
		return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
	}}
	g := newGestureBoard(t, r, "Fill", 1, b)
	shown := func() color.NRGBA {
		t.Helper()
		img, err := shoot(g.frame(selected), gestureWindow)
		if err != nil {
			t.Fatal(err)
		}
		mid := b.frames[0].rect.Max.Sub(image.Pt(40, 40))
		c := img.RGBAAt(mid.X, mid.Y)
		return color.NRGBA(c)
	}
	if got := shown(); got != red {
		t.Fatalf("at rest: %v, want the live frame's %v", got, red)
	}
	g.scroll(f32.Pt(-10, -10), 0)
	g.frame(selected)
	live = blue
	pictured := false
	for range 100 {
		g.scroll(f32.Pt(-1, -1), 0)
		if pictured = shown() == red; pictured {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !pictured {
		t.Error("the frame draws live all through a pan")
	}
	g.now = g.now.Add(time.Second)
	if got := shown(); got != blue {
		t.Errorf("at rest again: %v, want the live frame's %v", got, blue)
	}
}

// A small render kept the height of the largest one made: gigabytes, for the
// snapshots of a big project.
func TestARenderKeepsOnlyItsOwnPixels(t *testing.T) {
	for _, size := range []image.Point{{X: 300, Y: 400}, {X: 30, Y: 20}} {
		img, err := shoot(new(op.Ops), size)
		if err != nil {
			t.Fatal(err)
		}
		if want := 4 * size.X * size.Y; cap(img.Pix) != want {
			t.Errorf("%v holds %d bytes, want %d", size, cap(img.Pix), want)
		}
	}
}
