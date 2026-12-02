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
	a := newStudio(single(NewRegistry()), db, func() {})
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

func TestBoardTools(t *testing.T) {
	f, err := dsl.Parse(`screen "A" width=100 height=100 { Spacer } screen "B" width=100 height=100 { Spacer }`)
	if err != nil {
		t.Fatal(err)
	}
	sess := NewSession(NewRegistry())
	b := board{zoom: 1}
	var router input.Router
	frame := func() {
		ops := new(op.Ops)
		gtx := layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(800, 600))}
		b.layout(gtx, material.NewTheme(), sess, f.Screens, nil, nil, "")
		router.Frame(ops)
	}
	send := func(evs ...event.Event) { router.Queue(evs...); frame() }
	at := func(x, y float32, k pointer.Kind) event.Event {
		return pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, y)}
	}
	drag := func(x, y, dx, dy float32) {
		b.clicked, b.dropped = "", ""
		send(at(x, y, pointer.Press), at(x+dx, y+dy, pointer.Move), at(x+dx, y+dy, pointer.Release))
	}
	frame()
	frame()
	a := b.frames[0].rect.Min.Add(image.Pt(50, 70)) // inside A, below its title
	ax, ay := float32(a.X), float32(a.Y)

	start := b.frames[0].place
	drag(ax, ay, 60, 30)
	if b.dropped != "A" || b.clicked != "A" || b.droppedAt != start.Add(f32.Pt(60, 30)) {
		t.Errorf("Move drag: dropped %q at %v, clicked %q; want A at %v, selected", b.dropped, b.droppedAt, b.clicked, start.Add(f32.Pt(60, 30)))
	}
	// the frame of the release already draws A where it was dropped
	if b.frames[0].place != b.droppedAt {
		t.Errorf("A drawn at %v on release, dropped at %v: it jumps back", b.frames[0].place, b.droppedAt)
	}

	a = b.frames[0].rect.Min.Add(image.Pt(50, 70))
	ax, ay = float32(a.X), float32(a.Y)
	b.clicked, b.dropped = "", ""
	send(at(ax, ay, pointer.Press), at(ax, ay, pointer.Release))
	if b.clicked != "A" || b.dropped != "" {
		t.Errorf("click: clicked %q dropped %q", b.clicked, b.dropped)
	}

	// Move on the bare board draws a box to pick frames, and leaves the board
	off := b.offset
	drag(5, 590, 40, -20)
	if b.dropped != "" || b.offset != off || !b.boxDone {
		t.Errorf("ground drag: dropped %q offset %v (was %v), box let go %v; want a box, the board still", b.dropped, b.offset, off, b.boxDone)
	}
	b.boxDone = false

	b.tool = toolHand
	off = b.offset
	drag(ax+40, ay-20, 30, 10)
	if b.dropped != "" || b.clicked != "" || b.offset != off.Add(f32.Pt(30, 10)) {
		t.Errorf("Hand over a frame: dropped %q clicked %q offset %v", b.dropped, b.clicked, b.offset)
	}

	b.tool, b.space = toolMove, true
	off = b.offset
	drag(ax+70, ay-10, 10, 10)
	if b.dropped != "" || b.offset != off.Add(f32.Pt(10, 10)) {
		t.Errorf("Space held over a frame: dropped %q offset %v", b.dropped, b.offset)
	}

	b.space = false
	a = b.frames[0].rect.Min.Add(image.Pt(50, 70))
	ax, ay = float32(a.X), float32(a.Y)
	off = b.offset
	b.clicked, b.dropped = "", ""
	ctrl := func(x, y float32, k pointer.Kind) event.Event {
		e := at(x, y, k).(pointer.Event)
		e.Modifiers = key.ModCtrl
		return e
	}
	send(ctrl(ax, ay, pointer.Press), ctrl(ax+15, ay+5, pointer.Move), ctrl(ax+15, ay+5, pointer.Release))
	if b.dropped != "" || b.offset != off.Add(f32.Pt(15, 5)) {
		t.Errorf("Ctrl held over a frame: dropped %q offset %v", b.dropped, b.offset)
	}
}

