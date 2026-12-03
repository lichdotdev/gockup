package gockup

import (
	"image"
	"image/color"
	"slices"
	"strconv"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

const (
	// all in dp
	flagHeight, flagGap = 22, 4
	flagIcon, flagPlay  = 12, 10
	flagPad             = 8
	// flagRoom is how wide a flag may be over a frame narrower than it.
	flagRoom = 160
	// markMin is the narrowest frame with room for the route mark.
	markMin   = 44
	badgeSize = 16
	ringRoom  = 3
	ringRound = 5
	// veilAlpha dims the frames a lit journey does not go through.
	veilAlpha = 0xa0
)

var (
	flagBg     = color.NRGBA{R: 0x1a, G: 0x16, B: 0x14, A: 0xff}
	flagBorder = color.NRGBA{R: 0x3a, G: 0x30, B: 0x2b, A: 0xff}
	flagLitBg  = color.NRGBA{R: 0x3a, G: 0x20, B: 0x19, A: 0xff}
)

// journeyFlag is a journey's, over the screen it starts at.
type journeyFlag struct{ name, from string }

// boardHit is a part of the board a click on does action.
type boardHit struct {
	rect   image.Rectangle
	action string
}

type areaKey struct {
	screen  string
	version int
	px      float32
}

type iconKey struct {
	name  string
	size  int
	color color.NRGBA
}

// icon draws one of the app's icons, size pixels wide, its corner at at.
func (b *board) icon(gtx layout.Context, name string, size int, col color.NRGBA, at image.Point) {
	key := iconKey{name, size, col}
	img, ok := b.icons[key]
	if !ok {
		data, _ := appIconFS.ReadFile("appicons/" + name)
		drawn, err := raster(name, data, image.Pt(size, size))
		if err != nil {
			return
		}
		tint(drawn, col)
		img = paint.NewImageOp(drawn)
		if b.icons == nil {
			b.icons = map[iconKey]paint.ImageOp{}
		}
		b.icons[key] = img
	}
	defer op.Offset(at).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: image.Pt(size, size)}.Push(gtx.Ops).Pop()
	img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// boardText records a line of text at most width pixels wide.
func boardText(gtx layout.Context, th *material.Theme, text string, col color.NRGBA, width int) (layout.Dimensions, op.CallOp) {
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: col}.Add(gtx.Ops)
	ink := m.Stop()
	m = op.Record(gtx.Ops)
	gtx.Constraints = layout.Constraints{Max: image.Pt(max(width, 0), gtx.Dp(40))}
	dims := widget.Label{MaxLines: 1}.Layout(gtx, th.Shaper, font.Font{Typeface: "sans-serif"}, 12, text, ink)
	return dims, m.Stop()
}

// titleMarks draws what a frame's title has of the journeys: the step's number
// before it, with one lit, or the route mark at its end. It returns what they
// take of the title's room, left and right.
func (b *board) titleMarks(gtx layout.Context, th *material.Theme, screen string, r image.Rectangle) (left, right int) {
	mid := r.Min.Y - gtx.Dp(frameTitle) - gtx.Sp(8)
	if b.way != nil {
		i := b.way.step(screen)
		if i < 0 || !b.way.ordered {
			return 0, 0
		}
		d := gtx.Dp(badgeSize)
		dims, call := boardText(gtx, th, strconv.Itoa(i+1), color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}, gtx.Dp(40))
		w := max(d, dims.Size.X+gtx.Dp(8))
		at := image.Pt(r.Min.X, mid-d/2)
		paint.FillShape(gtx.Ops, accent, clip.UniformRRect(image.Rectangle{Min: at, Max: at.Add(image.Pt(w, d))}, d/2).Op(gtx.Ops))
		st := op.Offset(at.Add(image.Pt((w-dims.Size.X)/2, (d-dims.Size.Y)/2))).Push(gtx.Ops)
		call.Add(gtx.Ops)
		st.Pop()
		return w + gtx.Dp(6), 0
	}
	if !b.onWay[screen] || r.Dx() < gtx.Dp(markMin) {
		return 0, 0
	}
	s := gtx.Dp(flagIcon)
	at := image.Pt(r.Max.X-s, mid-s/2)
	b.icon(gtx, "route.svg", s, accent, at)
	b.hits = append(b.hits, boardHit{image.Rectangle{Min: at, Max: at.Add(image.Pt(s, s))}.Inset(-gtx.Dp(4)), "journeys-on:" + screen})
	return 0, s + gtx.Dp(6)
}

// flagsRoom is how high the flags of a frame stand over its title, the most
// there are, for Fit to leave them in sight.
func (b *board) flagsRoom(gtx layout.Context) int {
	over, most := map[string]int{}, 0
	for _, f := range b.flags {
		over[f.from]++
		most = max(most, over[f.from])
	}
	return most * gtx.Dp(flagHeight+flagGap)
}

