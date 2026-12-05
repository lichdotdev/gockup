package gockup

import (
	"fmt"
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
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
	// pointer is the tag of its hover and press
	pointer pointed
	// drag is the tag of its drag
	drag dragging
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
	w := func(gtx layout.Context) layout.Dimensions { return s.layoutStill(gtx, n, path, env) }
	w = s.looped(n, a, w)
	w = s.followed(n, w)
	w = s.pointedAt(n, a, w)
	w = s.dragged(n, a, w)
	return w(gtx)
}

// looped plays n's loop over w, from when n appeared.
func (s *Session) looped(n *dsl.Node, a *appearance, w layout.Widget) layout.Widget {
	m := s.motionOf(n, dsl.LoopProp)
	if m == nil {
		return w
	}
	return func(gtx layout.Context) layout.Dimensions {
		var t float64
		if !s.still {
			t = float64(gtx.Now.Sub(a.at)%m.Dur) / float64(m.Dur)
			gtx.Execute(op.InvalidateCmd{})
		}
		return animate(gtx, m.At(t), w)
	}
}

// followed plays n's follow over w as far as its followId has gone.
func (s *Session) followed(n *dsl.Node, w layout.Widget) layout.Widget {
	m := s.motionOf(n, dsl.FollowProp)
	if m == nil {
		return w
	}
	id, _ := n.Prop(dsl.FollowIdProp)
	return func(gtx layout.Context) layout.Dimensions {
		return animate(gtx, m.At(s.driven[s.screen.Name+"|"+id.Str]), w)
	}
}

// pointedAt plays n's hover and press over w as the pointer comes and goes.
func (s *Session) pointedAt(n *dsl.Node, a *appearance, w layout.Widget) layout.Widget {
	hover, press := s.motionOf(n, dsl.HoverProp), s.motionOf(n, dsl.PressProp)
	if hover == nil && press == nil {
		return w
	}
	return func(gtx layout.Context) layout.Dimensions {
		p := &a.pointer
		p.watch(gtx)
		// the time since the last frame counts only while something moved: a
		// window at rest draws no frames
		since := gtx.Now.Sub(p.last)
		if p.last.IsZero() {
			since = 0
		}
		p.last = time.Time{}
		if press != nil && toward(press, &p.pressT, p.pressed, since) {
			p.last = gtx.Now
		}
		if hover != nil && toward(hover, &p.hoverT, p.over, since) {
			p.last = gtx.Now
		}
		if !p.last.IsZero() {
			gtx.Execute(op.InvalidateCmd{})
		}
		inner := w
		for _, m := range []struct {
			m *dsl.Motion
			t float64
		}{{press, p.pressT}, {hover, p.hoverT}} {
			if m.m != nil {
				in := inner
				inner = func(gtx layout.Context) layout.Dimensions { return animate(gtx, m.m.At(m.t), in) }
			}
		}
		dims := inner(gtx)
		// the area is where the node is laid out, not where its motion takes it:
		// growing under the pointer must not make it leave
		defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
		defer pointer.PassOp{}.Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, p)
		return dims
	}
}

// pointing is where a render puts the pointer, in dp, and whether it presses.
type pointing struct {
	at    f32.Point
	press bool
}

// pointed is where the pointer is to a node with a hover or a press, and how
// far each of its motions has gone, 0 to 1.
type pointed struct {
	over, pressed  bool
	hoverT, pressT float64
	last           time.Time
}

func (p *pointed) watch(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: p, Kinds: pointer.Enter | pointer.Leave | pointer.Press | pointer.Release | pointer.Cancel})
		if !ok {
			return
		}
		switch e, _ := ev.(pointer.Event); e.Kind {
		case pointer.Enter:
			p.over = true
		case pointer.Leave, pointer.Cancel:
			p.over, p.pressed = false, false
		case pointer.Press:
			p.pressed = true
		case pointer.Release:
			p.pressed = false
		}
	}
}

// toward moves *t on to 1 while on, back to 0 otherwise, by since over m's
// duration, and reports whether it has further to go.
func toward(m *dsl.Motion, t *float64, on bool, since time.Duration) bool {
	step := float64(since) / float64(m.Dur)
	if on {
		*t = min(1, *t+step)
		return *t < 1
	}
	*t = max(0, *t-step)
	return *t > 0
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

// collectIds files the nodes under n with an id in ids, and tells the ids
// written wrong or twice.
func collectIds(n *dsl.Node, ids map[string]*dsl.Node) []Problem {
	var probs []Problem
	if v, ok := n.Prop(dsl.IdProp); ok {
		p := propOf(n, dsl.IdProp)
		switch {
		case v.Kind != dsl.String || v.Str == "":
			probs = append(probs, Problem{Line: p.Line, Msg: fmt.Sprintf("id must be a name, a string, got %s", v), File: p.File})
		case ids[v.Str] != nil:
			probs = append(probs, Problem{Line: p.Line, Msg: fmt.Sprintf("id %q is on two nodes of the screen", v.Str), File: p.File})
		default:
			ids[v.Str] = n
		}
	}
	for _, c := range n.Children {
		probs = append(probs, collectIds(c, ids)...)
	}
	return probs
}

func hasProp(n *dsl.Node, name string) bool {
	_, ok := n.Prop(name)
	return ok
}

func propOf(n *dsl.Node, name string) dsl.Prop {
	for _, p := range n.Props {
		if p.Name == name {
			return p
		}
	}
	return dsl.Prop{}
}

// checkFollow vets a followId: it names the id of a Scroll of the screen, and
// a follow goes with it.
func checkFollow(n *dsl.Node, p dsl.Prop, ids map[string]*dsl.Node) string {
	if _, ok := n.Prop(dsl.FollowProp); !ok {
		return "followId goes with a follow, the motion that goes as far as it"
	}
	if p.Value.Kind == dsl.String && p.Value.Str == "" {
		return "" // the default of a fragment's optional one
	}
	if d := ids[p.Value.Str]; p.Value.Kind != dsl.String || d == nil || d.Type != "Scroll" && !hasProp(d, dsl.DragProp) {
		return fmt.Sprintf("followId must name the id of a Scroll or a node with a dragAxis of this screen, got %s", p.Value)
	}
	return ""
}

// drive tells how far the node with the id has gone, 0 to 1, for the follows
// of it; a change draws again what came before it in the frame.
func (s *Session) drive(gtx layout.Context, id string, t float64) {
	if s.driven == nil {
		s.driven = map[string]float64{}
	}
	key := s.screen.Name + "|" + id
	if s.driven[key] != t {
		s.driven[key] = t
		gtx.Execute(op.InvalidateCmd{})
	}
}

// settleOf is how long after it opens the screen is still: a second, or the
// longest of its motions that end (a hover's, from the pointer coming as it opens).
func settleOf(sc *dsl.Screen) time.Duration {
	settle := settleTime
	var walk func(n *dsl.Node)
	walk = func(n *dsl.Node) {
		for _, prop := range []string{dsl.EnterProp, dsl.HoverProp, dsl.PressProp} {
			if v, ok := n.Prop(prop); ok {
				if m := sc.Motions[v.Str]; m != nil {
					settle = max(settle, m.Dur)
				}
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(sc.Root)
	return settle
}