func TestSnapScale(t *testing.T) {
	for zoom, want := range map[float32]float32{0.45: 1, 0.5: 1, 0.51: 1.1892, 1: 2, 1.3: 2.8284, 4: 4, 0.01: 0.25} {
		if got := snapScale(zoom, 2); !near(got, want) {
			t.Errorf("snapScale(%v, 2) = %v, want %v", zoom, got, want)
		}
	}
}

func TestCtrlShowsTheHandWithoutClickingTheBoard(t *testing.T) {
	f, err := dsl.Parse(`screen "A" { Spacer }`)
	if err != nil {
		t.Fatal(err)
	}
	b := board{zoom: 1}
	var router input.Router
	frame := func() bool {
		ops := new(op.Ops)
		gtx := layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(400, 300))}
		changed := b.layout(gtx, material.NewTheme(), NewSession(NewRegistry()), f.Screens, nil, nil, "")
		router.Frame(ops)
		return changed
	}
	frame()
	// the board never got a click, so it holds no key focus
	// a real Ctrl press comes with Ctrl among its modifiers
	router.Queue(key.Event{Name: key.NameCtrl, State: key.Press, Modifiers: key.ModCtrl})
	if changed := frame(); !b.hand() || !changed {
		t.Errorf("Ctrl down: hand %v, changed %v; the tool bar must show the hand", b.hand(), changed)
	}
	router.Queue(key.Event{Name: key.NameCtrl, State: key.Release, Modifiers: key.ModCtrl})
	if changed := frame(); b.hand() || !changed {
		t.Errorf("Ctrl up: hand %v, changed %v", b.hand(), changed)
	}
	router.Queue(key.Event{Name: "H", State: key.Press, Modifiers: key.ModShift})
	frame()
	if b.tool != toolHand {
		t.Error("H (with Caps Lock's Shift) did not pick the hand without a click on the board")
	}
	router.Queue(key.Event{Name: "V", State: key.Press, Modifiers: key.ModCtrl})
	frame()
	if b.tool != toolHand {
		t.Error("Ctrl+V, a paste, switched to Move")
	}
	router.Queue(key.Event{Name: "V", State: key.Press})
	frame()
	if b.tool != toolMove {
		t.Error("V did not pick Move")
	}
}

func TestFitLeavesTheCoveredEdgesOut(t *testing.T) {
	f, err := dsl.Parse(`screen "A" width=360 height=640 { Spacer } screen "B" width=360 height=640 { Spacer }`)
	if err != nil {
		t.Fatal(err)
	}
	b := board{fit: true, covered: image.Pt(290, 56)}
	gtx := layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(1000, 700))}
	b.layout(gtx, material.NewTheme(), NewSession(NewRegistry()), f.Screens, nil, nil, "")
	for _, fr := range b.frames {
		if fr.rect.Min.X < 290 || fr.rect.Min.Y < 56 || fr.rect.Max.X > 1000 || fr.rect.Max.Y > 700 {
			t.Errorf("frame %s at %v, under the sidebar or the top bar", fr.name, fr.rect)
		}
	}
	b.focus = "A"
	b.layout(gtx, material.NewTheme(), NewSession(NewRegistry()), f.Screens, nil, nil, "")
	mid := b.frames[0].rect.Min.Add(b.frames[0].rect.Max).Div(2)
	if want := (290 + 1000) / 2; mid.X < want-2 || mid.X > want+2 {
		t.Errorf("focused frame centered at x %d, want the middle of the uncovered board, %d", mid.X, want)
	}
}

