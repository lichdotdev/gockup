package gockup

import (
	"fmt"
	"strings"

	"github.com/lichdotdev/gockup/dsl"
)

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
	var walk func(n *dsl.Node, depth int)
	walk = func(n *dsl.Node, depth int) {
		key := "layer" + groupSep + label + groupSep + fmt.Sprint(n.Off)
		folded := a.folded[key]
		chev, chevColor, fold := chevron(folded), mutedColor, "fold:"+key
		if len(n.Children) == 0 || depth == 0 {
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
			n.Type, layerDetail(n), icon, iconColor, indent+16*depth, chev, chevColor, bg, color, fold, fmt.Sprintf("layer:%d", n.Off))
		if folded {
			return
		}
		for _, c := range n.Children {
			walk(c, depth+1)
		}
	}
	walk(sc.Root, 0)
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
