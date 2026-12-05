package gockup

import (
	"image"
	"image/color"

	"gioui.org/font/gofont"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

func registerBuiltins(r *Registry) {
	r.Register(ImageNode, imageComponent)
	r.Register("Flex", Component{
		Doc:      "lays children out in a row or column; a child with weight=N shares the free space",
		Children: true,
		Props: []Prop{
			{Name: "axis", Type: Enum, Enum: []string{"vertical", "horizontal"}},
			{Name: "spacing", Type: Number, Default: 0, Doc: "gap between children, in dp"},
			{Name: "align", Type: Enum, Enum: []string{"start", "center", "end", "baseline", "stretch"}, Doc: "cross-axis alignment; stretch makes children fill the cross axis"},
			{Name: "justify", Type: Enum, Enum: []string{"start", "end", "center", "between", "around", "evenly"}, Doc: "main-axis distribution of free space"},
		},
		Layout: layoutFlex,
	})
	r.Register("Inset", Component{
		Doc:      "adds padding around its children; a side overrides all",
		Children: true,
		Props: []Prop{
			{Name: "all", Type: Number, Default: 0, Doc: "dp"},
			{Name: "top", Type: Number, Doc: "dp"},
			{Name: "right", Type: Number, Doc: "dp"},
			{Name: "bottom", Type: Number, Doc: "dp"},
			{Name: "left", Type: Number, Doc: "dp"},
		},
		Layout: func(c *Ctx) layout.Dimensions {
			side := func(name string) unit.Dp {
				if c.Has(name) {
					return c.Dp(name)
				}
				return c.Dp("all")
			}
			in := layout.Inset{Top: side("top"), Right: side("right"), Bottom: side("bottom"), Left: side("left")}
			return in.Layout(c.Gtx, stacked(c.Children()))
		},
	})
	r.Register("Box", Component{
		Doc:      "paints a rounded background behind its children, which are stacked, and a border over them",
		Children: true,
		Props: []Prop{
			{Name: "color", Type: Color, Default: color.NRGBA{}},
			{Name: "radius", Type: Number, Default: 0, Doc: "corner radius, in dp"},
			{Name: "border", Type: Number, Default: 0, Doc: "border width, in dp, drawn inside the box"},
			{Name: "borderColor", Type: Color, Default: color.NRGBA{A: 0xff}},
			{Name: "fill", Type: Bool, Default: false, Doc: "take all the space given (a scrim over an Overlay's base, say)"},
			{Name: "clip", Type: Bool, Default: false, Doc: "cut what is in it to its rounded shape (a band a loop moves across, say)"},
		},
		Layout: func(c *Ctx) layout.Dimensions {
			col, radius := c.Color("color"), c.Gtx.Dp(c.Dp("radius"))
			kids := stacked(c.Children())
			if c.Bool("clip") {
				kids = clipped(kids, radius)
			}
			gtx := c.Gtx
			if c.Bool("fill") {
				gtx.Constraints.Min = gtx.Constraints.Max
			}
			dims := layout.Background{}.Layout(gtx,
				func(gtx layout.Context) layout.Dimensions {
					// as in CSS, a radius past half the side makes a pill, not a broken shape
					radius = min(radius, gtx.Constraints.Min.X/2, gtx.Constraints.Min.Y/2)
					rect := clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, radius)
					paint.FillShape(gtx.Ops, col, rect.Op(gtx.Ops))
					return layout.Dimensions{Size: gtx.Constraints.Min}
				},
				kids,
			)
			if w := gtx.Dp(c.Dp("border")); w > 0 {
				// the stroke is centered on its path: inset it half a width to keep it inside
				rect := clip.UniformRRect(image.Rectangle{Max: dims.Size}.Inset(w/2), max(radius-w/2, 0))
				paint.FillShape(gtx.Ops, c.Color("borderColor"), clip.Stroke{Path: rect.Path(gtx.Ops), Width: float32(w)}.Op())
			}
			return dims
		},
	})
	r.Register("Overlay", Component{
		Doc: "the first child is the base and sets the size; the others are drawn over it, aligned, " +
			"for an open menu, a dialog or a toast; Inset an overlay to move it off the edge",
		Children: true,
		Props: []Prop{
			{Name: "align", Type: Enum, Enum: []string{"center", "n", "ne", "e", "se", "s", "sw", "w", "nw"}},
		},
		Layout: layoutOverlay,
	})
	r.Register("Scroll", Component{
		Doc:      "a scrolling list of its children; takes all the space given",
		Children: true,
		Props: []Prop{
			{Name: "axis", Type: Enum, Enum: []string{"vertical", "horizontal"}},
			{Name: "spacing", Type: Number, Default: 0, Doc: "gap between children, in dp"},
			{Name: "over", Type: Number, Default: 100, Doc: "how far it scrolls, in dp, for a follow of its id to play to its end"},
		},
		Layout: func(c *Ctx) layout.Dimensions {
			l := State[layout.List](c, nil)
			l.Axis = layout.Vertical
			if c.Enum("axis") == "horizontal" {
				l.Axis = layout.Horizontal
			}
			kids, gap := c.Children(), c.Gtx.Dp(c.Dp("spacing"))
			gtx := c.Gtx
			gtx.Constraints.Min = gtx.Constraints.Max
			dims := l.Layout(gtx, len(kids), func(gtx layout.Context, i int) layout.Dimensions {
				d := kids[i].Widget(gtx)
				if i < len(kids)-1 {
					if l.Axis == layout.Vertical {
						d.Size.Y += gap
					} else {
						d.Size.X += gap
					}
				}
				return d
			})
			if id, ok := c.node.Prop(dsl.IdProp); ok {
				// shortcut: the list only knows how far it is into its first child; past
				// it, a follow is at its end. Count the children's sizes if one is needed further.
				t := 1.0
				if over := gtx.Dp(c.Dp("over")); l.Position.First == 0 && over > 0 {
					t = min(1, float64(l.Position.Offset)/float64(over))
				}
				c.sess.drive(gtx, id.Str, t)
			}
			return dims
		},
	})
	r.Register("Center", Component{
		Doc:      "centers its children in the space it is made to fill (the screen, a weight, a stretch); otherwise it is as big as they are; axis=horizontal keeps them at the top, as a reading column",
		Children: true,
		Props: []Prop{
			{Name: "axis", Type: Enum, Enum: []string{"both", "horizontal", "vertical"}},
		},
		Layout: func(c *Ctx) layout.Dimensions {
			dir := map[string]layout.Direction{"both": layout.Center, "horizontal": layout.N, "vertical": layout.W}[c.Enum("axis")]
			kids := stacked(c.Children())
			// like CSS, it fills the minimum it is handed, not all it may take
			return dir.Layout(c.Gtx, func(gtx layout.Context) layout.Dimensions {
				// N and W keep the cross axis' minimum, which would stretch the children and pin them to the edge
				gtx.Constraints.Min = image.Point{}
				return kids(gtx)
			})
		},
	})
	r.Register("Sized", Component{
		Doc:      "fixes its children's width and/or height; an axis left unset keeps the parent's constraints",
		Children: true,
		Props: []Prop{
			{Name: "width", Type: Number, Doc: "dp"},
			{Name: "height", Type: Number, Doc: "dp"},
		},
		Layout: func(c *Ctx) layout.Dimensions {
			gtx := c.Gtx
			if c.Has("width") {
				w := min(gtx.Dp(c.Dp("width")), gtx.Constraints.Max.X)
				gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
			}
			if c.Has("height") {
				h := min(gtx.Dp(c.Dp("height")), gtx.Constraints.Max.Y)
				gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = h, h
			}
			return stacked(c.Children())(gtx)
		},
	})
	r.Register(dsl.WhenNode, Component{
		Doc: "its children, laid out by its parent as if written there, only while the screen's states have these values: " +
			"When error=yes { … }, with state error=no at the screen's start",
		Children: true,
		Layout:   func(c *Ctx) layout.Dimensions { return stacked(c.Children())(c.Gtx) },
	})
	r.Register("Spacer", Component{
		Doc: "empty space",
		Props: []Prop{
			{Name: "width", Type: Number, Default: 0, Doc: "dp"},
			{Name: "height", Type: Number, Default: 0, Doc: "dp"},
		},
		Layout: func(c *Ctx) layout.Dimensions {
			return layout.Spacer{Width: c.Dp("width"), Height: c.Dp("height")}.Layout(c.Gtx)
		},
	})
}