func TestBoardPlacesLeaveTheDraggedFramesFree(t *testing.T) {
	var screens []*dsl.Screen
	// the Project page of the gockup project: Project and Assets dragged down
	// from the rows they had among every screen, the others sat on them
	for _, n := range []string{"Project", "Inspector", "Flashlight", "Assets", "Changed", "In a group"} {
		screens = append(screens, &dsl.Screen{Name: n, Width: 1280, Height: 800})
	}
	stored := map[string][2]float32{"Project": {-17, 701}, "Assets": {-9, 3397}}
	places := boardPlaces(screens, stored)
	rects := make([]image.Rectangle, len(screens))
	for i, sc := range screens {
		p := places[i]
		rects[i] = image.Rect(int(p.X), int(p.Y), int(p.X)+sc.Width, int(p.Y)+sc.Height)
		if at, ok := stored[sc.Name]; ok && p != f32.Pt(at[0], at[1]) {
			t.Errorf("%s moved from where it was dragged: %v", sc.Name, p)
		}
	}
	for i := range rects {
		for j := i + 1; j < len(rects); j++ {
			if rects[i].Overlaps(rects[j]) {
				t.Errorf("%s %v is over %s %v", screens[i].Name, rects[i], screens[j].Name, rects[j])
			}
		}
	}
}

func TestFrameTitleStaysWithinItsFrame(t *testing.T) {
	gtx := layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(800, 600))}
	short := layoutFrameTitle(gtx, material.NewTheme(), "Project – model changed", f32.Pt(0, 100), 60)
	if short.Size.X > 60 {
		t.Errorf("title %d px wide over a 60 px frame", short.Size.X)
	}
	long := layoutFrameTitle(gtx, material.NewTheme(), "Project – model changed", f32.Pt(0, 100), 600)
	if long.Size.Y != short.Size.Y {
		t.Errorf("the cut title wraps: %d px tall, %d uncut", short.Size.Y, long.Size.Y)
	}
}

func TestRowsHoldSeveralWideScreens(t *testing.T) {
	var screens []*dsl.Screen
	for _, n := range []string{"A", "B", "C", "D", "E"} {
		screens = append(screens, &dsl.Screen{Name: n, Width: 1280, Height: 800})
	}
	places := boardPlaces(screens, nil)
	if places[1].Y != places[0].Y || places[3].Y != places[0].Y || places[4].Y <= places[0].Y {
		t.Errorf("1280 wide screens, four a row: %v", places)
	}
}

func TestTitleFitsOnlyClearOfOtherFrames(t *testing.T) {
	frames := []image.Rectangle{image.Rect(0, 0, 100, 100), image.Rect(0, 104, 100, 204)}
	if titleFits(image.Rect(0, 84, 100, 100), frames, 1) {
		t.Error("the lower frame's title, over the upper frame, fits")
	}
	if !titleFits(image.Rect(0, -20, 100, -4), frames, 0) {
		t.Error("the upper frame's title, over nothing, does not fit")
	}
}

func TestFlowPlacesFollowTheJourney(t *testing.T) {
	f, err := dsl.Parse(`
screen "Home" width=360 height=640 { Box goto="Login" }
screen "Login" width=360 height=640 { Flex { Box goto="Home" Box goto="Feed" Box goto="Login – error" } }
screen "Login – error" width=360 height=640 { Box goto="Login" }
screen "Login – loading" width=360 height=640 { Spacer }
screen "Feed" width=360 height=640 { Box goto="Home" }
screen "About" width=360 height=640 { Spacer }`)
	if err != nil {
		t.Fatal(err)
	}
	at := flowPlaces(f.Screens)
	if !(at["Home"].X < at["Login"].X && at["Login"].X < at["Feed"].X) || at["Home"].Y != at["Login"].Y || at["Login"].Y != at["Feed"].Y {
		t.Errorf("the journey Home → Login → Feed is not a line left to right: %v", at)
	}
	for _, st := range []string{"Login – error", "Login – loading"} {
		if at[st].Y <= at["Login"].Y || at[st].X < at["Login"].X || at[st].X >= at["Feed"].X {
			t.Errorf("state %s %v is not under Login %v", st, at[st], at["Login"])
		}
	}
	if at["About"].X != at["Home"].X || at["About"].Y <= at["Home"].Y {
		t.Errorf("About, which no screen leads to, starts a journey of its own under Home: %v", at["About"])
	}
	rects := map[string]image.Rectangle{}
	for _, sc := range f.Screens {
		p := at[sc.Name]
		rects[sc.Name] = image.Rect(int(p.X), int(p.Y), int(p.X)+sc.Width, int(p.Y)+sc.Height)
	}
	for a, ra := range rects {
		for b, rb := range rects {
			if a < b && ra.Overlaps(rb) {
				t.Errorf("%s is over %s", a, b)
			}
		}
	}
}

