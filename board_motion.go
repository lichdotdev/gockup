package gockup

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"slices"
	"sync/atomic"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

// How the model's pointer shows what it changed (DESIGN.md › What the model changes).
const (
	arriveFor  = 250 * time.Millisecond // a new screen fades and grows in
	arriveGrow = 0.94                   // the scale it grows from

	// goFor is the pointer's way from one change to the next, and goMost one
	// across the window: goPerDp longer for each dp.
	goFor   = 320 * time.Millisecond
	goMost  = 700 * time.Millisecond
	goPerDp = 500 * time.Microsecond
	// longFrame is the most time a frame takes the pointer along: it goes on
	// from where it was after a frame that came late, and does not jump.
	longFrame = 34 * time.Millisecond

	revealFor = 200 * time.Millisecond // the change comes, once the pointer is there
	// lookFor is how long the pointer stands at a change, and makeFor at a
	// part of a new screen.
	lookFor = 700 * time.Millisecond
	makeFor = 280 * time.Millisecond
	// waitFor is how long the pointer stays after its last change: the
	// model's next write usually comes sooner.
	waitFor = 3 * time.Second
	fadeFor = 200 * time.Millisecond
	// holdFor is the most a frame is held as it was for its new drawing.
	holdFor = 800 * time.Millisecond
	// maxQueue is how many stops wait for the pointer; the changes past it show at once.
	maxQueue = 12

	pointerSize = 24 // dp
	ringGap     = 6  // dp
	// areaPad is how far a change may draw out of its area, a shadow say, in dp.
	areaPad = 4
)

// pointerText is the name on the pointer, over changedColor.
var pointerText = color.NRGBA{R: 0x0d, G: 0x2a, B: 0x1c, A: 0xff}

// edit is a frame the model wrote, from the write till the pointer has shown it.
type edit struct {
	at    time.Time
	added bool
	// before is the frame as it was, its scale 0 when there is no picture of it.
	before snapshot
	// found is where the changes are, nil till they are measured, which is
	// done off the window.
	found  atomic.Pointer[found]
	queued bool
}

// found are areas in a screen's pixels, laid out at px per dp.
type found struct {
	areas []image.Rectangle
	px    float32
}

// stop is one place the pointer goes to.
type stop struct {
	screen string
	of     *edit
	// area is the change, in the screen's dp; whole when it is all of it.
	area  dpRect
	whole bool
	// cover is what of the frame shows as it was till the pointer is here,
	// under the color ground, or the edit's picture for none.
	cover  dpRect
	ground color.NRGBA
	stand  time.Duration
}

type dpRect struct{ min, max f32.Point }

func (r dpRect) empty() bool { return r.max.X <= r.min.X || r.max.Y <= r.min.Y }

func dpRectOf(r image.Rectangle, px float32) dpRect {
	return dpRect{layout.FPt(r.Min).Div(px), layout.FPt(r.Max).Div(px)}
}

// hand is the model's pointer on the board.
type hand struct {
	name  string
	queue []stop
	// since is when it left for the first of queue or, with none, when it
	// stopped; from is where it left, in the board's dp.
	since time.Time
	from  f32.Point
	// travel is how long the way to the first of queue takes, 0 till it leaves.
	travel time.Duration
	shown  bool
	// moving is whether it goes or a change comes: every frame is drawn, and
	// the window does nothing else it can leave for later.
	moving bool
	// last is the last frame it was moving in.
	last time.Time
}

// modelChanged takes the frames the model wrote, named in the board's order:
// they are held as they were till their changes are found and drawn.
func (b *board) modelChanged(now time.Time, added, edited []string) {
	if b.edits == nil {
		b.edits = map[string]*edit{}
	}
	for _, name := range slices.Concat(added, edited) {
		e := &edit{at: now, added: slices.Contains(added, name)}
		if b.snaps != nil && !e.added {
			e.before, _ = b.snaps.last(name)
		}
		b.edits[name] = e
		b.model.queue = slices.DeleteFunc(b.model.queue, func(s stop) bool { return s.screen == name })
	}
}

// arrival is how far a new frame has come in, 0 to 1; 1 once in.
func (b *board) arrival(name string, now time.Time) float32 {
	e, ok := b.edits[name]
	if !ok || !e.added {
		return 1
	}
	return min(1, float32(now.Sub(e.at))/float32(arriveFor))
}

