package gockup

import (
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/lichdotdev/gockup/dsl"
)

// dragList is a kind's rows in the sidebar, which a drag reorders.
type dragList struct {
	// targets are where the last frame laid out the rows and group heads, in
	// the list's pixels.
	targets []dragTarget
	from    f32.Point
	pressed string // the row the pointer went down on
	drag    bool
	at      float32 // the pointer's y while dragging
}

// dragTarget is a row (item set) or a group's head (item empty) of the list.
type dragTarget struct {
	item, group string
	y0, y1      int
}

// drop is where a row dragged to y goes: into group at position to among
// its kind, and the y of the line that shows it; false when it stays.
func drop(targets []dragTarget, items []dsl.Decl, item string, y int) (group string, to, line int, ok bool) {
	if len(targets) == 0 {
		return "", 0, 0, false
	}
	t := targets[0]
	for _, c := range targets {
		if c.y0 <= y {
			t = c
		}
	}
	index := func(name string) int { return slices.IndexFunc(items, func(d dsl.Decl) bool { return d.Name == name }) }
	from := index(item)
	if from < 0 || t.item == item {
		return "", 0, 0, false
	}
	group, line = t.group, t.y0
	if t.item == "" {
		// a group's head: first in it
		to, line = slices.IndexFunc(items, func(d dsl.Decl) bool { return d.Group == t.group }), t.y1
	} else {
		to = index(t.item)
		if y >= (t.y0+t.y1)/2 {
			to, line = to+1, t.y1
		}
	}
	if to < 0 {
		return "", 0, 0, false
	}
	if from < to {
		to--
	}
	return group, to, line, from != to || items[from].Group != group
}

func (a *studio) dragListOf(kind string) *dragList {
	if a.dragLists == nil {
		a.dragLists = map[string]*dragList{}
	}
	l := a.dragLists[kind]
	if l == nil {
		l = &dragList{}
		a.dragLists[kind] = l
	}
	return l
}

// layoutDragList lays its children out one under the other, as a stretched
// vertical Flex, and drags the rows its Drag children are.
func (a *studio) layoutDragList(c *Ctx) layout.Dimensions {
	gtx, kind := c.Gtx, c.String("kind")
	l := a.dragListOf(kind)
	a.dragEvents(gtx, kind, l)
	macro := op.Record(gtx.Ops)
	var targets []dragTarget
	y := 0
	a.dragKind = kind
	for _, k := range c.Children() {
		a.dragLaid = nil
		kgtx := gtx
		kgtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
		st := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		d := k.Widget(kgtx)
		st.Pop()
		if t := a.dragLaid; t != nil {
			t.y0, t.y1 = y, y+d.Size.Y
			targets = append(targets, *t)
		}
		y += d.Size.Y
	}
	a.dragKind = ""
	call := macro.Stop()
	l.targets = targets
	size := image.Pt(gtx.Constraints.Max.X, y)
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	// under the rows, so their own clicks still work; a press on one comes
	// here too, its parent's area
	event.Op(gtx.Ops, l)
	call.Add(gtx.Ops)
	if l.drag {
		if _, _, line, ok := drop(targets, a.tabItems(dsl.DeclKind(kind)), l.pressed, int(l.at)); ok {
			h := gtx.Dp(2)
			r := image.Rect(gtx.Dp(8), line-h/2, size.X-gtx.Dp(8), line-h/2+h)
			paint.FillShape(gtx.Ops, accent, clip.UniformRRect(r, h/2).Op(gtx.Ops))
		}
		pointer.CursorGrabbing.Add(gtx.Ops)
	}
	return layout.Dimensions{Size: size}
}

func (a *studio) dragEvents(gtx layout.Context, kind string, l *dragList) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: l, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			return
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Press:
			l.pressed, l.drag, l.from = "", false, e.Position
			if e.Buttons != pointer.ButtonPrimary {
				continue
			}
			for _, t := range l.targets {
				if t.item != "" && int(e.Position.Y) >= t.y0 && int(e.Position.Y) < t.y1 {
					l.pressed = t.item
				}
			}
		case pointer.Drag:
			d := e.Position.Sub(l.from)
			if l.pressed != "" && (l.drag || d.X*d.X+d.Y*d.Y > float32(gtx.Dp(dragSlop)*gtx.Dp(dragSlop))) {
				l.drag, l.at = true, e.Position.Y
				a.regen()
				a.invalidate()
			}
		case pointer.Release:
			if l.drag {
				if group, to, _, ok := drop(l.targets, a.tabItems(dsl.DeclKind(kind)), l.pressed, int(e.Position.Y)); ok {
					a.act(fmt.Sprintf("drop:%s:%s%s%s%s%d", kind, l.pressed, groupSep, group, groupSep, to))
				}
			}
			l.pressed, l.drag = "", false
			a.regen()
			a.invalidate()
		case pointer.Cancel:
			l.pressed, l.drag = "", false
		}
	}
}

// layoutDrag lays its child out as a row of the DragList around it, faint
// while it is dragged.
func (a *studio) layoutDrag(c *Ctx) layout.Dimensions {
	item := c.String("item")
	a.dragLaid = &dragTarget{item: item, group: c.String("group")}
	if l := a.dragLists[a.dragKind]; l != nil && l.drag && item != "" && l.pressed == item {
		defer paint.PushOpacity(c.Gtx.Ops, 0.4).Pop()
	}
	return stacked(c.Children())(c.Gtx)
}

// dropAction moves the row a drag let go of: kind:name, group and position.
func (a *studio) dropAction(arg string) error {
	kind, rest, _ := strings.Cut(arg, ":")
	parts := strings.Split(rest, groupSep)
	if len(parts) != 3 {
		return fmt.Errorf("drop %q", arg)
	}
	to, err := strconv.Atoi(parts[2])
	if err != nil {
		return err
	}
	return a.db.MoveInto(a.project, dsl.DeclKind(kind), parts[0], parts[1], to)
}
