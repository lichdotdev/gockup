package gockup

import (
	"fmt"
	"image"
	"slices"
	"sort"
	"strings"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/lichdotdev/gockup/dsl"
)

// pickedEdge is how far out of the picked frames their bounds are drawn.
const pickedEdge = 4 // dp

// box is the marquee's rectangle, in pixels.
func (b *board) box() image.Rectangle {
	return image.Rectangle{Min: b.from.Round(), Max: b.boxTo.Round()}.Canon()
}

// inBox are the frames the marquee touches, titles included.
func (b *board) inBox() []string {
	var out []string
	for _, f := range b.frames {
		if f.rect.Overlaps(b.box()) {
			out = append(out, f.name)
		}
	}
	return out
}

// pickedPlaces are where the picked frames are drawn.
func (b *board) pickedPlaces() map[string]f32.Point {
	out := map[string]f32.Point{}
	for _, f := range b.frames {
		if b.picked[f.name] {
			out[f.name] = f.place
		}
	}
	return out
}

// movedPicked are the picked frames' places once the drag that moved them
// all is let go: where they were when it began, moved as far as it went.
func (b *board) movedPicked() map[string]f32.Point {
	out := map[string]f32.Point{}
	for name, p := range b.pickedAt {
		out[name] = p.Add(b.dragAt.Sub(b.grabAt))
	}
	return out
}

// layoutPicked draws the marquee being dragged, and the hairline around the
// picked frames.
func (b *board) layoutPicked(gtx layout.Context) {
	if b.marquee && b.moved {
		r := b.box()
		fill := accent
		fill.A = 0x1a
		paint.FillShape(gtx.Ops, fill, clip.Rect(r).Op())
		paint.FillShape(gtx.Ops, accent, clip.Stroke{Path: clip.Rect(r).Path(), Width: float32(gtx.Dp(1))}.Op())
	}
	var bounds image.Rectangle
	for _, f := range b.frames {
		if b.picked[f.name] {
			bounds = bounds.Union(f.rect)
		}
	}
	if bounds.Empty() {
		return
	}
	edge := accent
	edge.A = 0x80
	r := bounds.Inset(-gtx.Dp(pickedEdge))
	paint.FillShape(gtx.Ops, edge, clip.Stroke{Path: clip.Rect(r).Path(), Width: float32(gtx.Dp(1))}.Op())
}

// alignItem is a frame to align: its name and its rectangle on the board, in dp.
type alignItem struct {
	name       string
	x, y, w, h float32
}

// alignPlaces are where how puts the frames: by the edge or the middle of
// the outermost ones, or spread so the gaps between them are even.
func alignPlaces(items []alignItem, how string) map[string][2]float32 {
	if len(items) == 0 {
		return nil
	}
	minX, minY, maxX, maxY := items[0].x, items[0].y, items[0].x+items[0].w, items[0].y+items[0].h
	for _, it := range items {
		minX, minY = min(minX, it.x), min(minY, it.y)
		maxX, maxY = max(maxX, it.x+it.w), max(maxY, it.y+it.h)
	}
	out := map[string][2]float32{}
	for _, it := range items {
		x, y := it.x, it.y
		switch how {
		case "left":
			x = minX
		case "hcenter":
			x = (minX+maxX)/2 - it.w/2
		case "right":
			x = maxX - it.w
		case "top":
			y = minY
		case "vcenter":
			y = (minY+maxY)/2 - it.h/2
		case "bottom":
			y = maxY - it.h
		}
		out[it.name] = [2]float32{x, y}
	}
	switch how {
	case "dist-h":
		spread(items, out, func(it alignItem) (float32, float32) { return it.x, it.w }, 0)
	case "dist-v":
		spread(items, out, func(it alignItem) (float32, float32) { return it.y, it.h }, 1)
	}
	return out
}