// layoutArriving pushes a new frame's fade and growth about its center, for
// what draws it; the returned func pops them.
func (b *board) layoutArriving(gtx layout.Context, name string, r image.Rectangle) func() {
	t := b.arrival(name, gtx.Now)
	if t >= 1 {
		return func() {}
	}
	t = easeOut(t)
	k := arriveGrow + (1-arriveGrow)*t
	c := layout.FPt(r.Min.Add(r.Max)).Mul(0.5)
	st := op.Affine(f32.Affine2D{}.Scale(c, f32.Pt(k, k))).Push(gtx.Ops)
	fade := paint.PushOpacity(gtx.Ops, t)
	gtx.Execute(op.InvalidateCmd{})
	return func() { fade.Pop(); st.Pop() }
}

// moveHand queues the edits ready to be shown and takes the pointer on its
// way. rects are where the screens' frames are in the window. Only a frame
// drawn from snapshots waits for its new one: a live one is new at once.
func (b *board) moveHand(gtx layout.Context, screens []*dsl.Screen, rects []image.Rectangle, places []f32.Point, selected string) {
	window := image.Rectangle{Max: b.size}
	inSight := map[string]f32.Point{}
	for i, sc := range screens {
		if rects[i].Overlaps(window) {
			inSight[sc.Name] = places[i]
		}
	}
	h := &b.model
	for _, sc := range screens {
		e := b.edits[sc.Name]
		if _, ok := inSight[sc.Name]; !ok || e == nil || e.queued {
			continue
		}
		now, drawn := b.drawnNow(sc.Name)
		if waits := b.drawsSnapshot(sc, selected) && (e.before.key.scale > 0 || e.added); e.found.Load() == nil || waits && !drawn {
			if left := holdFor - gtx.Now.Sub(e.at); left > 0 {
				gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(left)})
				continue
			}
		}
		e.queued = true
		stops := stopsOf(sc, e, now)
		if len(h.queue)+len(stops) > maxQueue {
			continue
		}
		if len(h.queue) == 0 {
			h.since, h.travel = gtx.Now, 0
			if !h.shown {
				h.from = inSight[sc.Name].Add(f32.Pt(float32(sc.Width)*1.1, -20))
			}
		}
		h.queue = append(h.queue, stops...)
	}
	h.keepPace(gtx.Now)
	h.moving = false
	for len(h.queue) > 0 {
		s := h.queue[0]
		place, ok := inSight[s.screen]
		if at := b.offset.Add(place.Add(s.point()).Mul(b.px * b.zoom)); !ok || !at.Round().In(window) {
			h.queue, h.since, h.travel = h.queue[1:], gtx.Now, 0
			continue
		}
		h.shown = true
		if h.travel == 0 {
			way := place.Add(s.point()).Sub(h.from).Mul(b.zoom)
			dp := math.Hypot(float64(way.X), float64(way.Y))
			h.travel = min(goFor+time.Duration(dp*float64(goPerDp)), goMost)
		}
		end := h.since.Add(h.travel + s.stand)
		if gtx.Now.Before(end) {
			if gtx.Now.Sub(h.since) < h.travel+revealFor {
				// studio.frame asks for the next one: asked for here, it would be
				// one the window has to be laid out for
				h.moving, h.last = true, gtx.Now
			} else {
				gtx.Execute(op.InvalidateCmd{At: end})
			}
			break
		}
		h.from, h.since, h.travel, h.queue = place.Add(s.point()), gtx.Now, 0, h.queue[1:]
	}
	for name, e := range b.edits {
		_, ok := inSight[name]
		if !ok || e.queued && gtx.Now.Sub(e.at) >= arriveFor && !slices.ContainsFunc(h.queue, func(s stop) bool { return s.of == e }) {
			delete(b.edits, name)
		}
	}
}

// keepPace gives a pointer on its way the time a late frame took from it.
func (h *hand) keepPace(now time.Time) {
	if !h.moving {
		return
	}
	if late := now.Sub(h.last) - longFrame; late > 0 {
		h.since = h.since.Add(late)
	}
	h.last = now
}

// goesOn reports whether at now the pointer is still on the way it was on, or
// its change still coming.
func (h *hand) goesOn(now time.Time) bool {
	h.keepPace(now)
	return h.moving && now.Sub(h.since) < h.travel+revealFor
}

