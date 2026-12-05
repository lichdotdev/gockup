package gockup

import (
	"fmt"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"

	"github.com/lichdotdev/gockup/dsl"
)

// dragBackFor is how long a node dropped short of its dropAt takes to go back.
const dragBackFor = 200 * time.Millisecond

// dragging is a node's drag: where it was pressed, how far it is along its
// axis in px, and since when it goes back, dropped short.
type dragging struct {
	pressed  bool
	start    float32
	offset   float32
	back     time.Time
	backFrom float32
}

// checkDrag vets a drag, a dropAt and a drop on n: they go together, the
// drag on an axis, the dropAt a distance and the drop a state's value.
func checkDrag(on *dsl.Screen, n *dsl.Node, p dsl.Prop) string {
	switch p.Name {
	case dsl.DragProp:
		if p.Value.Kind != dsl.Ident || p.Value.Str != "x" && p.Value.Str != "y" {
			return fmt.Sprintf("dragAxis is the axis it follows the pointer on, x or y, got %s", p.Value)
		}
		if !hasProp(n, dsl.DropAtProp) {
			return "dragAxis needs dropAt, how far in dp it goes to be dropped: dropAt=56, or -56 up or left"
		}
	case dsl.DropAtProp:
		if !hasProp(n, dsl.DragProp) {
			return "dropAt goes with a dragAxis"
		}
		if p.Value.Kind != dsl.Number || p.Value.Num == 0 {
			return fmt.Sprintf("dropAt is how far in dp it goes to be dropped, not 0, got %s", p.Value)
		}
	case dsl.DropProp:
		if !hasProp(n, dsl.DragProp) {
			return "drop goes with a dragAxis: the state it gives a value dropped past its dropAt"
		}
		return checkSet(on, p)
	}
	return ""
}

// dragged makes n follow the pointer along its axis while pressed, drawn over
// the rest. Past its dropAt, released, it runs its drop; short of it, it goes
// back. How far it is of its dropAt drives the follows of its id.
func (s *Session) dragged(n *dsl.Node, a *appearance, w layout.Widget) layout.Widget {
	axis, ok := n.Prop(dsl.DragProp)
	if !ok {
		return w
	}
	dropAt, _ := n.Prop(dsl.DropAtProp)
	return func(gtx layout.Context) layout.Dimensions {
		d := &a.drag
		at := float32(gtx.Dp(unit.Dp(dropAt.Num)))
		if d.watch(gtx, axis.Str) && d.offset/at >= 1 {
			s.dropped(n)
		}
		if !d.back.IsZero() {
			t := float32(gtx.Now.Sub(d.back)) / float32(dragBackFor)
			if t >= 1 {
				d.back, d.offset = time.Time{}, 0
			} else {
				d.offset = d.backFrom * (1 - float32(easeOut(t)))
				gtx.Execute(op.InvalidateCmd{})
			}
		}
		if id, ok := n.Prop(dsl.IdProp); ok {
			s.drive(gtx, id.Str, float64(min(1, max(0, d.offset/at))))
		}
		move := f32.Pt(d.offset, 0)
		if axis.Str == "y" {
			move = f32.Pt(0, d.offset)
		}
		rec := op.Record(gtx.Ops)
		dims := w(gtx)
		call := rec.Stop()
		if d.offset == 0 && !d.pressed {
			call.Add(gtx.Ops)
		} else {
			// over what comes after it, as a thing picked up is
			rec := op.Record(gtx.Ops)
			off := op.Affine(f32.AffineId().Offset(move)).Push(gtx.Ops)
			call.Add(gtx.Ops)
			off.Pop()
			op.Defer(gtx.Ops, rec.Stop())
		}
		// the area stays where the node is laid out: the pointer's way is
		// measured from where it was pressed there
		defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
		defer pointer.PassOp{}.Push(gtx.Ops).Pop()
		pointer.CursorGrab.Add(gtx.Ops)
		event.Op(gtx.Ops, d)
		return dims
	}
}

// watch follows the pointer along axis, and reports whether it was released
// this frame; released, d goes back unless dropped.
func (d *dragging) watch(gtx layout.Context, axis string) (released bool) {
	along := func(p f32.Point) float32 {
		if axis == "y" {
			return p.Y
		}
		return p.X
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: d, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			return released
		}
		e, _ := ev.(pointer.Event)
		switch e.Kind {
		case pointer.Press:
			d.pressed, d.start, d.offset, d.back = true, along(e.Position), 0, time.Time{}
		case pointer.Drag:
			if d.pressed {
				d.offset = along(e.Position) - d.start
			}
		case pointer.Release, pointer.Cancel:
			if d.pressed {
				d.pressed, released = false, e.Kind == pointer.Release
				d.back, d.backFrom = gtx.Now, d.offset
			}
		}
	}
}

// dropped runs n's drop, as a click runs a set, where clicks can.
func (s *Session) dropped(n *dsl.Node) {
	v, ok := n.Prop(dsl.DropProp)
	name, value, set := dsl.ParseSet(v.Str)
	if !ok || !set || s.changed == nil {
		return
	}
	s.clicked, s.acted = n, true
	s.setState(name, value)
}
