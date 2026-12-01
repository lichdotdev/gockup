package gockup

import (
	"image"
	"math"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/lichdotdev/gockup/dsl"
)

func near(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-3 }

func TestFitTo(t *testing.T) {
	// a 1000x500 board on a 1000x1000 canvas: the width decides
	z, off := fitTo(f32.Pt(1000, 500), image.Pt(1000, 1000), 1)
	if !near(z, fitMargin) || !near(off.X, 50) || !near(off.Y, 275) {
		t.Errorf("zoom %v offset %v", z, off)
	}
	if z, _ := fitTo(f32.Pt(1e6, 1e6), image.Pt(100, 100), 1); z != minZoom {
		t.Errorf("huge board zoom %v, want the minimum", z)
	}
}

func TestZoomKeepsThePointUnderThePointer(t *testing.T) {
	b := board{zoom: 1, offset: f32.Pt(10, 20)}
	at := f32.Pt(300, 200)
	before := at.Sub(b.offset).Mul(1 / b.zoom)
	b.zoomAt(at, 2)
	after := at.Sub(b.offset).Mul(1 / b.zoom)
	if b.zoom != 2 || !near(before.X, after.X) || !near(before.Y, after.Y) {
		t.Errorf("zoom %v; board point %v became %v", b.zoom, before, after)
	}
	b.zoomAt(at, 1000)
	if b.zoom != maxZoom {
		t.Errorf("zoom %v, want clamped to %v", b.zoom, maxZoom)
	}
}

func TestDotGlow(t *testing.T) {
	if dotGlow(0, 150) != 1 || dotGlow(150, 150) != 0 || dotGlow(400, 150) != 0 {
		t.Error("glow must be full under the pointer and none past the radius")
	}
	if g := dotGlow(75, 150); g <= 0 || g >= 1 {
		t.Errorf("halfway glow %v", g)
	}
}

func TestAppInspectorAndZoom(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" width=200 { Spacer }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(NewRegistry(), db, func() {})
	a.act("open:P")
	frame := func() {
		a.uiSess.Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(1280, 800))}, a.view)
	}
	frame()
	if a.board.zoom == 0 || !strings.Contains(a.projectScreen(), "ZoomBar zoom=") {
		t.Fatalf("no fit on open: zoom %v", a.board.zoom)
	}
	if strings.Contains(a.projectScreen(), "Panel") {
		t.Error("the inspector starts closed")
	}
	a.act("inspector")
	if !strings.Contains(a.projectScreen(), "Panel") {
		t.Error("inspector did not open")
	}
	frame()
	z := a.board.zoom
	a.act("zoom-in")
	if !near(a.board.zoom, clampZoom(z*zoomStep)) {
		t.Errorf("zoom-in: %v → %v", z, a.board.zoom)
	}
	a.act("zoom-fit")
	frame()
	if !near(a.board.zoom, z) {
		t.Errorf("fit: %v, want %v", a.board.zoom, z)
	}
}

func TestCancelPutsTheFlashlightOut(t *testing.T) {
	b := board{zoom: 1, hover: true, pointer: f32.Pt(70, 50)}
	var router input.Router
	ops := new(op.Ops)
	gtx := layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(200, 200))}
	b.events(gtx)
	event.Op(ops, &b)
	router.Frame(ops)
	router.Queue(pointer.Event{Kind: pointer.Cancel})
	gtx.Source = router.Source()
	b.events(gtx)
	if b.hover {
		t.Errorf("hover after a cancel, lit at %v", b.pointer)
	}
}