// drawnNow is the screen's snapshot if it is of the screen as it is now.
func (b *board) drawnNow(screen string) (snapshot, bool) {
	if b.snaps == nil {
		return snapshot{}, false
	}
	s, _ := b.snaps.last(screen)
	return s, s.key.scale > 0 && s.key.version == b.contents[screen].version
}

// stopsOf are the pointer's stops at an edit, now the frame's new drawing.
// Each change comes as the pointer gets to it; when an edit moved what it did
// not change, half of it would not fit the other, and all of it comes at the first.
func stopsOf(sc *dsl.Screen, e *edit, now snapshot) []stop {
	all := dpRect{max: f32.Pt(float32(sc.Width), float32(sc.Height))}
	var areas []image.Rectangle
	var px float32
	if f := e.found.Load(); f != nil {
		areas, px = f.areas, f.px
	}
	if len(areas) == 0 {
		s := stop{screen: sc.Name, of: e, area: all, whole: true, stand: lookFor}
		if !e.added {
			s.cover = all
		}
		return []stop{s}
	}
	apart := !e.added && e.before.sameBut(now, areas, px)
	var out []stop
	for i, r := range areas {
		s := stop{screen: sc.Name, of: e, area: dpRectOf(r, px), stand: lookFor}
		padded := dpRectOf(r.Inset(-int(areaPad*px)), px)
		switch {
		case e.added:
			s.stand = makeFor
			if col, ok := now.around(r, px); ok {
				s.cover, s.ground = dpRectOf(r, px), col
			}
		case apart:
			s.cover = padded
		case i == 0:
			s.cover = all
		}
		out = append(out, s)
	}
	return out
}

// sameBut reports whether s and now are the same picture out of areas, given
// in pixels at px per dp.
func (s snapshot) sameBut(now snapshot, areas []image.Rectangle, px float32) bool {
	if s.pix == nil || now.pix == nil || s.key.px != now.key.px || s.key.scale != now.key.scale || s.pix.Rect != now.pix.Rect {
		return false
	}
	k := s.key.scale / px
	size := s.pix.Rect.Size()
	scaled := make([]image.Rectangle, len(areas))
	for i, r := range areas {
		pad := int(areaPad*s.key.scale) + 1
		scaled[i] = image.Rectangle{Min: layout.FPt(r.Min).Mul(k).Round(), Max: layout.FPt(r.Max).Mul(k).Round()}.Inset(-pad).Intersect(s.pix.Rect)
	}
	slices.SortFunc(scaled, func(a, b image.Rectangle) int { return a.Min.X - b.Min.X })
	for y := range size.Y {
		old, new := s.pix.Pix[y*s.pix.Stride:], now.pix.Pix[y*now.pix.Stride:]
		x := 0
		for _, r := range scaled {
			if y < r.Min.Y || y >= r.Max.Y {
				continue
			}
			if r.Min.X > x && !bytes.Equal(old[4*x:4*r.Min.X], new[4*x:4*r.Min.X]) {
				return false
			}
			x = max(x, r.Max.X)
		}
		if x < size.X && !bytes.Equal(old[4*x:4*size.X], new[4*x:4*size.X]) {
			return false
		}
	}
	return true
}

// around is the color just out of area's top left corner, what a part of a
// new screen is drawn on.
func (s snapshot) around(area image.Rectangle, px float32) (color.NRGBA, bool) {
	if s.pix == nil {
		return color.NRGBA{}, false
	}
	at := layout.FPt(area.Min).Mul(s.key.scale / px).Round().Sub(image.Pt(1, 1))
	at.X, at.Y = max(at.X, 0), max(at.Y, 0)
	return color.NRGBAModel.Convert(s.pix.At(at.X, at.Y)).(color.NRGBA), true
}

// point is where the pointer stands at the stop, in the screen's dp.
func (s stop) point() f32.Point {
	size := s.area.max.Sub(s.area.min)
	return s.area.min.Add(f32.Pt(size.X*0.72, size.Y*0.5))
}