func layoutFlex(c *Ctx) layout.Dimensions {
	f := layout.Flex{Axis: layout.Vertical}
	if c.Enum("axis") == "horizontal" {
		f.Axis = layout.Horizontal
	}
	f.Alignment = map[string]layout.Alignment{
		"start": layout.Start, "center": layout.Middle, "end": layout.End, "baseline": layout.Baseline,
	}[c.Enum("align")]
	f.Spacing = map[string]layout.Spacing{
		"start": layout.SpaceEnd, "end": layout.SpaceStart, "center": layout.SpaceSides,
		"between": layout.SpaceBetween, "around": layout.SpaceAround, "evenly": layout.SpaceEvenly,
	}[c.Enum("justify")]
	gap := c.Dp("spacing")
	stretch := c.Enum("align") == "stretch"
	var items []layout.FlexChild
	for i, ch := range c.Children() {
		if stretch {
			ch.Widget = fillCross(f.Axis, ch.Widget)
		} else {
			ch.Widget = freeCross(f.Axis, ch.Widget)
		}
		if i > 0 && gap > 0 {
			items = append(items, layout.Rigid(layout.Spacer{Width: gap, Height: gap}.Layout))
		}
		if ch.Weight > 0 {
			items = append(items, layout.Flexed(ch.Weight, ch.Widget))
		} else {
			items = append(items, layout.Rigid(ch.Widget))
		}
	}
	return f.Layout(c.Gtx, items...)
}

