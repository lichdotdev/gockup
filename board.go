package gockup

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

const (
	minZoom, maxZoom = 0.1, 4.0
	// zoomStep is one press of − or +, or one notch of Ctrl+wheel.
	zoomStep = 1.25
	// fitMargin leaves room around the frames when Fit frames them all.
	fitMargin = 0.9
	// dotSpacing and the flashlight's radius are in dp, on the screen.
	dotSpacing      = 20
	flashlightRange = 150
	// frameTitle is the gap, in dp, between a frame's title and its screen.
	frameTitle = 8
	// boardRowWidth is where the board starts a new row of screens, in dp.
	boardRowWidth = 2400
)

var (
	dotColor        = color.NRGBA{R: 0x22, G: 0x22, B: 0x28, A: 0xff}
	dotLit          = color.NRGBA{R: 0x9b, G: 0x8c, B: 0xff, A: 0xff}
	frameTitleColor = color.NRGBA{R: 0x8a, G: 0x8a, B: 0x93, A: 0xff}
	accent          = color.NRGBA{R: 0x9b, G: 0x8c, B: 0xff, A: 0xff}
)

// board is a project's canvas: every screen laid out live as a frame, panned
// by dragging or scrolling, zoomed with Ctrl+scroll or the zoom bar, over a
// dotted ground whose dots light up around the pointer.
type board struct {
	// zoom is 0 until the first Fit.
	zoom float32
	// offset is where the board's origin sits on the canvas, in pixels.
	offset  f32.Point
	pointer f32.Point
	hover   bool
	drag    bool
	from    f32.Point
	// size is the canvas at the last frame, for the zoom bar's actions.
	size image.Point
	fit  bool
	// focus is a screen to center, picked in the sidebar.
	focus  string
	titles map[string]*widget.Clickable
}

// boardPlaces lays the screens out in rows on the board, in dp.
func boardPlaces(screens []*dsl.Screen) []f32.Point {
	sizes := make([]image.Point, len(screens))
	for i, sc := range screens {
		sizes[i] = image.Pt(sc.Width, sc.Height)
	}
	pts, _ := rowPlaces(sizes, boardRowWidth, 2*overviewGap)
	out := make([]f32.Point, len(pts))
	for i, p := range pts {
		out[i] = f32.Pt(float32(p.X), float32(p.Y))
	}
	return out
}

// fitTo returns the zoom and offset framing a box of size (dp) on a canvas
// of pixels, at pxPerDp.
func fitTo(box f32.Point, canvas image.Point, pxPerDp float32) (float32, f32.Point) {
	if box.X <= 0 || box.Y <= 0 || canvas.X <= 0 || canvas.Y <= 0 {
		return 1, f32.Point{}
	}
	z := fitMargin * min(float32(canvas.X)/(box.X*pxPerDp), float32(canvas.Y)/(box.Y*pxPerDp))
	z = clampZoom(z)
	off := f32.Pt((float32(canvas.X)-box.X*pxPerDp*z)/2, (float32(canvas.Y)-box.Y*pxPerDp*z)/2)
	return z, off
}

func clampZoom(z float32) float32 { return min(max(z, minZoom), maxZoom) }

// zoomAt scales by factor keeping the board point under at still.
func (b *board) zoomAt(at f32.Point, factor float32) {
	z := clampZoom(b.zoom * factor)
	b.offset = at.Sub(at.Sub(b.offset).Mul(z / b.zoom))
	b.zoom = z
}

// dotGlow is how lit a dot is, 0 to 1, at dist pixels from the pointer.
func dotGlow(dist, radius float32) float32 {
	t := max(0, 1-dist/radius)
	return t * t * (3 - 2*t) // smoothstep: a soft edge
}

func mix(a, b color.NRGBA, t float32) color.NRGBA {
	m := func(x, y uint8) uint8 { return uint8(float32(x) + (float32(y)-float32(x))*t) }
	return color.NRGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: m(a.A, b.A)}
}

// events reads the pointer; it reports whether the zoom changed.
func (b *board) events(gtx layout.Context) bool {
	zoomed := false
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target:  b,
			Kinds:   pointer.Move | pointer.Drag | pointer.Press | pointer.Release | pointer.Cancel | pointer.Scroll | pointer.Enter | pointer.Leave,
			ScrollX: pointer.ScrollRange{Min: -math.MaxInt32, Max: math.MaxInt32},
			ScrollY: pointer.ScrollRange{Min: -math.MaxInt32, Max: math.MaxInt32},
		})
		if !ok {
			return zoomed
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Move, pointer.Drag, pointer.Enter, pointer.Press:
			// a Cancel or Leave carries no position worth lighting
			b.pointer, b.hover = e.Position, true
		case pointer.Leave, pointer.Cancel:
			b.hover = false
		}
		switch e.Kind {
		case pointer.Press:
			if e.Buttons.Contain(pointer.ButtonPrimary) || e.Buttons.Contain(pointer.ButtonTertiary) {
				b.drag, b.from = true, e.Position
			}
		case pointer.Drag:
			if b.drag {
				b.offset = b.offset.Add(e.Position.Sub(b.from))
				b.from = e.Position
			}
		case pointer.Release, pointer.Cancel:
			b.drag = false
		case pointer.Scroll:
			if e.Modifiers.Contain(key.ModShortcut) {
				f := float32(zoomStep)
				if e.Scroll.Y > 0 {
					f = 1 / f
				}
				b.zoomAt(e.Position, f)
				zoomed = true
			} else {
				b.offset = b.offset.Sub(e.Scroll)
			}
		}
	}
}

