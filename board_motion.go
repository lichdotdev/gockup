package gockup

import (
	"image"
	"image/color"
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget/material"
)

// How a frame the model changed comes in (DESIGN.md › What the model changes).
const (
	arriveFor  = 250 * time.Millisecond  // a new screen fades and grows in
	arriveGrow = 0.94                    // the scale it grows from
	sweepFor   = 600 * time.Millisecond  // a band down an edited screen
	sweepBand  = 70                      // dp
	pulseFor   = 500 * time.Millisecond  // the outline's glow, after either
	lapFor     = 1600 * time.Millisecond // the light once round the outline
	lapLight   = 30                      // dp, the light's radius
	// workingFor is how long after a write the model counts as still at work:
	// its next write usually comes sooner.
	workingFor = 3 * time.Second
)

// motion is a frame the model changed, since when, and whether it is new.
type motion struct {
	at    time.Time
	added bool
}

// modelChanged marks the frames the model changed for their motion, the last one as
// the one it is at work on.
func (b *board) modelChanged(now time.Time, added, edited []string) {
	if b.motion == nil {
		b.motion = map[string]motion{}
	}
	for _, name := range added {
		b.motion[name] = motion{now, true}
		b.working = name
	}
	for _, name := range edited {
		b.motion[name] = motion{now, false}
		b.working = name
	}
	b.workingUntil = now.Add(workingFor)
}