// spread puts the items' gaps along one axis even, the first and the last
// where they are.
func spread(items []alignItem, out map[string][2]float32, along func(alignItem) (at, size float32), axis int) {
	sorted := slices.Clone(items)
	sort.SliceStable(sorted, func(i, j int) bool { a, _ := along(sorted[i]); b, _ := along(sorted[j]); return a < b })
	first, _ := along(sorted[0])
	lastAt, lastSize := along(sorted[len(sorted)-1])
	sizes := float32(0)
	for _, it := range sorted {
		_, s := along(it)
		sizes += s
	}
	gap := (lastAt + lastSize - first - sizes) / float32(len(sorted)-1)
	at := first
	for _, it := range sorted {
		p := out[it.name]
		p[axis] = at
		out[it.name] = p
		_, s := along(it)
		at += s + gap
	}
}

// boardPicks takes what the board's pointer picked: a Shift+click, a box let
// go; it reports whether anything changed.
func (a *studio) boardPicks() bool {
	b := &a.board
	switch {
	case b.toggled != "":
		name := b.toggled
		b.toggled = ""
		picks := a.picks()
		if i := slices.Index(picks, name); i >= 0 {
			if len(picks) > 1 {
				picks = slices.Delete(picks, i, i+1)
			}
		} else {
			picks = append(picks, name)
		}
		a.pick(picks)
	case b.boxDone:
		b.boxDone = false
		picks := b.boxed
		if b.boxAdd {
			picks = a.picks()
			for _, n := range b.boxed {
				if !slices.Contains(picks, n) {
					picks = append(picks, n)
				}
			}
		}
		if len(picks) == 0 {
			a.picked = nil
			return true
		}
		a.pick(picks)
	case b.droppedAll != nil:
		moved := map[string][2]float32{}
		for name, p := range b.droppedAll {
			moved[name] = [2]float32{p.X, p.Y}
			a.places[name] = moved[name]
		}
		b.droppedAll = nil
		a.toast = nil
		if err := a.db.Arrange(a.project, moved); err != nil {
			a.status = err.Error()
		}
	default:
		return false
	}
	return true
}

// picks are the screens selected: the picked ones, or the one.
func (a *studio) picks() []string {
	if len(a.picked) > 1 {
		return slices.Clone(a.picked)
	}
	return []string{a.selName}
}

// pick selects names, the last one the one the inspector and the sidebar
// follow.
func (a *studio) pick(names []string) {
	a.selKind, a.selName = dsl.ScreenDecl, names[len(names)-1]
	a.picked = nil
	if len(names) > 1 {
		a.picked = names
	}
	a.menu = ""
}

// pickAll selects every screen the board shows.
func (a *studio) pickAll() {
	var names []string
	for _, sc := range a.boardScreens() {
		names = append(names, sc.Name)
	}
	if len(names) > 0 {
		a.pick(names)
		a.regen()
		a.invalidate()
	}
}

// align moves the picked screens as how says: one change for Undo.
func (a *studio) align(how string) error {
	screens := a.boardScreens()
	places := boardPlaces(screens, a.places)
	var items []alignItem
	for i, sc := range screens {
		if slices.Contains(a.picked, sc.Name) {
			items = append(items, alignItem{sc.Name, places[i].X, places[i].Y, float32(sc.Width), float32(sc.Height)})
		}
	}
	if len(items) < 2 || strings.HasPrefix(how, "dist") && len(items) < 3 {
		return nil
	}
	return a.db.Arrange(a.project, alignPlaces(items, how))
}

// alignBar writes the align bar when screens are picked together.
func (a *studio) alignBar(b *strings.Builder) {
	if len(a.picked) < 2 {
		return
	}
	spread, h, v := mutedColor, "", ""
	if len(a.picked) > 2 {
		spread, h, v = "#c9c9d1", "align:dist-h", "align:dist-v"
	}
	fmt.Fprintf(b, "AlignBar count=%q spread=%q spreadH=%q spreadV=%q\n", plural(len(a.picked), "screen"), spread, h, v)
}
