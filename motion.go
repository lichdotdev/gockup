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

// appearance is when a node with a motion appeared, the frame it was last
// laid out in (one missing from its screen's last layout appears again), and
// when it started to leave, zero while it stays.
type appearance struct {
	at, left time.Time
	pass     uint64
	// ended is set once the enter's setAfter has run
	ended bool
}

// checkMotion vets an enter or exit on n: it names a motion of the file, and
// one that grows its height is not on a node a Flex sizes by weight.
func checkMotion(f *dsl.File, n *dsl.Node, p dsl.Prop) string {
	v := p.Value
	if v.Kind != dsl.String {
		return fmt.Sprintf("%s must name a motion, a string, got %s", p.Name, v)
	}
	// "" plays nothing: the default of a fragment's optional one
	if v.Str == "" {
		return ""
	}
	m := f.Motion(v.Str)
	if m == nil {
		return fmt.Sprintf("%s must name a motion of this project, got %q", p.Name, v.Str)
	}
	if _, ok := n.Prop(WeightProp); ok && m.Moves("height") {
		return fmt.Sprintf("motion %q grows the height of a node with weight, which takes the height its weight gives: put it on a node inside", v.Str)
	}
	return ""
}

func (s *Session) motionOf(n *dsl.Node, prop string) *dsl.Motion {
	v, ok := n.Prop(prop)
	if !ok || v.Kind != dsl.String {
		return nil
	}
	return s.screen.Motions[v.Str]
}

// replay makes every node with a motion appear again, as a goto opens a screen.
func (s *Session) replay() { s.appeared = nil }

// appear notes the node at path laid out now, as appearing if it was not in
// its screen's last layout or was leaving.
func (s *Session) appear(now time.Time, path string) *appearance {
	if s.appeared == nil {
		s.appeared = map[string]*appearance{}
	}
	key := s.screen.Name + "|" + path
	a := s.appeared[key]
	if a == nil || a.pass != s.lastPass || !a.left.IsZero() {
		a = &appearance{at: now}
		s.appeared[key] = a
	}
	a.pass = s.frame
	return a
}

// play lays w out at the point of m it is at, from when the node appeared;
// at its end, n's setAfter gives its state the value, where clicks can.
func (s *Session) play(gtx layout.Context, n *dsl.Node, m *dsl.Motion, a *appearance, w layout.Widget) layout.Dimensions {
	t := float64(gtx.Now.Sub(a.at)) / float64(m.Dur)
	if t < 1 {
		gtx.Execute(op.InvalidateCmd{})
	} else if after, ok := n.Prop(dsl.SetAfterProp); ok && !a.ended && s.changed != nil {
		if name, value, ok := dsl.ParseSet(after.Str); ok {
			a.ended = true
			s.clicked = n
			s.setState(name, value)
		}
	}
	return animate(gtx, m.At(t), w)
}

// leaving appends the children of a When that stopped holding which are still
// playing their exit, each backwards from when the When stopped.
func (c *Ctx) leaving(kids []Child, when *dsl.Node, at string) []Child {
	s, env := c.sess, c.env
	for i, n := range when.Children {
		m := s.motionOf(n, dsl.ExitProp)
		if m == nil {
			continue
		}
		path := fmt.Sprintf("%s/%d:%s", at, i, n.Type)
		key := s.screen.Name + "|" + path
		a := s.appeared[key]
		if a == nil || a.left.IsZero() && a.pass != s.lastPass {
			continue
		}
		if a.left.IsZero() {
			a.left = c.Gtx.Now
		}
		if c.Gtx.Now.Sub(a.left) >= m.Dur {
			delete(s.appeared, key)
			continue
		}
		a.pass = s.frame
		kids = append(kids, Child{
			Widget: func(gtx layout.Context) layout.Dimensions {
				gtx.Execute(op.InvalidateCmd{})
				t := float64(gtx.Now.Sub(a.left)) / float64(m.Dur)
				return animate(gtx, m.At(1-t), func(gtx layout.Context) layout.Dimensions { return s.layoutMoving(gtx, n, path, env, a) })
			},
			Weight: weightOf(n),
		})
	}
	return kids
}

// layoutMoving lays n out with the motions it plays while it is on its
// screen, whatever it does as it comes and goes.
func (s *Session) layoutMoving(gtx layout.Context, n *dsl.Node, path string, env *envEntry, a *appearance) layout.Dimensions {
	still := func(gtx layout.Context) layout.Dimensions { return s.layoutStill(gtx, n, path, env) }
	if m := s.motionOf(n, dsl.LoopProp); m != nil {
		var t float64
		if !s.still {
			t = float64(gtx.Now.Sub(a.at)%m.Dur) / float64(m.Dur)
			gtx.Execute(op.InvalidateCmd{})
		}
		return animate(gtx, m.At(t), still)
	}
	return still(gtx)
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
