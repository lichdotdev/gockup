package gockup

import (
	"fmt"
	"image"
	"slices"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/lichdotdev/gockup/dsl"
)

// presentRoom is what the presented screen leaves free above and below it,
// for the bars, in dp.
const presentRoom = 72

// presentRadius rounds the presented screen's corners, in dp.
const presentRadius = 12

// presented are the screens presenting goes through: the page's, in order.
func (a *studio) presented() []string {
	var out []string
	for _, sc := range a.boardScreens() {
		out = append(out, sc.Name)
	}
	return out
}

// present starts presenting at the selected screen, or moves to name.
func (a *studio) present(name string) {
	if a.file == nil || a.file.Screen(name) == nil {
		return
	}
	a.presenting, a.picked, a.menu = name, nil, ""
}

// presentStep moves by step through the page's screens, stopping at its ends.
func (a *studio) presentStep(step int) {
	names := a.presented()
	if i := slices.Index(names, a.presenting); i >= 0 && i+step >= 0 && i+step < len(names) {
		a.presenting = names[i+step]
	}
}

// presentExit goes back to the board, the screen presented last selected.
func (a *studio) presentExit() {
	if a.presenting == "" {
		return
	}
	a.selKind, a.selName = dsl.ScreenDecl, a.presenting
	a.board.focus, a.presenting = a.presenting, ""
}

// presentScreen is the page while presenting: the screen alone, the way back
// at the top, where it is in the page at the bottom.
func (a *studio) presentScreen() string {
	names := a.presented()
	i := slices.Index(names, a.presenting)
	prev, next := mutedColor, mutedColor
	prevGo, nextGo := "", ""
	if i > 0 {
		prev, prevGo = "#dccfc7", "present-prev"
	}
	if i >= 0 && i < len(names)-1 {
		next, nextGo = "#dccfc7", "present-next"
	}
	var b strings.Builder
	b.WriteString(`screen "present" { Overlay align=nw {` + "\n")
	b.WriteString(`Box color="#0e0b0a" fill=true { Spacer }` + "\nPresented\n")
	b.WriteString(`Inset left=16 top=16 { Pill top=6 bottom=6 left=8 right=14 { Flex axis=horizontal align=center spacing=8 { Keycap text="Esc"` +
		` Text text="Back to the board" size=13 color="#9c8d84" goto="present-exit" } } }` + "\n")
	fmt.Fprintf(&b, "Inset bottom=16 { Flex axis=vertical { Spacer weight=1\nFlex axis=horizontal { Spacer weight=1\n"+
		"Pill top=4 bottom=4 left=4 right=4 { Flex axis=horizontal align=center spacing=6 {\n"+
		"Box radius=999 goto=%q { Inset all=6 { Image src=\"chevron-left.svg\" width=16 color=%q } }\n"+
		"Text text=%q size=14 bold=true\nText text=%q size=12 color=%q\n"+
		"Box radius=999 goto=%q { Inset all=6 { Image src=\"chevron-right.svg\" width=16 color=%q } }\n"+
		"} }\nSpacer weight=1 } } }\n",
		prevGo, prev, a.presenting, fmt.Sprintf("%d / %d", i+1, len(names)), mutedColor, nextGo, next)
	b.WriteString("} }\n")
	return b.String()
}

// layoutPresented lays the presented screen out alone; the arrow keys go
// through the page.
func (a *studio) layoutPresented(gtx layout.Context) layout.Dimensions {
	// in a field they move its cursor
	for !a.writing(gtx) {
		ev, ok := gtx.Event(key.Filter{Name: key.NameLeftArrow}, key.Filter{Name: key.NameRightArrow})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			if e.Name == key.NameLeftArrow {
				a.act("present-prev")
			} else {
				a.act("present-next")
			}
		}
	}
	sc := a.file.Screen(a.presenting)
	if sc == nil {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	return layoutAlone(gtx, a.sess, sc, 0)
}

// layoutAlone lays sc out live in the middle of the window right of left, in
// pixels, at its own size, smaller when it does not fit.
func layoutAlone(gtx layout.Context, sess *Session, sc *dsl.Screen, left int) layout.Dimensions {
	room := gtx.Constraints.Max
	size := image.Pt(gtx.Dp(unit.Dp(sc.Width)), gtx.Dp(unit.Dp(sc.Height)))
	free := room.Sub(image.Pt(left, 2*gtx.Dp(presentRoom)))
	k := min(1, float32(free.X)/float32(size.X), float32(free.Y)/float32(size.Y))
	at := f32.Pt(float32(left), 0).Add(layout.FPt(room.Sub(image.Pt(left, 0))).Sub(layout.FPt(size).Mul(k)).Mul(0.5))
	w := gtx.Dp(1)
	edge := image.Rectangle{Min: at.Round(), Max: at.Add(layout.FPt(size).Mul(k)).Round()}.Inset(-w)
	// under the screen, not stroked as the board's: a 1px stroke there falls on half pixels and fades
	paint.FillShape(gtx.Ops, frameEdge, clip.UniformRRect(edge, int(float32(gtx.Dp(presentRadius))*k)+w).Op(gtx.Ops))
	defer op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(k, k)).Offset(at)).Push(gtx.Ops).Pop()
	defer clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(presentRadius)).Push(gtx.Ops).Pop()
	fgtx := gtx
	fgtx.Constraints = layout.Exact(size)
	sess.Layout(fgtx, sc)
	return layout.Dimensions{Size: room}
}
