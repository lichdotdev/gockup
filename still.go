package gockup

import (
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/lichdotdev/gockup/dsl"
)

// still is the window as it was last laid out, replayed while nothing but the
// model's pointer moves in it: a frame then costs only the pointer.
type still struct {
	ops  op.Ops
	call op.CallOp
	of   stillKey
	ok   bool
}

type stillKey struct {
	view   *dsl.Screen
	size   layout.Constraints
	metric unit.Metric
}

// frame draws the window.
func (a *studio) frame(gtx layout.Context) {
	h, s := &a.board.model, &a.still
	of := stillKey{a.view, gtx.Constraints, gtx.Metric}
	changed := a.changed.Swap(false)
	if len(h.queue) == 0 {
		s.ok = false
		a.uiSess.Layout(gtx, a.view)
		if h.moving {
			gtx.Execute(op.InvalidateCmd{})
		}
		return
	}
	if s.ok && s.of == of && !changed && !gtx.Source.Queued(gtx.Now) && h.goesOn(gtx.Now) {
		// Gio forgets the keys asked for with no Focus in a frame that does not
		// ask: this holds any of them for the next frame, which is laid out
		gtx.Event(key.Filter{Optional: anyModifier})
		for _, o := range a.board.overs {
			o.draw(gtx)
		}
	} else {
		s.ops.Reset()
		rec := gtx
		rec.Ops = &s.ops
		m := op.Record(rec.Ops)
		keep := input.KeepOp{}.Push(rec.Ops)
		a.uiSess.Layout(rec, a.view)
		keep.Pop()
		s.call, s.of, s.ok = m.Stop(), of, h.moving
	}
	s.call.Add(gtx.Ops)
	if h.moving {
		gtx.Execute(op.InvalidateCmd{})
	}
}

// over is a part of the board drawn anew in every frame that replays the rest.
type over struct {
	paint func(layout.Context)
	body  op.Ops
	// link holds nothing but the call to body: it is as long however much body
	// draws, so what was recorded calling it stays right.
	link op.Ops
}

func (o *over) draw(gtx layout.Context) op.CallOp {
	o.body.Reset()
	gtx.Ops = &o.body
	m := op.Record(gtx.Ops)
	o.paint(gtx)
	body := m.Stop()
	o.link.Reset()
	m = op.Record(&o.link)
	body.Add(&o.link)
	return m.Stop()
}

// layoutOver draws what moves with the model's pointer.
func (b *board) layoutOver(gtx layout.Context, paint func(layout.Context)) {
	if !b.model.moving {
		paint(gtx)
		return
	}
	o := &over{paint: paint}
	b.overs = append(b.overs, o)
	o.draw(gtx).Add(gtx.Ops)
}
