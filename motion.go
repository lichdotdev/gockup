package gockup

import (
	"fmt"
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/lichdotdev/gockup/dsl"
)

// appearance is when a node with a motion appeared, and the frame it was last
// laid out in: one missing from its screen's last layout appears again.
type appearance struct {
	at   time.Time
	pass uint64
}

// checkMotion vets an enter on n: it names a motion of the file, and one that
// grows its height is not on a node a Flex sizes by weight.
func checkMotion(f *dsl.File, n *dsl.Node, v dsl.Value) string {
	if v.Kind != dsl.String {
		return fmt.Sprintf("enter must name a motion, a string, got %s", v)
	}
	// "" plays nothing: the default of a fragment's optional one
	if v.Str == "" {
		return ""
	}
	m := f.Motion(v.Str)
	if m == nil {
		return fmt.Sprintf("enter must name a motion of this project, got %q", v.Str)
	}
	if _, ok := n.Prop(WeightProp); ok && m.Moves("height") {
		return fmt.Sprintf("motion %q grows the height of a node with weight, which takes the height its weight gives: put it on a node inside", v.Str)
	}
	return ""
}

func (s *Session) motionOf(n *dsl.Node) *dsl.Motion {
	v, ok := n.Prop(dsl.EnterProp)
	if !ok || v.Kind != dsl.String {
		return nil
	}
	return s.screen.Motions[v.Str]
}

// replay makes every node with a motion appear again, as a goto opens a screen.
func (s *Session) replay() { s.appeared = nil }

// play lays w out at the point of m it is at, from when the node appeared.
func (s *Session) play(gtx layout.Context, m *dsl.Motion, path string, w layout.Widget) layout.Dimensions {
	if s.appeared == nil {
		s.appeared = map[string]*appearance{}
	}
	key := s.screen.Name + "|" + path
	a := s.appeared[key]
	if a == nil || a.pass != s.lastPass {
		a = &appearance{at: gtx.Now}
		s.appeared[key] = a
	}
	a.pass = s.frame
	t := float64(gtx.Now.Sub(a.at)) / float64(m.Dur)
	if t < 1 {
		gtx.Execute(op.InvalidateCmd{})
	}
	return animate(gtx, m.At(t), w)
}

// animate lays w out with a motion's values: height cuts the space it takes
// from the bottom, x, y and scale (from its middle) move it over what is
// around without moving that.
func animate(gtx layout.Context, v map[string]float64, w layout.Widget) layout.Dimensions {
	rec := op.Record(gtx.Ops)
	dims := w(gtx)
	call := rec.Stop()
	full := dims.Size
	if h := v["height"]; h < 1 {
		dims.Size.Y = int(math.Round(float64(full.Y) * h))
		dims.Baseline = max(0, dims.Baseline-(full.Y-dims.Size.Y))
		defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	}
	k := float32(v["scale"])
	middle := f32.Pt(float32(full.X)/2, float32(full.Y)/2)
	move := f32.Pt(float32(gtx.Dp(unit.Dp(v["x"]))), float32(gtx.Dp(unit.Dp(v["y"]))))
	defer op.Affine(f32.AffineId().Scale(middle, f32.Pt(k, k)).Offset(move)).Push(gtx.Ops).Pop()
	defer paint.PushOpacity(gtx.Ops, float32(v["opacity"])).Pop()
	call.Add(gtx.Ops)
	return dims
}

// settleOf is how long after it opens the screen is still: a second, or the
// longest of its motions.
func settleOf(sc *dsl.Screen) time.Duration {
	settle := settleTime
	var walk func(n *dsl.Node)
	walk = func(n *dsl.Node) {
		if v, ok := n.Prop(dsl.EnterProp); ok {
			if m := sc.Motions[v.Str]; m != nil {
				settle = max(settle, m.Dur)
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(sc.Root)
	return settle
}