// layoutFlags draws each journey's flag over the screen it starts at, one
// over the other: a click on one lights it, on its play tries it.
func (b *board) layoutFlags(gtx layout.Context, th *material.Theme, screens []*dsl.Screen, rects []image.Rectangle, titleH int) {
	h, gap, pad := gtx.Dp(flagHeight), gtx.Dp(flagGap), gtx.Dp(flagPad)
	icon, play := gtx.Dp(flagIcon), gtx.Dp(flagPlay)
	over := map[string]int{}
	for _, f := range b.flags {
		i := slices.IndexFunc(screens, func(sc *dsl.Screen) bool { return sc.Name == f.from })
		if i < 0 {
			continue
		}
		over[f.from]++
		r := rects[i]
		at := image.Pt(r.Min.X, r.Min.Y-titleH-over[f.from]*(h+gap))
		bg, border, col := flagBg, flagBorder, frameTitleColor
		if f.name == b.lit {
			bg, border, col = flagLitBg, accent, textColor
		}
		dims, call := boardText(gtx, th, f.name, col, max(r.Dx(), gtx.Dp(flagRoom))-2*pad-2*gap-icon-play)
		box := image.Rectangle{Min: at, Max: at.Add(image.Pt(dims.Size.X+2*pad+2*gap+icon+play, h))}
		if !box.Overlaps(image.Rectangle{Max: b.size}) || !titleFits(box, rects, i) ||
			slices.ContainsFunc(b.hits, func(h boardHit) bool { return h.rect.Overlaps(box) }) {
			continue
		}
		pill := clip.UniformRRect(box, h/2)
		paint.FillShape(gtx.Ops, bg, pill.Op(gtx.Ops))
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: pill.Path(gtx.Ops), Width: float32(gtx.Dp(1))}.Op())
		b.icon(gtx, "route.svg", icon, accent, at.Add(image.Pt(pad, (h-icon)/2)))
		st := op.Offset(at.Add(image.Pt(pad+icon+gap, (h-dims.Size.Y)/2))).Push(gtx.Ops)
		call.Add(gtx.Ops)
		st.Pop()
		b.icon(gtx, "play.svg", play, col, image.Pt(box.Max.X-pad-play, at.Y+(h-play)/2))
		split := box.Max.X - pad - play - gap
		b.hits = append(b.hits,
			boardHit{image.Rect(box.Min.X, box.Min.Y, split, box.Max.Y), "light:" + f.name},
			boardHit{image.Rect(split, box.Min.Y, box.Max.X, box.Max.Y), "try:" + f.name})
	}
}

// layoutWay draws the lit journey over the frames: a ring around what is
// clicked on each screen, and an arrow from it to the screen it opens.
func (b *board) layoutWay(gtx layout.Context, screens []*dsl.Screen, rects []image.Rectangle, px float32) {
	at := map[string]int{}
	for i, sc := range screens {
		at[sc.Name] = i
	}
	var arrows []flowArrow
	asked := false
	for _, s := range b.way.steps {
		if s.prev < 0 {
			continue
		}
		i, ok := at[b.way.steps[s.prev].screen]
		if !ok {
			continue
		}
		from := rects[i]
		// one screen measured a frame: laying a journey's out at once is felt
		areas, ok := b.areasOf(screens[i], px, !asked)
		if !ok && !asked {
			asked = true
		}
		if s.link < len(areas) && !areas[s.link].Empty() {
			a := areas[s.link]
			lo := layout.FPt(rects[i].Min).Add(layout.FPt(a.Min).Mul(b.zoom))
			hi := layout.FPt(rects[i].Min).Add(layout.FPt(a.Max).Mul(b.zoom))
			from = image.Rectangle{Min: lo.Round(), Max: hi.Round()}.Inset(-gtx.Dp(ringRoom))
			ring := clip.UniformRRect(from, min(gtx.Dp(ringRound), from.Dx()/2, from.Dy()/2))
			paint.FillShape(gtx.Ops, accent, clip.Stroke{Path: ring.Path(gtx.Ops), Width: float32(gtx.Dp(unit.Dp(2)))}.Op())
		}
		if j, ok := at[s.screen]; ok && !rects[i].Overlaps(rects[j]) {
			ends := slices.Clone(rects)
			ends[i] = from
			arrows = append(arrows, flowBetween(ends, i, j, 0, true))
		}
	}
	layoutFlow(gtx, arrows)
	if asked {
		gtx.Execute(op.InvalidateCmd{})
	}
}

// areasOf is where sc's gotos are, in the layout's pixels; ok is false when
// they were not known yet, and they are measured now only if measure says.
func (b *board) areasOf(sc *dsl.Screen, px float32, measure bool) (areas []image.Rectangle, ok bool) {
	key := areaKey{sc.Name, b.contents[sc.Name].version, px}
	if areas, ok := b.areas[key]; ok {
		return areas, true
	}
	if !measure || b.measure == nil {
		return nil, b.measure == nil
	}
	if b.areas == nil {
		b.areas = map[areaKey][]image.Rectangle{}
	}
	b.areas[key] = b.measure(sc, px)
	return b.areas[key], false
}

// hitAt is the action of what is at p, "" when it is none of the journeys'.
func (b *board) hitAt(p f32.Point) string {
	for _, h := range slices.Backward(b.hits) {
		if p.Round().In(h.rect) {
			return h.action
		}
	}
	return ""
}