// clipped cuts what w draws to the rounded rectangle of its size.
func clipped(w layout.Widget, radius int) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		rec := op.Record(gtx.Ops)
		dims := w(gtx)
		call := rec.Stop()
		r := min(radius, dims.Size.X/2, dims.Size.Y/2)
		defer clip.UniformRRect(image.Rectangle{Max: dims.Size}, r).Push(gtx.Ops).Pop()
		call.Add(gtx.Ops)
		return dims
	}
}

var directions = map[string]layout.Direction{
	"center": layout.Center, "n": layout.N, "ne": layout.NE, "e": layout.E, "se": layout.SE,
	"s": layout.S, "sw": layout.SW, "w": layout.W, "nw": layout.NW,
}

func layoutOverlay(c *Ctx) layout.Dimensions {
	kids := c.Children()
	if len(kids) == 0 {
		return layout.Dimensions{}
	}
	base := kids[0].Widget(c.Gtx)
	dir := directions[c.Enum("align")]
	for _, k := range kids[1:] {
		gtx := c.Gtx
		// Direction aligns within the minimum: with none, every overlay sat at the corner
		gtx.Constraints = layout.Exact(base.Size)
		dir.Layout(gtx, k.Widget)
	}
	return base
}

func fillCross(axis layout.Axis, w layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		if axis == layout.Vertical {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		} else {
			gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
		}
		return w(gtx)
	}
}

// freeCross drops the cross-axis minimum Gio's Flex passes on, so align
// places a child as CSS would even when the Flex itself was stretched.
func freeCross(axis layout.Axis, w layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		if axis == layout.Vertical {
			gtx.Constraints.Min.X = 0
		} else {
			gtx.Constraints.Min.Y = 0
		}
		return w(gtx)
	}
}

func stacked(kids []Child) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		items := make([]layout.StackChild, len(kids))
		for i, k := range kids {
			items[i] = layout.Stacked(k.Widget)
		}
		return layout.Stack{}.Layout(gtx, items...)
	}
}

var errorTheme = func() *material.Theme {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	th.Fg = color.NRGBA{R: 0xb0, A: 0xff}
	th.TextSize = 12
	return th
}()

func errorBox(gtx layout.Context, msg string) layout.Dimensions {
	return banner(gtx, color.NRGBA{R: 0xff, G: 0xe0, B: 0xe0, A: 0xff}, errorTheme.Fg, msg)
}

func banner(gtx layout.Context, bg, fg color.NRGBA, msg string) layout.Dimensions {
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, bg, clip.Rect{Max: gtx.Constraints.Min}.Op())
			return layout.Dimensions{Size: gtx.Constraints.Min}
		},
		func(gtx layout.Context) layout.Dimensions {
			l := material.Label(errorTheme, errorTheme.TextSize, msg)
			l.Color = fg
			return layout.UniformInset(4).Layout(gtx, l.Layout)
		},
	)
}
