package gockup

import (
	"image"
	"image/color"
	"math"
	"slices"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/lichdotdev/gockup/dsl"
)

// flowColor is the arrows' between frames, but the selected frame's, which
// are the accent.
var flowColor = color.NRGBA{R: 0x6f, G: 0x62, B: 0x5b, A: 0xff}

const (
	flowWidth = 2   // dp
	flowApart = 4   // an arrow's way off the middles' line, dp
	flowDot   = 3.5 // the origin dot's radius, dp
	flowHead  = 6   // the head's arms, dp
	// navFrom is how many screens lead to one for it to be navigation, a bar
	// every screen repeats, whose arrows would bury the flow's.
	navFrom = 4
)

// flowArrow is an arrow from one frame's edge to another's: straight, or an
// arc over the top through c1 and c2 when a straight one would cross a frame.
type flowArrow struct {
	from, to f32.Point
	c1, c2   f32.Point // set for an arc
	arc      bool
	lit      bool // the selected frame's
}

// flowArrows are the arrows from each screen to every screen its gotos open,
// from where the line between their middles leaves one frame to where it
// enters the other, apart by the side of the way it goes, so that two
// screens leading to each other show two arrows; frames that overlap have
// none. Those to a screen that navFrom or more lead to are only the selected's.
func flowArrows(screens []*dsl.Screen, rects []image.Rectangle, selected string, apart float32) []flowArrow {
	at := map[string]int{}
	for i, sc := range screens {
		at[sc.Name] = i
	}
	targets := make([][]string, len(screens))
	from := map[string]int{}
	for i, sc := range screens {
		for _, to := range gotos(sc.Root) {
			if _, ok := at[to]; ok && to != sc.Name && !slices.Contains(targets[i], to) {
				targets[i] = append(targets[i], to)
				from[to]++
			}
		}
	}
	var out []flowArrow
	for i, sc := range screens {
		for _, to := range targets[i] {
			j := at[to]
			if rects[i].Overlaps(rects[j]) || from[to] >= navFrom && sc.Name != selected {
				continue
			}
			out = append(out, flowBetween(rects, i, j, apart, sc.Name == selected || to == selected))
		}
	}
	return out
}

func flowBetween(rects []image.Rectangle, i, j int, apart float32, lit bool) flowArrow {
	mid := func(r image.Rectangle) f32.Point { return layout.FPt(r.Min.Add(r.Max)).Mul(0.5) }
	a, b := mid(rects[i]), mid(rects[j])
	d := b.Sub(a)
	side := f32.Pt(-d.Y, d.X).Mul(apart / float32(math.Hypot(float64(d.X), float64(d.Y))))
	from, to := edgeToward(rects[i], a, b).Add(side), edgeToward(rects[j], b, a).Add(side)
	for k, r := range rects {
		if k != i && k != j && crosses(from, to, r) {
			return flowArc(rects[i], rects[j], lit)
		}
	}
	return flowArrow{from: from, to: to, lit: lit}
}

// flowArc goes over the top of the frames when it goes right and under them
// when it goes back left, so two screens leading to each other show two
// arcs, far enough out to clear the frames of the row between.
func flowArc(r, s image.Rectangle, lit bool) flowArrow {
	from := f32.Pt(float32(r.Min.X+r.Max.X)/2, float32(r.Min.Y))
	to := f32.Pt(float32(s.Min.X+s.Max.X)/2, float32(s.Min.Y))
	out := float32(min(r.Min.Y, s.Min.Y)) - abs(to.X-from.X)/4
	if to.X < from.X {
		from.Y, to.Y = float32(r.Max.Y), float32(s.Max.Y)
		out = float32(max(r.Max.Y, s.Max.Y)) + abs(to.X-from.X)/4
	}
	return flowArrow{from: from, to: to, c1: f32.Pt(from.X, out), c2: f32.Pt(to.X, out), arc: true, lit: lit}
}