// layoutBefore draws over a frame, its corner at at and scale pixels per dp,
// what the pointer has not shown yet as it was.
func (b *board) layoutBefore(gtx layout.Context, name string, ground color.NRGBA, r image.Rectangle, at f32.Point, scale float32) {
	e := b.edits[name]
	if e == nil {
		return
	}
	// a picture smaller than the frame would be drawn blurred
	pictured := e.before.key.scale >= scale*0.99
	if !e.queued {
		switch {
		case e.added && b.render != nil:
			paint.FillShape(gtx.Ops, ground, clip.Rect(r).Op())
		case pictured:
			e.before.paint(gtx.Ops, at, scale)
		}
		return
	}
	for i, s := range b.model.queue {
		if s.of != e || s.cover.empty() || !e.added && !pictured {
			continue
		}
		left := float32(1)
		if i == 0 {
			left = 1 - b.model.reveal(gtx.Now)
		}
		if left <= 0 {
			continue
		}
		fade := paint.PushOpacity(gtx.Ops, left)
		area := clip.Rect{Min: at.Add(s.cover.min.Mul(scale)).Round(), Max: at.Add(s.cover.max.Mul(scale)).Round()}
		if e.added {
			paint.FillShape(gtx.Ops, s.ground, area.Op())
		} else {
			cl := area.Push(gtx.Ops)
			e.before.paint(gtx.Ops, at, scale)
			cl.Pop()
		}
		fade.Pop()
	}
}

// reveal is how far the change the pointer went to has come, 0 to 1.
func (h *hand) reveal(now time.Time) float32 {
	return min(max(float32(now.Sub(h.since)-h.travel)/float32(revealFor), 0), 1)
}

// layoutHand draws the pointer over the frames, with a ring round the change
// it is at.
func (b *board) layoutHand(gtx layout.Context, th *material.Theme, px float32) {
	h := &b.model
	if !h.shown {
		return
	}
	k := px * b.zoom
	at, seen := h.from, float32(1)
	if len(h.queue) > 0 {
		s := h.queue[0]
		i := slices.IndexFunc(b.frames, func(f boardFrame) bool { return f.name == s.screen })
		if i < 0 {
			return
		}
		place := b.frames[i].place
		t := easeInOut(min(1, float32(gtx.Now.Sub(h.since))/float32(max(h.travel, 1))))
		at = at.Add(place.Add(s.point()).Sub(at).Mul(t))
		if come := h.reveal(gtx.Now); come > 0 && !s.whole && !s.of.added {
			gap := float32(gtx.Dp(ringGap)) * (2 - easeOut(come))
			ring := image.Rectangle{
				Min: b.offset.Add(place.Add(s.area.min).Mul(k)).Sub(f32.Pt(gap, gap)).Round(),
				Max: b.offset.Add(place.Add(s.area.max).Mul(k)).Add(f32.Pt(gap, gap)).Round(),
			}
			col := changedColor
			col.A = uint8(255 * come)
			path := clip.UniformRRect(ring, gtx.Dp(8)).Path(gtx.Ops)
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: path, Width: float32(gtx.Dp(2))}.Op())
		}
	} else {
		idle := gtx.Now.Sub(h.since)
		if idle >= waitFor+fadeFor {
			h.shown = false
			return
		}
		if idle < waitFor {
			gtx.Execute(op.InvalidateCmd{At: h.since.Add(waitFor)})
		} else {
			seen = 1 - float32(idle-waitFor)/float32(fadeFor)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	defer paint.PushOpacity(gtx.Ops, seen).Pop()
	defer op.Affine(f32.AffineId().Offset(b.offset.Add(at.Mul(k)))).Push(gtx.Ops).Pop()
	size := gtx.Dp(pointerSize)
	b.icon(gtx, "cursor.svg", size, changedColor, image.Pt(-size/4, -size/4))
	dims, name := boardText(gtx, th, h.name, pointerText, gtx.Dp(160))
	pad := image.Pt(gtx.Dp(8), gtx.Dp(3))
	pill := image.Rectangle{Max: dims.Size.Add(pad.Mul(2))}.Add(image.Pt(size/2, size*3/4))
	paint.FillShape(gtx.Ops, changedColor, clip.UniformRRect(pill, gtx.Dp(8)).Op(gtx.Ops))
	defer op.Offset(pill.Min.Add(pad)).Push(gtx.Ops).Pop()
	name.Add(gtx.Ops)
}

func easeOut(t float32) float32 { return 1 - float32(math.Pow(float64(1-t), 3)) }

func easeInOut(t float32) float32 { return t * t * (3 - 2*t) }
