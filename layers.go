package gockup

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/lichdotdev/gockup/dsl"
)

// A layer is layerStep in from its parent until the deepest one's name would
// get less than layerName; the step then shrinks to fit, down to layerStepMin,
// and what still overflows scrolls sideways.
const (
	layerStep    = 16
	layerStepMin = 5
	layerName    = 100
	// layerChrome is a LayerRow's right inset, chevron, icon and the gaps between
	layerChrome = 8 + 9 + 6 + 12 + 6
	// sideTreeInset is what SidebarTree takes of the sidebar's width, both sides
	sideTreeInset = 2 * 14
)

// layerThumb is the layers' sideways scroll bar.
var layerThumb = color.NRGBA{R: 0x46, G: 0x3a, B: 0x34, A: 0xff}

// layerDetailProps are the props whose value names a layer beside its
// component, the first one a node has.
var layerDetailProps = []string{"text", "title", "label", "hint", "name", "src", "axis"}

// layerTree writes the selected screen's layers under its row, as written:
// a fragment call is one layer, its children are the ones written inside it.
func (a *studio) layerTree(b *strings.Builder, screen string, indent int) {
	i := findDecl(a.decls, dsl.ScreenDecl, screen)
	if i < 0 {
		return
	}
	sc, err := dsl.ParseWritten(a.decls[i].Text)
	if err != nil {
		return
	}
	label := a.decls[i].Label()
	if a.folded[screenFold(label)] {
		return
	}
	type layer struct {
		n      *dsl.Node
		depth  int
		folded bool
	}
	var shown []layer
	deepest := 0
	var walk func(n *dsl.Node, depth int)
	walk = func(n *dsl.Node, depth int) {
		folded := a.folded["layer"+groupSep+label+groupSep+fmt.Sprint(n.Off)]
		shown = append(shown, layer{n, depth, folded})
		deepest = max(deepest, depth)
		if folded {
			return
		}
		for _, c := range n.Children {
			walk(c, depth+1)
		}
	}
	walk(sc.Root, 0)

	view := a.sideWidth - sideTreeInset
	step := layerStep
	if deepest > 0 && indent+deepest*step+layerChrome+layerName > view {
		step = max((view-indent-layerChrome-layerName)/deepest, layerStepMin)
	}
	fmt.Fprintf(b, "LayerScroll width=%d {\nFlex axis=vertical align=stretch {\n", max(view, indent+deepest*step+layerChrome+layerName))
	defer b.WriteString("}\n}\n")
	for _, l := range shown {
		n := l.n
		key := "layer" + groupSep + label + groupSep + fmt.Sprint(n.Off)
		chev, chevColor, fold := chevron(l.folded), mutedColor, "fold:"+key
		if len(n.Children) == 0 || l.depth == 0 {
			// the root folds with the screen's row
			chevColor, fold = "#00000000", ""
		}
		icon, iconColor := "hash.svg", mutedColor
		if findDecl(a.decls, dsl.FragmentDecl, n.Type) >= 0 {
			icon, iconColor = kindIcon[dsl.FragmentDecl][0], kindIcon[dsl.FragmentDecl][1]
		}
		bg, color := "#00000000", "#bbaca3"
		if a.layer == (layerRef{label, n.Off}) {
			bg, color = pickedFaint, pickedText
		}
		fmt.Fprintf(b, "LayerRow name=%q detail=%q icon=%q iconColor=%q indent=%d chevron=%q chevronColor=%q bg=%q color=%q fold=%q open=%q\n",
			n.Type, layerDetail(n), icon, iconColor, indent+step*l.depth, chev, chevColor, bg, color, fold, fmt.Sprintf("layer:%d", n.Off))
	}
}

// layoutLayerScroll lays its child out width wide, or as wide as it is given,
// and scrolls it sideways when it is wider, with a bar under it.
func layoutLayerScroll(c *Ctx) layout.Dimensions {
	l := State[layout.List](c, nil)
	l.Axis = layout.Horizontal
	gtx := c.Gtx
	view := gtx.Constraints.Max.X
	w := max(view, gtx.Dp(c.Dp("width")))
	gtx.Constraints.Min.Y = 0
	rows := stacked(c.Children())
	dims := l.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
		return rows(gtx)
	})
	if w <= view {
		return dims
	}
	h, gap := gtx.Dp(3), gtx.Dp(4)
	length := view * view / w
	x := l.Position.Offset * (view - length) / (w - view)
	r := image.Rect(x, dims.Size.Y+gap, x+length, dims.Size.Y+gap+h)
	paint.FillShape(gtx.Ops, layerThumb, clip.UniformRRect(r, h/2).Op(gtx.Ops))
	dims.Size.Y += gap + h
	return dims
}

// screenFold is the folded key of a screen's whole layer tree, which its row
// folds.
func screenFold(label string) string { return "layer" + groupSep + label }

// layerDetail is what tells a layer from its siblings: its text, or another
// prop that names it.
func layerDetail(n *dsl.Node) string {
	for _, name := range layerDetailProps {
		if v, ok := n.Prop(name); ok && (v.Kind == dsl.String || v.Kind == dsl.Ident) {
			return strings.ReplaceAll(v.Str, "\n", " ")
		}
	}
	return ""
}