func (b *board) layoutDots(gtx layout.Context) {
	sp := float32(gtx.Dp(dotSpacing))
	r := float32(gtx.Dp(flashlightRange))
	// the dots move with the board, so panning reads as moving it
	start := f32.Pt(float32(math.Mod(float64(b.offset.X), float64(sp))), float32(math.Mod(float64(b.offset.Y), float64(sp))))
	for y := start.Y; y < float32(b.size.Y); y += sp {
		for x := start.X; x < float32(b.size.X); x += sp {
			t := float32(0)
			if b.hover {
				d := f32.Pt(x, y).Sub(b.pointer)
				t = dotGlow(float32(math.Hypot(float64(d.X), float64(d.Y))), r)
			}
			rad := float32(gtx.Dp(1.1)) + float32(gtx.Dp(0.5))*t
			col := mix(dotColor, dotLit, 0.8*t)
			rect := image.Rect(int(x-rad), int(y-rad), int(x+rad+0.5), int(y+rad+0.5))
			paint.FillShape(gtx.Ops, col, clip.Ellipse(rect).Op(gtx.Ops))
		}
	}
}

// layout draws the board with sess; it reports whether the zoom changed, for
// the zoom bar's label. select is called with a frame's screen when its title is clicked.
func (b *board) layout(gtx layout.Context, th *material.Theme, sess *Session, screens []*dsl.Screen, selected string, sel func(string)) bool {
	b.size = gtx.Constraints.Max
	zoomed := b.events(gtx)
	places := boardPlaces(screens)
	px := gtx.Metric.PxPerDp
	if px == 0 {
		px = 1
	}
	if b.fit || b.zoom == 0 {
		var box f32.Point
		for i, sc := range screens {
			box.X = max(box.X, places[i].X+float32(sc.Width))
			box.Y = max(box.Y, places[i].Y+float32(sc.Height))
		}
		b.zoom, b.offset = fitTo(box, b.size, px)
		b.fit, zoomed = false, true
	}
	if b.focus != "" {
		for i, sc := range screens {
			if sc.Name == b.focus {
				mid := places[i].Add(f32.Pt(float32(sc.Width), float32(sc.Height)).Mul(0.5)).Mul(px * b.zoom)
				b.offset = f32.Pt(float32(b.size.X)/2, float32(b.size.Y)/2).Sub(mid)
			}
		}
		b.focus = ""
	}

	defer clip.Rect{Max: b.size}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, appCanvasBg)
	b.layoutDots(gtx)
	// the frames' own handlers sit inside this area, so the board still sees
	// the pointer over them, for the flashlight
	pointer.CursorGrab.Add(gtx.Ops)
	event.Op(gtx.Ops, b)

	if b.titles == nil {
		b.titles = map[string]*widget.Clickable{}
	}
	for i, sc := range screens {
		at := b.offset.Add(places[i].Mul(px * b.zoom))
		size := image.Pt(gtx.Dp(unit.Dp(sc.Width)), gtx.Dp(unit.Dp(sc.Height)))
		b.layoutTitle(gtx, th, sc.Name, at, sel)

		st := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(b.zoom, b.zoom)).Offset(at)).Push(gtx.Ops)
		cl := clip.Rect{Max: size}.Push(gtx.Ops)
		fgtx := gtx
		fgtx.Constraints = layout.Exact(size)
		sess.Layout(fgtx, sc)
		cl.Pop()
		st.Pop()
		if sc.Name == selected {
			w := float32(gtx.Dp(2))
			r := image.Rectangle{Min: at.Round(), Max: at.Add(f32.Pt(float32(size.X), float32(size.Y)).Mul(b.zoom)).Round()}
			paint.FillShape(gtx.Ops, accent, clip.Stroke{Path: clip.Rect(r.Inset(-int(w) / 2)).Path(), Width: w}.Op())
		}
	}
	return zoomed
}

// layoutTitle draws a frame's name above it, at the screen's text size
// whatever the zoom, as a board does; clicking it selects the screen.
func (b *board) layoutTitle(gtx layout.Context, th *material.Theme, name string, at f32.Point, sel func(string)) {
	clk := b.titles[name]
	if clk == nil {
		clk = new(widget.Clickable)
		b.titles[name] = clk
	}
	if clk.Clicked(gtx) {
		sel(name)
	}
	l := material.Label(th, 12, name)
	l.Color = frameTitleColor
	l.Font.Typeface = "sans-serif"
	tgtx := gtx
	tgtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(600), gtx.Dp(40))}
	m := op.Record(gtx.Ops)
	dims := clk.Layout(tgtx, l.Layout)
	call := m.Stop()
	defer op.Offset(image.Pt(int(at.X), int(at.Y)-dims.Size.Y-gtx.Dp(frameTitle))).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
}