func TestFlashlightOnlyOverTheBackground(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" width=360 height=640 { Spacer }`}}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("menu:screen:A")
	var router input.Router
	frame := func() {
		ops := new(op.Ops)
		a.uiSess.Layout(layout.Context{Ops: ops, Source: router.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1200, 800))}, a.view)
		router.Frame(ops)
	}
	frame()
	frame()
	move := func(at f32.Point) bool {
		router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: at})
		frame()
		return a.board.flashlight()
	}
	if !move(f32.Pt(320, 780)) {
		t.Error("no flashlight over the bare board")
	}
	mid := a.board.middle()
	if move(mid) {
		t.Errorf("flashlight over the frame at %v", mid)
	}
	for name, at := range map[string]f32.Point{
		"sidebar":      f32.Pt(140, 400),
		"crumbs pill":  f32.Pt(330, 30),
		"zoom bar":     f32.Pt(1150, 775),
		"context menu": f32.Pt(300, 200),
	} {
		move(f32.Pt(320, 780))
		if move(at) {
			t.Errorf("flashlight over the %s at %v", name, at)
		}
	}
}

// A frame drew an older snapshot, stretched and blurred, for the seconds the
// one at the new zoom took to render. It is laid out live, sharp, till that
// one comes; from liveZoom on it is always live and nothing renders.
func TestFramesDrawLiveTillTheirSnapshotComes(t *testing.T) {
	rendered := make(chan float32, 8)
	b := &board{
		version: 1,
		render: func(sc *dsl.Screen, _, scale float32) (*image.RGBA, error) {
			rendered <- scale
			return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
		},
	}
	sc := &dsl.Screen{Name: "A"}
	b.zoom = 0.5
	if _, ok := b.frameSnapshot(sc, "", 1); ok {
		t.Error("a snapshot before any rendered")
	}
	<-rendered
	if s, ok := b.frameSnapshot(sc, "", 1); !ok || s.key.scale != snapScale(0.5, 1) {
		t.Errorf("snapshot %v (ok %v) once rendered", s.key, ok)
	}
	b.zoom = 0.3
	if s, ok := b.frameSnapshot(sc, "", 1); ok {
		t.Errorf("drew the snapshot at %v for zoom 0.3", s.key.scale)
	}
	<-rendered
	b.zoom = 1.15
	if _, ok := b.frameSnapshot(sc, "", 1); ok {
		t.Error("a snapshot past liveZoom")
	}
	select {
	case scale := <-rendered:
		t.Errorf("rendered at %v past liveZoom", scale)
	default:
	}
}

// A frame laid out live but not selected takes no clicks itself: a click on
// its button selects it, as on a snapshot, and does not follow the button.
func TestALiveFrameClickSelectsIt(t *testing.T) {
	f, err := dsl.Parse(`screen "A" width=100 height=100 { Box color="#ff0000" goto="B" { Spacer width=100 height=100 } } screen "B" width=100 height=100 { Spacer }`)
	if err != nil {
		t.Fatal(err)
	}
	sess := NewSession(NewRegistry())
	var followed string
	sess.Goto = func(s string) { followed = s }
	b := board{zoom: 1}
	var router input.Router
	frame := func(selected string) {
		ops := new(op.Ops)
		gtx := layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(800, 600))}
		b.layout(gtx, material.NewTheme(), sess, f.Screens, nil, nil, selected)
		router.Frame(ops)
	}
	frame("B")
	frame("B")
	at := f32.Pt(float32(b.frames[0].rect.Min.X+50), float32(b.frames[0].rect.Min.Y+70))
	for _, k := range []pointer.Kind{pointer.Press, pointer.Release} {
		router.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at})
		frame("B")
	}
	if b.clicked != "A" || followed != "" {
		t.Errorf("clicked %q, followed goto %q; want A selected and no goto", b.clicked, followed)
	}
}
