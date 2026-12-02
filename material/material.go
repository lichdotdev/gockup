// Package material registers Gio's widget/material components with gockup.
// It doubles as the reference for writing adapters for your own design system.
package material

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup"
)

const dividerAlpha = 0x30

// System is widget/material, with its default theme, as a gockup design system.
func System() gockup.System {
	return gockup.System{Name: "material", Register: func(r *gockup.Registry) { Register(r, material.NewTheme()) }}
}

func Register(r *gockup.Registry, th *material.Theme) {
	labels := map[string]func(*material.Theme, string) material.LabelStyle{
		"H1": material.H1, "H2": material.H2, "H3": material.H3, "H4": material.H4, "H5": material.H5, "H6": material.H6,
		"Subtitle1": material.Subtitle1, "Subtitle2": material.Subtitle2,
		"Body1": material.Body1, "Body2": material.Body2, "Caption": material.Caption, "Overline": material.Overline,
	}
	for name, style := range labels {
		r.Register(name, gockup.Component{
			Doc: "text, material " + name + " style",
			Props: []gockup.Prop{
				{Name: "text", Type: gockup.String},
				{Name: "color", Type: gockup.Color, Doc: "defaults to the theme foreground"},
			},
			Layout: func(c *gockup.Ctx) layout.Dimensions {
				l := style(th, c.String("text"))
				if c.Has("color") {
					l.Color = c.Color("color")
				}
				return l.Layout(c.Gtx)
			},
		})
	}

	r.Register("Button", gockup.Component{
		Doc: "contained button",
		Props: []gockup.Prop{
			{Name: "text", Type: gockup.String},
			{Name: "background", Type: gockup.Color, Doc: "defaults to the theme contrast color"},
			{Name: "disabled", Type: gockup.Bool, Default: false},
		},
		Layout: func(c *gockup.Ctx) layout.Dimensions {
			b := material.Button(th, gockup.State[widget.Clickable](c, nil), c.String("text"))
			if c.Has("background") {
				b.Background = c.Color("background")
			}
			gtx := c.Gtx
			if c.Bool("disabled") {
				gtx = gtx.Disabled()
			}
			return b.Layout(gtx)
		},
	})

	r.Register("Editor", gockup.Component{
		Doc: "text field with an underline",
		Props: []gockup.Prop{
			{Name: "hint", Type: gockup.String},
			{Name: "text", Type: gockup.String, Doc: "initial content"},
			{Name: "singleLine", Type: gockup.Bool, Default: true},
			{Name: "password", Type: gockup.Bool, Default: false},
		},
		Layout: func(c *gockup.Ctx) layout.Dimensions {
			e := gockup.State(c, func(e *widget.Editor) { e.SetText(c.String("text")) })
			e.SingleLine = c.Bool("singleLine")
			e.Mask = 0
			if c.Bool("password") {
				e.Mask = '•'
			}
			return material.Editor(th, e, c.String("hint")).Layout(c.Gtx)
		},
	})

	r.Register("CheckBox", gockup.Component{
		Props: []gockup.Prop{
			{Name: "label", Type: gockup.String},
			{Name: "checked", Type: gockup.Bool, Default: false, Doc: "initial state"},
		},
		Layout: func(c *gockup.Ctx) layout.Dimensions {
			b := gockup.State(c, func(b *widget.Bool) { b.Value = c.Bool("checked") })
			return material.CheckBox(th, b, c.String("label")).Layout(c.Gtx)
		},
	})

	r.Register("Switch", gockup.Component{
		Props: []gockup.Prop{
			{Name: "description", Type: gockup.String, Doc: "accessibility label"},
			{Name: "on", Type: gockup.Bool, Default: false, Doc: "initial state"},
		},
		Layout: func(c *gockup.Ctx) layout.Dimensions {
			b := gockup.State(c, func(b *widget.Bool) { b.Value = c.Bool("on") })
			return material.Switch(th, b, c.String("description")).Layout(c.Gtx)
		},
	})

	r.Register("Slider", gockup.Component{
		Props: []gockup.Prop{{Name: "value", Type: gockup.Number, Default: 0.5, Doc: "initial value, 0 to 1"}},
		Layout: func(c *gockup.Ctx) layout.Dimensions {
			f := gockup.State(c, func(f *widget.Float) { f.Value = c.Number("value") })
			return material.Slider(th, f).Layout(c.Gtx)
		},
	})

	r.Register("ProgressBar", gockup.Component{
		Props: []gockup.Prop{{Name: "progress", Type: gockup.Number, Default: 0, Doc: "0 to 1"}},
		Layout: func(c *gockup.Ctx) layout.Dimensions {
			return material.ProgressBar(th, c.Number("progress")).Layout(c.Gtx)
		},
	})

	r.Register("Loader", gockup.Component{
		Doc: "indeterminate spinner",
		Layout: func(c *gockup.Ctx) layout.Dimensions {
			return material.Loader(th).Layout(c.Gtx)
		},
	})

	r.Register("Divider", gockup.Component{
		Doc: "horizontal rule",
		Layout: func(c *gockup.Ctx) layout.Dimensions {
			size := image.Pt(c.Gtx.Constraints.Max.X, c.Gtx.Dp(unit.Dp(1)))
			col := th.Fg
			col.A = dividerAlpha
			paint.FillShape(c.Gtx.Ops, col, clip.Rect{Max: size}.Op())
			return layout.Dimensions{Size: size}
		},
	})
}