// arrival is how far a new frame has come in, 0 to 1; 1 once in.
func (b *board) arrival(name string, now time.Time) float32 {
	m, ok := b.motion[name]
	if !ok || !m.added {
		return 1
	}
	return min(1, float32(now.Sub(m.at))/float32(arriveFor))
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

// layoutMotion draws what goes over a changed frame r: the band sweeping down
// an edited one, then the glow round either, and the light running round the
// one the model is at work on.
func (b *board) layoutMotion(gtx layout.Context, name string, r image.Rectangle, radius int) {
	m, ok := b.motion[name]
	if !ok {
		return
	}
	now := gtx.Now
	since := now.Sub(m.at)
	intro := arriveFor
	if !m.added {
		intro = sweepFor
		if since < sweepFor {
			b.layoutSweep(gtx, r, radius, float32(since)/float32(sweepFor))
		}
	}
	if since >= intro && since < intro+pulseFor {
		t := float32(since-intro) / float32(pulseFor)
		w := gtx.Dp(8)
		glow := changedColor
		glow.A = uint8(float32(0x40) * (1 - t))
		ring := clip.UniformRRect(r.Inset(-w/2-gtx.Dp(1)), radius+w/2)
		paint.FillShape(gtx.Ops, glow, clip.Stroke{Path: ring.Path(gtx.Ops), Width: float32(w)}.Op())
	}
	working := name == b.working && now.Before(b.workingUntil)
	if working {
		b.layoutLap(gtx, r, radius, float32(now.Sub(m.at)%lapFor)/float32(lapFor))
	}
	if working || since < intro+pulseFor {
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	delete(b.motion, name)
}

func (b *board) layoutSweep(gtx layout.Context, r image.Rectangle, radius int, t float32) {
	band := gtx.Dp(sweepBand)
	y := r.Min.Y - band + int(easeOut(t)*float32(r.Dy()+band))
	defer clip.UniformRRect(r, radius).Push(gtx.Ops).Pop()
	tint, line := changedColor, changedColor
	tint.A, line.A = 0x1a, 0x99
	paint.FillShape(gtx.Ops, tint, clip.Rect{Min: image.Pt(r.Min.X, y), Max: image.Pt(r.Max.X, y+band)}.Op())
	paint.FillShape(gtx.Ops, line, clip.Rect{Min: image.Pt(r.Min.X, y+band), Max: image.Pt(r.Max.X, y+band+gtx.Dp(2))}.Op())
}

// layoutLap lights the outline near the point t of the way round it,
// clockwise from the top left corner.
func (b *board) layoutLap(gtx layout.Context, r image.Rectangle, radius int, t float32) {
	at := roundRect(r, t)
	l := float32(gtx.Dp(lapLight))
	defer clip.Ellipse{Min: at.Sub(f32.Pt(l, l)).Round(), Max: at.Add(f32.Pt(l, l)).Round()}.Push(gtx.Ops).Pop()
	w := gtx.Dp(2)
	outline := clip.UniformRRect(r.Inset(-w/2), radius+w/2)
	paint.FillShape(gtx.Ops, lapColor, clip.Stroke{Path: outline.Path(gtx.Ops), Width: float32(w)}.Op())
}

// lapColor is the light running round the frame the model is at work on.
var lapColor = color.NRGBA{R: 0xc8, G: 0xf7, B: 0xe1, A: 0xff}

// roundRect is the point t of the way round r's edge, 0 to 1, clockwise from
// its top left corner.
func roundRect(r image.Rectangle, t float32) f32.Point {
	w, h := float32(r.Dx()), float32(r.Dy())
	d := t * 2 * (w + h)
	o := layout.FPt(r.Min)
	switch {
	case d < w:
		return o.Add(f32.Pt(d, 0))
	case d < w+h:
		return o.Add(f32.Pt(w, d-w))
	case d < 2*w+h:
		return o.Add(f32.Pt(w-(d-w-h), h))
	}
	return o.Add(f32.Pt(0, h-(d-2*w-h)))
}

func easeOut(t float32) float32 { return 1 - float32(math.Pow(float64(1-t), 3)) }

// dotsLap is how long the toast's dots take to pulse one after the other.
const dotsLap = 900 * time.Millisecond

// layoutWorking draws three dots in col pulsing one after the other.
func layoutWorking(gtx layout.Context, col color.NRGBA) layout.Dimensions {
	d, gap := gtx.Dp(5), gtx.Dp(3)
	t := float32(gtx.Now.UnixNano()%int64(dotsLap)) / float32(dotsLap)
	for i := range 3 {
		// each dot is brightest a third of the lap after the one before
		phase := t - float32(i)/3
		phase -= float32(math.Floor(float64(phase)))
		c := col
		c.A = uint8(float32(col.A) * (0.25 + 0.75*float32(math.Max(0, math.Cos(float64(phase)*2*math.Pi)))))
		x := i * (d + gap)
		paint.FillShape(gtx.Ops, c, clip.Ellipse{Min: image.Pt(x, 0), Max: image.Pt(x+d, d)}.Op(gtx.Ops))
	}
	gtx.Execute(op.InvalidateCmd{})
	return layout.Dimensions{Size: image.Pt(3*d+2*gap, d)}
}

// shimmerFor is how long the band of light takes across the title of the
// frame the model is at work on; shimmerBand its half width, dp.
const (
	shimmerFor  = 1400 * time.Millisecond
	shimmerBand = 28
)

// layoutTitleShimmer runs a band of light across the title, of size, of the
// frame the model is at work on, as chats do over "Thinking".
func (b *board) layoutTitleShimmer(gtx layout.Context, th *material.Theme, name string, at f32.Point, width int, size image.Point) {
	m, ok := b.motion[name]
	if !ok || name != b.working || !gtx.Now.Before(b.workingUntil) {
		return
	}
	half := float32(gtx.Dp(shimmerBand))
	t := float32(gtx.Now.Sub(m.at)%shimmerFor) / float32(shimmerFor)
	cx := -half + t*(float32(size.X)+2*half)
	origin := image.Pt(int(at.X), int(at.Y)-size.Y-gtx.Dp(frameTitle))
	fade := changedColor
	fade.A = 0
	for _, side := range [][2]float32{{cx - half, cx}, {cx + half, cx}} {
		// each half fades from its outer edge to the bright middle
		rec := op.Record(gtx.Ops)
		paint.LinearGradientOp{Stop1: f32.Pt(side[0], 0), Color1: fade, Stop2: f32.Pt(side[1], 0), Color2: changedColor}.Add(gtx.Ops)
		gradient := rec.Stop()
		lo, hi := min(side[0], side[1]), max(side[0], side[1])
		cl := clip.Rect{Min: origin.Add(image.Pt(int(lo), 0)), Max: origin.Add(image.Pt(int(hi)+1, size.Y))}.Push(gtx.Ops)
		drawFrameTitle(gtx, th, name, at, width, gradient)
		cl.Pop()
	}
	gtx.Execute(op.InvalidateCmd{})
}
