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
	"gioui.org/widget/material"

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

func TestClickSelectsThenDragMovesTheFrame(t *testing.T) {
	f, err := dsl.Parse(`screen "A" width=100 height=100 { Spacer } screen "B" width=100 height=100 { Spacer }`)
	if err != nil {
		t.Fatal(err)
	}
	sess := NewSession(NewRegistry())
	b := board{zoom: 1}
	var router input.Router
	selected := ""
	frame := func() {
		ops := new(op.Ops)
		gtx := layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(800, 600))}
		b.layout(gtx, material.NewTheme(), sess, f.Screens, nil, selected)
		router.Frame(ops)
	}
	press := func(evs ...event.Event) { router.Queue(evs...); frame() }
	at := func(x, y float32, k pointer.Kind) event.Event {
		return pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, y)}
	}
	frame()
	frame()
	a := b.frames[0].rect.Min.Add(image.Pt(50, 70)) // inside A, below its title
	ax, ay := float32(a.X), float32(a.Y)

	// a drag over a frame not selected pans, so moving around never moves one
	off := b.offset
	press(at(ax, ay, pointer.Press), at(ax+60, ay+30, pointer.Move), at(ax+60, ay+30, pointer.Release))
	if b.dropped != "" || b.offset != off.Add(f32.Pt(60, 30)) {
		t.Errorf("drag over an unselected frame: dropped %q, offset %v", b.dropped, b.offset)
	}
	a = b.frames[0].rect.Min.Add(image.Pt(50, 70))
	ax, ay = float32(a.X), float32(a.Y)

	press(at(ax, ay, pointer.Press), at(ax, ay, pointer.Release))
	if b.clicked != "A" || b.dropped != "" {
		t.Errorf("click: clicked %q dropped %q", b.clicked, b.dropped)
	}
	selected = b.clicked
	start := b.frames[0].place
	press(at(ax, ay, pointer.Press), at(ax+60, ay+30, pointer.Move), at(ax+60, ay+30, pointer.Release))
	if b.dropped != "A" || b.droppedAt != start.Add(f32.Pt(60, 30)) {
		t.Errorf("drag: dropped %q at %v, want A at %v", b.dropped, b.droppedAt, start.Add(f32.Pt(60, 30)))
	}
	off = b.offset
	press(at(5, 590, pointer.Press), at(45, 570, pointer.Move), at(45, 570, pointer.Release))
	if b.offset != off.Add(f32.Pt(40, -20)) {
		t.Errorf("ground drag: offset %v, want %v", b.offset, off.Add(f32.Pt(40, -20)))
	}
}