// crosses is whether the segment from a to b goes through r's inside, by
// cutting the segment down to r one side at a time (Liang–Barsky).
func crosses(a, b f32.Point, r image.Rectangle) bool {
	d := b.Sub(a)
	lo, hi := float32(0), float32(1)
	for _, s := range [4][2]float32{
		{-d.X, a.X - float32(r.Min.X)}, {d.X, float32(r.Max.X) - a.X},
		{-d.Y, a.Y - float32(r.Min.Y)}, {d.Y, float32(r.Max.Y) - a.Y},
	} {
		p, q := s[0], s[1]
		switch {
		case p == 0 && q <= 0:
			return false
		case p < 0:
			lo = max(lo, q/p)
		case p > 0:
			hi = min(hi, q/p)
		}
	}
	return lo < hi
}

// edgeToward is where the line from c, r's middle, toward p leaves r.
func edgeToward(r image.Rectangle, c, p f32.Point) f32.Point {
	d := p.Sub(c)
	t := float32(math.MaxFloat32)
	if d.X != 0 {
		t = min(t, float32(r.Dx())/2/abs(d.X))
	}
	if d.Y != 0 {
		t = min(t, float32(r.Dy())/2/abs(d.Y))
	}
	return c.Add(d.Mul(t))
}

// layoutFlow draws the arrows under the frames: a dot where one starts, a
// line, a head where it ends. The selected frame's go over the others.
func layoutFlow(gtx layout.Context, arrows []flowArrow) {
	w := float32(gtx.Dp(flowWidth))
	dot, head := float32(gtx.Dp(flowDot)), float32(gtx.Dp(flowHead))
	for _, lit := range []bool{false, true} {
		col := flowColor
		if lit {
			col = accent
		}
		for _, a := range arrows {
			if a.lit != lit {
				continue
			}
			// the head points the way the line comes in
			d := a.to.Sub(a.from)
			if a.arc {
				d = a.to.Sub(a.c2)
			}
			n := float32(math.Hypot(float64(d.X), float64(d.Y)))
			if n < 1 {
				continue
			}
			u := d.Mul(1 / n)
			var p clip.Path
			p.Begin(gtx.Ops)
			p.MoveTo(a.from)
			if a.arc {
				p.CubeTo(a.c1, a.c2, a.to)
			} else {
				p.LineTo(a.to)
			}
			// the head's arms, 40° off the line
			back := u.Mul(-head)
			sin, cos := float32(math.Sin(0.7)), float32(math.Cos(0.7))
			p.MoveTo(a.to.Add(f32.Pt(back.X*cos-back.Y*sin, back.X*sin+back.Y*cos)))
			p.LineTo(a.to)
			p.LineTo(a.to.Add(f32.Pt(back.X*cos+back.Y*sin, -back.X*sin+back.Y*cos)))
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: w}.Op())
			o := a.from.Round()
			r := int(dot)
			paint.FillShape(gtx.Ops, col, clip.Ellipse{Min: o.Sub(image.Pt(r, r)), Max: o.Add(image.Pt(r, r))}.Op(gtx.Ops))
		}
	}
}

// flowKey is what the arrows are drawn from.
type flowKey struct {
	version  int
	rects    []image.Rectangle
	selected string
	light    color.NRGBA
	px       float32
}

// layoutFlowOnce draws the screens' arrows, the ones of the last frame while
// nothing under them moved: a window drawn for one thing that moves, the
// model's pointer say, does not find their ways again.
func (b *board) layoutFlowOnce(gtx layout.Context, screens []*dsl.Screen, rects []image.Rectangle, selected string) {
	key := flowKey{b.version, rects, selected, flowColor, b.px}
	k := b.flowOf
	if k.version != key.version || k.selected != key.selected || k.light != key.light || k.px != key.px || !slices.Equal(k.rects, rects) {
		drawn := gtx
		drawn.Ops = new(op.Ops)
		m := op.Record(drawn.Ops)
		layoutFlow(drawn, flowArrows(screens, rects, selected, float32(gtx.Dp(flowApart))))
		b.flow, b.flowOf = m.Stop(), key
	}
	b.flow.Add(gtx.Ops)
}
