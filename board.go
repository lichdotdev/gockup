package gockup

import (
	"cmp"
	"hash/maphash"
	"image"
	"image/color"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	xdraw "golang.org/x/image/draw"

	"github.com/lichdotdev/gockup/dsl"
)

const (
	minZoom, maxZoom = 0.1, 4.0
	// liveZoom is where the frames stop drawing from snapshots: rendering one
	// at that size took a GPU a tenth of a second or more.
	liveZoom = 1
	// maxWaitingLive is how many frames may wait for their snapshot and draw
	// live till it comes; more than that, and none does: one costs the GPU
	// 20ms or so, and a board shows dozens.
	maxWaitingLive = 2
	// maxBigRenders is how many of the full size snapshots render at a time,
	// so the ones a write asks for do not wait for a whole board's.
	maxBigRenders = 4
	// bigsLimit is the pixels of those, in bytes: some 70 screens of 1440x900.
	bigsLimit = 512 << 20
	// bigHalvings is how many times one is halved, for liveZoom's size down to
	// an eighth of it.
	bigHalvings = 3
	// gestureRest is how long after its last event a pan, a zoom or a drag is
	// over: longer than the gap between two notches of a wheel.
	gestureRest = 150 * time.Millisecond
	// maxPictureSide bounds the picture of a live frame, in pixels: the
	// off-screen window grows to it and stays.
	maxPictureSide = 4096
	// zoomStep is one press of − or +, or one notch of Ctrl+wheel.
	zoomStep = 1.25
	// fitMargin leaves room around the frames when Fit frames them all.
	fitMargin = 0.9
	// dotSpacing and the flashlight's radius are in dp, on the screen.
	dotSpacing      = 20
	flashlightRange = 150
	// frameTitle is the gap, in dp, between a frame's title and its screen.
	frameTitle = 8
	// frameRadius rounds a frame's corners, in the screen's dp, so it scales with the zoom.
	frameRadius = 12
	// dotRadius and dotGrow, the extra radius of a fully lit dot, are in dp.
	dotRadius, dotGrow = 1.1, 0.5
	// dragSlop is how far, in dp, a press moves before it drags, so a click
	// on a frame's widget stays a click.
	dragSlop = 4
	// boardRowWidth is where the board starts a new row of screens, in dp.
	boardRowWidth = 2400
)

var (
	dotColor        = color.NRGBA{R: 0x46, G: 0x3a, B: 0x34, A: 0xff}
	dotLit          = color.NRGBA{R: 0xff, G: 0x5f, B: 0x3d, A: 0xff}
	frameTitleColor = color.NRGBA{R: 0x9c, G: 0x8d, B: 0x84, A: 0xff}
	accent          = color.NRGBA{R: 0xff, G: 0x5f, B: 0x3d, A: 0xff}
)

// tool is what a drag on the board does, as in Figma: Move (V) drags frames,
// Hand (H, or Space or Ctrl held) only pans.
type tool int

const (
	toolMove tool = iota
	toolHand
	// toolNote places a note where the board is clicked, then goes back to Move.
	toolNote
)

// board is a project's canvas: every screen as a frame over a dotted ground
// whose dots light up around the pointer. With Move a click selects a frame
// and a drag moves it; a drag on the ground, any drag with Hand, or a scroll
// pans; Ctrl+scroll and the zoom bar zoom. The selected frame is laid out
// live, the others are drawn from snapshots rendered off screen, so panning
// and dragging do not redraw every screen's text each frame.
type board struct {
	// zoom is 0 until the first Fit.
	zoom float32
	// offset is where the board's origin sits on the canvas, in pixels.
	offset  f32.Point
	pointer f32.Point
	hover   bool
	tool    tool
	// space and ctrl held turn any tool into the hand for a moment
	space, ctrl bool
	// writing is whether the focus is in a text field, set by the caller:
	// space and the tools' letters are then its text.
	writing bool
	// a press: where it went down and last moved, the frame it grabbed ("" pans).
	// moved tells a drag from a click.
	pressed    bool
	from, last f32.Point
	grab       string
	moved      bool
	// dragAt is the grabbed frame's place while it is dragged, in dp;
	// grabAt where it was, for the other picked frames moving with it.
	dragAt, grabAt f32.Point
	// picked are the frames selected together, two or more, set by the
	// caller; a press on the bare board draws a box to pick frames, marquee,
	// from where the press went down to boxTo.
	picked map[string]bool
	// pickedAt are the picked frames' places when a drag of them began
	pickedAt map[string]f32.Point
	marquee  bool
	boxTo    f32.Point
	// size is the canvas at the last frame, for the zoom bar's actions, and px
	// its pixels per dp.
	size image.Point
	px   float32
	// flow is what layoutFlowOnce drew last, and flowOf from what.
	flow   op.CallOp
	flowOf flowKey
	// covered is how much of the board, in pixels from its left and top
	// edges, the floating sidebar and top bar hide; Fit and focus leave it out.
	covered image.Point
	// outlined are the screens the model changed, outlined until seen.
	outlined map[string]bool
	// edits are the frames the model wrote that its pointer, model, has not
	// shown yet.
	edits map[string]*edit
	model hand
	// overs are drawn anew in the frames that replay the rest of the window.
	overs []*over
	fit   bool
	// focus is a screen to center, picked in the sidebar.
	focus string
	// frames are where the last frame drew each screen, for hit tests.
	frames []boardFrame

	// notes are where the last frame drew each note, for hit tests; editRect
	// the note being written.
	notes    []boardNote
	editRect image.Rectangle
	edit     *noteEdit
	// selNote is the note clicked last, which Delete deletes; noteGrab the one
	// a press is on, noteClickAt when, to tell a double click that opens it.
	selNote, noteGrab string
	noteClickAt       time.Duration
	noteOpen          string

	// What the caller acts on, then clears: a frame clicked, a frame dropped,
	// a note to write (an empty one deletes it), moved or deleted.
	clicked   string
	dropped   string
	droppedAt f32.Point
	// a frame Shift+clicked; the frames a box was let go over (boxed, none
	// for a click on the bare board), boxAdd when Shift held, to add them;
	// the picked frames' places after a drag that moved them all.
	toggled     string
	boxed       []string
	boxDone     bool
	boxAdd      bool
	droppedAll  map[string]f32.Point
	noteSaved   *noteDraft
	noteMoved   *noteDraft
	noteDeleted string

	// cover is the tag over the live frames that are not selected
	cover byte

	// flags are the project's journeys, onWay the screens they go through,
	// and lit the one shown, its way over the frames; none when way is nil.
	flags []journeyFlag
	onWay map[string]bool
	lit   string
	way   *way
	// hits are where the last frame drew the flags and the route marks, and
	// did the action of one clicked, which the caller does, then clears.
	hits []boardHit
	did  string
	// areas are where the screens' gotos are, which measure finds.
	areas   map[areaKey][]image.Rectangle
	measure func(sc *dsl.Screen, px float32) []image.Rectangle
	icons   map[iconKey]paint.ImageOp

	dots    paint.ImageOp
	dotsKey image.Point

	// render draws a screen off screen at scale pixels per dp, laid out at the
	// window's px per dp so every zoom shows the same layout; nil lays every
	// frame out live. invalidate asks for the frame that shows a snapshot.
	render     func(sc *dsl.Screen, px, scale float32) (*image.RGBA, error)
	invalidate func()
	// version counts the project's loads; contents is what each screen draws
	// and the load that last changed it, for a write to render again only the
	// screens it changes.
	version  int
	contents map[string]screenContent
	// snaps are the frames at the zoom's scale; bigs, in full size, what a
	// zoom shows, shrunk, till those come.
	snaps, bigs *snapshots
	// waiting is how many frames in the window wait for their snapshot.
	waiting int
	// gestureAt is the last event of a pan, a zoom or a drag, and moving
	// whether it is still under way: the frames then draw from what is ready.
	gestureAt time.Time
	moving    bool
	// pictures are the live frames, by screen, as the gesture under way found
	// them.
	pictures map[string]*framePicture
}

// framePicture is a live frame's own pixels, what was typed and clicked in it
// included, which a snapshot, drawn by another session, does not have.
type framePicture struct {
	version int
	// snap is nil till the picture is drawn.
	snap atomic.Pointer[snapshot]
}

// screenContent is a fingerprint of all a screen draws, and the board's
// version that brought it.
type screenContent struct {
	print   uint64
	version int
}

var contentSeed = maphash.MakeSeed()

// contentPrint fingerprints what sc draws with reg: its expanded nodes, not
// where they are written, and the assets they show.
func contentPrint(reg *Registry, sc *dsl.Screen, assets map[string][]byte) uint64 {
	var h maphash.Hash
	h.SetSeed(contentSeed)
	maphash.WriteComparable(&h, reg)
	maphash.WriteComparable(&h, image.Pt(sc.Width, sc.Height))
	maphash.WriteComparable(&h, sc.Theme)
	for _, p := range sc.State {
		maphash.WriteComparable(&h, [2]string{p.Name, p.Value.Plain()})
	}
	var walk func(n *dsl.Node)
	walk = func(n *dsl.Node) {
		maphash.WriteComparable(&h, n.Type)
		maphash.WriteComparable(&h, image.Pt(len(n.Props), len(n.Children)))
		for _, p := range n.Props {
			maphash.WriteComparable(&h, p.Name)
			maphash.WriteComparable(&h, p.Value)
		}
		if src, ok := n.Prop("src"); ok && n.Type == ImageNode {
			h.Write(assets[src.Str])
		}
		for _, prop := range dsl.MotionProps {
			if v, ok := n.Prop(prop); ok {
				if m := sc.Motions[v.Str]; m != nil {
					h.WriteString(m.Source)
				}
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(sc.Root)
	return h.Sum64()
}

// loaded takes the prints of a new load's screens, by name; the ones drawn as
// before keep their snapshots.
func (b *board) loaded(prints map[string]uint64) {
	b.version++
	contents := make(map[string]screenContent, len(prints))
	for name, print := range prints {
		c := screenContent{print, b.version}
		if old, ok := b.contents[name]; ok && old.print == c.print {
			c = old
		}
		contents[name] = c
	}
	b.contents = contents
	maps.DeleteFunc(b.areas, func(k areaKey, _ []image.Rectangle) bool { return contents[k.screen].version != k.version })
	if b.snaps != nil {
		drawn := func(name string) bool { _, ok := contents[name]; return ok }
		b.snaps.keep(drawn)
		b.bigs.keep(drawn)
	}
}

// snapshots are a board's, by screen, and the renders under way. Opening
// another project starts new ones; a render still under way ends in the old.
type snapshots struct {
	// halvings is how many smaller sizes each comes with.
	halvings int

	mu   sync.Mutex
	done map[string]snapshot
	asks map[string]*snapAsk
}

// snapAsk is the snapshot a screen waits for, the last one asked for: a
// screen has one render under way at a time, which then goes on to it.
type snapAsk struct {
	sc        *dsl.Screen
	key       snapKey
	render    func(sc *dsl.Screen, px, scale float32) (*image.RGBA, error)
	rendering bool
}

func newSnapshots(halvings int) *snapshots {
	return &snapshots{halvings: halvings, done: map[string]snapshot{}, asks: map[string]*snapAsk{}}
}

func (s *snapshots) of(sc *dsl.Screen, want snapKey, render func(sc *dsl.Screen, px, scale float32) (*image.RGBA, error), invalidate func()) snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	done, ask := s.done[sc.Name], s.asks[sc.Name]
	if ask == nil && done.key == want || ask != nil && ask.key == want {
		return done
	}
	if ask == nil {
		ask = &snapAsk{}
		s.asks[sc.Name] = ask
	}
	ask.sc, ask.key, ask.render = sc, want, render
	if !ask.rendering {
		ask.rendering = true
		go s.run(sc.Name, ask, invalidate)
	}
	return done
}

// last is the screen's last snapshot, asking for none, and how many renders
// are under way.
func (s *snapshots) last(name string) (snapshot, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rendering := 0
	for _, ask := range s.asks {
		if ask.rendering {
			rendering++
		}
	}
	return s.done[name], rendering
}

// keep drops the snapshots of the other screens.
func (s *snapshots) keep(screen func(name string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.done, func(name string, _ snapshot) bool { return !screen(name) })
}

// run renders ask, and what it became meanwhile, till it is up to date. One
// that fails stays asked for, so the next frame does not try it again.
func (s *snapshots) run(name string, ask *snapAsk, invalidate func()) {
	for {
		s.mu.Lock()
		sc, key, render := ask.sc, ask.key, ask.render
		s.mu.Unlock()
		img, err := render(sc, key.px, key.scale)
		var done snapshot
		if err == nil {
			done = newSnapshot(key, img, s.halvings)
		}
		s.mu.Lock()
		if err == nil {
			s.done[name] = done
		}
		current := ask.key == key
		if current {
			ask.rendering = false
			if err == nil {
				delete(s.asks, name)
			}
		}
		s.mu.Unlock()
		if invalidate != nil {
			invalidate()
		}
		if current {
			return
		}
	}
}

type snapKey struct {
	version int
	px      float32
	scale   float32
}

type snapshot struct {
	key snapKey
	img paint.ImageOp
	pix *image.RGBA
	// half is the same at half the scale, if kept.
	half *snapshot
}

func newSnapshot(key snapKey, img *image.RGBA, halvings int) snapshot {
	s := snapshot{key: key, img: paint.NewImageOp(img), pix: img}
	if halvings > 0 {
		size := img.Bounds().Size()
		small := image.NewRGBA(image.Rect(0, 0, (size.X+1)/2, (size.Y+1)/2))
		xdraw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), xdraw.Src, nil)
		key.scale /= 2
		half := newSnapshot(key, small, halvings-1)
		s.half = &half
	}
	return s
}

// shrunk is the smallest of s's sizes that is at least at scale: a board
// drawn from the full ones sent the GPU hundreds of megabytes.
func (s snapshot) shrunk(scale float32) snapshot {
	for s.half != nil && s.half.key.scale >= scale {
		s = *s.half
	}
	return s
}

// paint draws s with its corner at at, scale pixels per dp.
func (s snapshot) paint(ops *op.Ops, at f32.Point, scale float32) {
	k := scale / s.key.scale
	defer op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(k, k)).Offset(at)).Push(ops).Pop()
	s.img.Add(ops)
	paint.PaintOp{}.Add(ops)
}

// snapScale is the pixels per dp a snapshot is rendered at: the zoom rounded
// up to a quarter of an octave, so a snapshot has at most a fifth more
// pixels a side than it shows. Rounding up to a power of two rendered up to
// four times the pixels, the most of a snapshot's wait.
func snapScale(zoom, pxPerDp float32) float32 {
	b := float32(math.Pow(2, math.Ceil(4*math.Log2(float64(zoom)))/4))
	return pxPerDp * min(max(b, 0.125), 2)
}

// snapshotOf returns the screen's last snapshot, of any version and scale, a
// zero one for none, and asks for one at want when that is not it.
func (b *board) snapshotOf(sc *dsl.Screen, want snapKey) snapshot {
	if b.snaps == nil {
		b.snaps, b.bigs = newSnapshots(0), newSnapshots(bigHalvings)
	}
	return b.snaps.of(sc, want, b.render, b.invalidate)
}

type boardFrame struct {
	name  string
	place f32.Point // dp
	rect  image.Rectangle
}

// boardPlaces lays the screens out in rows on the board, in dp, but for the
// ones dragged somewhere, which stay where stored says. The rows go around the
// dragged frames, so a screen with no place never lands on one, as a new
// frame in Figma takes free space.
func boardPlaces(screens []*dsl.Screen, stored map[string][2]float32) []f32.Point {
	gap := boardGap(screens)
	out := make([]f32.Point, len(screens))
	var taken []image.Rectangle // with the gap around, so frames keep apart
	for i, sc := range screens {
		if at, ok := stored[sc.Name]; ok {
			out[i] = f32.Pt(at[0], at[1])
			min := image.Pt(int(math.Floor(float64(at[0]))), int(math.Floor(float64(at[1]))))
			taken = append(taken, image.Rectangle{Min: min.Sub(gap), Max: min.Add(image.Pt(sc.Width, sc.Height)).Add(gap)})
		}
	}
	var at image.Point
	rowH, rowW := 0, rowWidth(screens)
	for i, sc := range screens {
		if _, ok := stored[sc.Name]; ok {
			continue
		}
		size := image.Pt(sc.Width, sc.Height)
		for {
			if at.X > 0 && at.X+size.X > rowW {
				at = image.Pt(0, at.Y+max(rowH, 1)+gap.Y)
				rowH = 0
			}
			r := image.Rectangle{Min: at, Max: at.Add(size)}
			hit := slices.IndexFunc(taken, r.Overlaps)
			if hit < 0 {
				break
			}
			at.X = taken[hit].Max.X
		}
		out[i] = f32.Pt(float32(at.X), float32(at.Y))
		taken = append(taken, image.Rectangle{Min: at.Sub(gap), Max: at.Add(size).Add(gap)})
		rowH = max(rowH, size.Y)
		at.X += size.X + gap.X
	}
	return out
}

// statesPerRow is how many states of a screen sit side by side under it.
const statesPerRow = 3

// flowPlaces lays screens out as the user's journey, in dp: the screens a
// goto leads to in the column after the one leading there, left to right,
// from the first screen and then from each screen nothing leads to; the states
// of a screen ("Login – error" of "Login") in rows under it, not stops of the
// journey.
func flowPlaces(screens []*dsl.Screen) map[string]f32.Point {
	byName := map[string]*dsl.Screen{}
	for _, sc := range screens {
		byName[sc.Name] = sc
	}
	owner := func(name string) string {
		if base, _, ok := strings.Cut(name, " – "); ok && byName[base] != nil {
			return base
		}
		return name
	}
	var bases []string
	states := map[string][]*dsl.Screen{}
	next := map[string][]string{}
	led := map[string]bool{}
	for _, sc := range screens {
		o := owner(sc.Name)
		if o == sc.Name {
			bases = append(bases, o)
		} else {
			states[o] = append(states[o], sc)
		}
		for _, to := range gotos(sc.Root) {
			if t := owner(to); byName[to] != nil && t != o && !slices.Contains(next[o], t) {
				next[o] = append(next[o], t)
				led[t] = true
			}
		}
	}
	depth := map[string]int{}
	walk := func(root string) {
		if _, ok := depth[root]; ok {
			return
		}
		depth[root] = 0
		for queue := []string{root}; len(queue) > 0; queue = queue[1:] {
			for _, t := range next[queue[0]] {
				if _, ok := depth[t]; !ok {
					depth[t] = depth[queue[0]] + 1
					queue = append(queue, t)
				}
			}
		}
	}
	if len(bases) > 0 {
		walk(bases[0])
	}
	for _, b := range bases {
		if !led[b] {
			walk(b)
		}
	}
	for _, b := range bases {
		walk(b)
	}

	// a screen on no journey, nothing leading to it or from it, goes in rows
	// under the journeys rather than a column of its own
	alone := func(b string) bool { return !led[b] && len(next[b]) == 0 }
	gap := boardGap(screens)
	out := map[string]f32.Point{}
	x, bottom := 0, 0
	for d := 0; ; d++ {
		var column []string
		for _, b := range bases {
			if depth[b] == d && !alone(b) {
				column = append(column, b)
			}
		}
		if len(column) == 0 {
			break
		}
		y, width := 0, 0
		for _, b := range column {
			sc := byName[b]
			out[b] = f32.Pt(float32(x), float32(y))
			width = max(width, sc.Width)
			y += sc.Height + gap.Y
			for i := 0; i < len(states[b]); i += statesPerRow {
				rowX, rowH := x, 0
				for _, st := range states[b][i:min(i+statesPerRow, len(states[b]))] {
					out[st.Name] = f32.Pt(float32(rowX), float32(y))
					rowX += st.Width + gap.X
					rowH = max(rowH, st.Height)
				}
				width = max(width, rowX-gap.X-x)
				y += rowH + gap.Y
			}
		}
		// twice the gap between the journey's steps, to tell them from a screen's states
		x += width + 2*gap.X
		bottom = max(bottom, y)
	}
	var rest []*dsl.Screen
	for _, b := range bases {
		if alone(b) {
			rest = append(rest, byName[b])
			rest = append(rest, states[b]...)
		}
	}
	for i, p := range boardPlaces(rest, nil) {
		out[rest[i].Name] = p.Add(f32.Pt(0, float32(bottom)))
	}
	return out
}

// gotos lists the screens a node and its children lead to.
func gotos(n *dsl.Node) []string {
	var out []string
	for _, n := range gotoNodes(n) {
		v, _ := n.Prop(dsl.GotoProp)
		out = append(out, v.Str)
	}
	return out
}

// gotoNodes are the nodes a click on opens a screen, in the order written.
func gotoNodes(n *dsl.Node) []*dsl.Node {
	if n == nil {
		return nil
	}
	var out []*dsl.Node
	if v, ok := n.Prop(dsl.GotoProp); ok && v.Kind == dsl.String && v.Str != "" {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, gotoNodes(c)...)
	}
	return out
}

// rowWidth is where the board starts a new row of these screens: past
// boardRowWidth, or past four of the widest, so wide screens still share rows.
func rowWidth(screens []*dsl.Screen) int {
	w := 0
	for _, sc := range screens {
		w = max(w, sc.Width)
	}
	return max(boardRowWidth, 4*w+3*boardGap(screens).X)
}

// boardGap is the room between frames, in dp: a tenth of the widest screen
// across, a fifth of the tallest down, so a frame's title still fits above it
// when Fit zooms far out; 2*overviewGap at least.
func boardGap(screens []*dsl.Screen) image.Point {
	var big image.Point
	for _, sc := range screens {
		big = image.Pt(max(big.X, sc.Width), max(big.Y, sc.Height))
	}
	return image.Pt(max(2*overviewGap, big.X/10), max(2*overviewGap, big.Y/5))
}

// fitTo returns the zoom and offset framing a box of size (dp) on a canvas
// of pixels, at pxPerDp.
func fitTo(box f32.Point, canvas image.Point, pxPerDp float32) (float32, f32.Point) {
	if box.X <= 0 || box.Y <= 0 || canvas.X <= 0 || canvas.Y <= 0 {
		return 1, f32.Point{}
	}
	z := fitMargin * min(float32(canvas.X)/(box.X*pxPerDp), float32(canvas.Y)/(box.Y*pxPerDp))
	z = clampZoom(z)
	off := f32.Pt((float32(canvas.X)-box.X*pxPerDp*z)/2, (float32(canvas.Y)-box.Y*pxPerDp*z)/2)
	return z, off
}

func clampZoom(z float32) float32 { return min(max(z, minZoom), maxZoom) }

// changedColor outlines a frame the model changed.
var changedColor = color.NRGBA{R: 0x34, G: 0xe0, B: 0x8f, A: 0xff}

// outlineColor is the outline of a frame, if it has one: the selected one's,
// or the one of a frame the model changed.
func (b *board) outlineColor(name, selected string) (color.NRGBA, bool) {
	switch {
	case b.way != nil && b.way.step(name) >= 0:
		return accent, true
	case b.way != nil && name == selected:
		// coral is the journey's while one is lit
		return frameTitleColor, true
	case name == selected, b.picked[name]:
		return accent, true
	case b.outlined[name]:
		return changedColor, true
	}
	return color.NRGBA{}, false
}

// middle is the center of the board's part nothing covers, in pixels.
func (b *board) middle() f32.Point {
	return layout.FPt(b.covered.Add(b.size)).Mul(0.5)
}

// zoomAt scales by factor keeping the board point under at still.
func (b *board) zoomAt(at f32.Point, factor float32) {
	z := clampZoom(b.zoom * factor)
	b.offset = at.Sub(at.Sub(b.offset).Mul(z / b.zoom))
	b.zoom = z
}

// dotGlow is how lit a dot is, 0 to 1, at dist pixels from the pointer.
func dotGlow(dist, radius float32) float32 {
	t := max(0, 1-dist/radius)
	return t * t * (3 - 2*t) // smoothstep: a soft edge
}

func mix(a, b color.NRGBA, t float32) color.NRGBA {
	m := func(x, y uint8) uint8 { return uint8(float32(x) + (float32(y)-float32(x))*t) }
	return color.NRGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: m(a.A, b.A)}
}

const anyModifier = key.ModCtrl | key.ModCommand | key.ModShift | key.ModAlt | key.ModSuper

// flashlight reports whether the dots light up around the pointer: over the
// bare board only. Over a frame the board still has the pointer; over the
// floating UI (the app's Surfaces) it has left the board.
func (b *board) flashlight() bool {
	if !b.hover {
		return false
	}
	at := b.pointer.Round()
	return !slices.ContainsFunc(b.frames, func(f boardFrame) bool { return at.In(f.rect) })
}

func (b *board) hand() bool { return b.tool == toolHand || b.space || b.ctrl }

// events reads the keys and the pointer; it reports whether the zoom or the
// tool in hand changed, which the zoom bar and the tool bar show.
func (b *board) events(gtx layout.Context) bool {
	zoomed := false
	for {
		// no Focus: the shortcuts work wherever the window's focus is, but for
		// the ones a text field writes
		// Optional: a key arriving with a modifier down does not match a filter
		// that leaves it out, and a real Ctrl press carries Ctrl itself; V and H
		// take Shift (Caps Lock) but not Ctrl, so Ctrl+V stays a paste
		ev, ok := gtx.Event(
			key.Filter{Name: key.NameSpace, Optional: anyModifier},
			key.Filter{Name: key.NameCtrl, Optional: anyModifier},
			key.Filter{Name: "V", Optional: key.ModShift},
			key.Filter{Name: "H", Optional: key.ModShift},
			key.Filter{Name: "N", Optional: key.ModShift},
		)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok {
			continue
		}
		switch {
		case e.Name == key.NameSpace:
			b.space, zoomed = e.State == key.Press && !b.writing, true
		case e.Name == key.NameCtrl:
			b.ctrl, zoomed = e.State == key.Press, true
		case b.writing:
		case e.State == key.Press && e.Name == "V":
			b.tool, zoomed = toolMove, true
		case e.State == key.Press && e.Name == "H":
			b.tool, zoomed = toolHand, true
		case e.State == key.Press && e.Name == "N":
			b.tool, zoomed = toolNote, true
		}
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target:  b,
			Kinds:   pointer.Move | pointer.Drag | pointer.Press | pointer.Release | pointer.Cancel | pointer.Scroll | pointer.Enter | pointer.Leave,
			ScrollX: pointer.ScrollRange{Min: -math.MaxInt32, Max: math.MaxInt32},
			ScrollY: pointer.ScrollRange{Min: -math.MaxInt32, Max: math.MaxInt32},
		})
		if !ok {
			return zoomed
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Move, pointer.Drag, pointer.Enter, pointer.Press:
			// a Cancel or Leave carries no position worth lighting
			b.pointer, b.hover = e.Position, true
		case pointer.Leave, pointer.Cancel:
			b.hover = false
		}
		switch e.Kind {
		case pointer.Press:
			// the keys come to the board once it is clicked, but for the note
			// being written, whose field keeps them
			if b.edit == nil || !e.Position.Round().In(b.editRect) {
				gtx.Execute(key.FocusCmd{Tag: b})
			}
			if e.Buttons.Contain(pointer.ButtonPrimary) || e.Buttons.Contain(pointer.ButtonTertiary) {
				b.pressed, b.from, b.last, b.moved, b.grab = true, e.Position, e.Position, false, ""
				// the middle button always pans, and so does a press with Ctrl down
				// even when the board has not got the keys yet
				panning := b.hand() || e.Buttons.Contain(pointer.ButtonTertiary) || e.Modifiers.Contain(key.ModCtrl)
				switch {
				case panning:
				case b.tool == toolNote:
					b.commitNote()
					b.startNote(e.Position, pxPerDp(gtx))
					b.pressed, zoomed = false, true
				case b.hitAt(e.Position) != "":
					b.commitNote()
					b.did, b.pressed = b.hitAt(e.Position), false
				case b.pressNote(e.Position, e.Time):
				default:
					for _, f := range slices.Backward(b.frames) {
						if e.Position.Round().In(f.rect) {
							b.grab, b.dragAt, b.grabAt = f.name, f.place, f.place
							b.pickedAt = b.pickedPlaces()
							break
						}
					}
					switch {
					case b.grab != "" && e.Modifiers.Contain(key.ModShift):
						b.toggled, b.grab, b.pressed = b.grab, "", false
					case b.grab == "":
						b.marquee, b.boxTo, b.boxAdd = true, e.Position, e.Modifiers.Contain(key.ModShift)
					}
				}
			}
		case pointer.Drag:
			if !b.pressed {
				break
			}
			if d := e.Position.Sub(b.from); !b.moved && max(abs(d.X), abs(d.Y)) < float32(gtx.Dp(dragSlop)) {
				break
			}
			b.moved, b.gestureAt = true, gtx.Now
			step := e.Position.Sub(b.last)
			b.last = e.Position
			if b.marquee {
				b.boxTo = e.Position
				break
			}
			if b.grab == "" && b.noteGrab == "" {
				b.offset = b.offset.Add(step)
			} else {
				b.dragAt = b.dragAt.Add(step.Mul(1 / (b.zoom * pxPerDp(gtx))))
			}
		case pointer.Release:
			if b.pressed && b.noteGrab != "" {
				b.releaseNote(pxPerDp(gtx))
			}
			switch {
			case b.pressed && b.marquee:
				b.boxed, b.boxDone = nil, true
				if b.moved {
					b.boxed = b.inBox()
				}
			case b.pressed && b.grab != "" && b.moved && b.picked[b.grab]:
				b.droppedAll = b.movedPicked()
			case b.pressed && b.grab != "":
				// a frame dragged is selected too, as in Figma
				b.clicked = b.grab
				if b.moved {
					b.dropped, b.droppedAt = b.grab, b.dragAt
				}
			}
			b.pressed, b.marquee = false, false
		case pointer.Cancel:
			b.pressed, b.marquee = false, false
		case pointer.Scroll:
			b.gestureAt = gtx.Now
			if e.Modifiers.Contain(key.ModShortcut) {
				f := float32(zoomStep)
				if e.Scroll.Y > 0 {
					f = 1 / f
				}
				b.zoomAt(e.Position, f)
				zoomed = true
			} else {
				b.offset = b.offset.Sub(e.Scroll)
			}
		}
	}
}

// layoutDots paints the ground from a texture of dots drawn once per canvas
// size, then only the dots around the pointer again, lit: a few hundred
// shapes a frame instead of thousands.
func (b *board) layoutDots(gtx layout.Context) {
	sp := gtx.Dp(dotSpacing)
	rad := float32(gtx.Dp(dotRadius))
	if key := b.size.Add(image.Pt(sp, 0)); key != b.dotsKey {
		b.dots, b.dotsKey = paint.NewImageOp(dotTexture(b.size.X+2*sp, b.size.Y+2*sp, sp, rad)), key
	}
	// the dots move with the board, so panning reads as moving it
	phase := image.Pt(posMod(int(b.offset.X), sp), posMod(int(b.offset.Y), sp))
	st := op.Offset(phase.Sub(image.Pt(sp, sp))).Push(gtx.Ops)
	b.dots.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
	if !b.flashlight() {
		return
	}
	r := float32(gtx.Dp(flashlightRange))
	fsp := float32(sp)
	first := func(v, ph float32) float32 { return ph + fsp*float32(math.Ceil(float64((v-r-ph)/fsp))) }
	for y := first(b.pointer.Y, float32(phase.Y)); y <= b.pointer.Y+r; y += fsp {
		for x := first(b.pointer.X, float32(phase.X)); x <= b.pointer.X+r; x += fsp {
			d := f32.Pt(x, y).Sub(b.pointer)
			t := dotGlow(float32(math.Hypot(float64(d.X), float64(d.Y))), r)
			if t <= 0 {
				continue
			}
			rr := rad + float32(gtx.Dp(dotGrow))*t
			rect := image.Rect(int(x-rr), int(y-rr), int(x+rr+0.5), int(y+rr+0.5))
			paint.FillShape(gtx.Ops, mix(dotColor, dotLit, 0.8*t), clip.Ellipse(rect).Op(gtx.Ops))
		}
	}
}

// dotTexture draws dots sp apart, the first at (sp, sp), antialiased.
func dotTexture(w, h, sp int, rad float32) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	reach := int(rad) + 1
	for cy := sp; cy < h; cy += sp {
		for cx := sp; cx < w; cx += sp {
			for y := cy - reach; y <= cy+reach; y++ {
				for x := cx - reach; x <= cx+reach; x++ {
					if !(image.Point{x, y}).In(img.Rect) {
						continue
					}
					cov := min(max(rad+0.5-float32(math.Hypot(float64(x-cx), float64(y-cy))), 0), 1)
					c := dotColor
					img.SetRGBA(x, y, color.RGBA{R: uint8(float32(c.R) * cov), G: uint8(float32(c.G) * cov), B: uint8(float32(c.B) * cov), A: uint8(255 * cov)})
				}
			}
		}
	}
	return img
}

func posMod(v, m int) int { return ((v % m) + m) % m }

func abs(v float32) float32 { return max(v, -v) }

func pxPerDp(gtx layout.Context) float32 {
	if gtx.Metric.PxPerDp == 0 {
		return 1
	}
	return gtx.Metric.PxPerDp
}

// layout draws the board with sess; stored holds the frames dragged by hand.
// It reports whether the zoom changed, for the zoom bar's label.
func (b *board) layout(gtx layout.Context, th *material.Theme, sess *Session, screens []*dsl.Screen, stored map[string][2]float32, notes []*dsl.Note, selected string) bool {
	b.size, b.overs = gtx.Constraints.Max, nil
	zoomed := b.events(gtx)
	b.noteKeys(gtx)
	b.moving = !b.gestureAt.IsZero() && gtx.Now.Sub(b.gestureAt) < gestureRest
	if b.moving {
		gtx.Execute(op.InvalidateCmd{At: b.gestureAt.Add(gestureRest)})
	} else if len(b.model.queue) == 0 {
		b.pictures = nil
	}
	places := boardPlaces(screens, stored)
	px := pxPerDp(gtx)
	b.px = px
	if b.fit || b.zoom == 0 {
		lo, hi := f32.Pt(math.MaxFloat32, math.MaxFloat32), f32.Pt(-math.MaxFloat32, -math.MaxFloat32)
		for i, sc := range screens {
			lo = f32.Pt(min(lo.X, places[i].X), min(lo.Y, places[i].Y))
			hi = f32.Pt(max(hi.X, places[i].X+float32(sc.Width)), max(hi.Y, places[i].Y+float32(sc.Height)))
		}
		if len(screens) > 0 {
			covered := b.covered.Add(image.Pt(0, b.flagsRoom(gtx)))
			b.zoom, b.offset = fitTo(hi.Sub(lo), b.size.Sub(covered), px)
			b.offset = b.offset.Add(layout.FPt(covered)).Sub(lo.Mul(px * b.zoom))
		} else {
			b.zoom = 1
		}
		b.fit, zoomed = false, true
	}
	if b.focus != "" {
		for i, sc := range screens {
			if sc.Name == b.focus {
				mid := places[i].Add(f32.Pt(float32(sc.Width), float32(sc.Height)).Mul(0.5)).Mul(px * b.zoom)
				b.offset = b.middle().Sub(mid)
			}
		}
		b.focus = ""
	}

	defer clip.Rect{Max: b.size}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, appCanvasBg)
	b.layoutDots(gtx)
	// the frames' own handlers sit inside this area, so the board still sees
	// the pointer over them, for the flashlight and for dragging them
	event.Op(gtx.Ops, b)

	b.frames = b.frames[:0]
	titleH := gtx.Dp(frameTitle) + gtx.Sp(16)
	statuses := noteStatuses(notes)
	for i, sc := range screens {
		switch {
		case b.pressed && b.moved && b.grab == sc.Name:
			places[i] = b.dragAt
		case b.pressed && b.moved && b.picked[b.grab] && b.picked[sc.Name]:
			places[i] = places[i].Add(b.dragAt.Sub(b.grabAt))
		case b.dropped == sc.Name:
			// stored only catches up next frame: drawing the old place now
			// made the frame jump back for a frame
			places[i] = b.droppedAt
		case b.droppedAll != nil:
			if p, ok := b.droppedAll[sc.Name]; ok {
				places[i] = p
			}
		}
	}
	rects := make([]image.Rectangle, len(screens))
	for i, sc := range screens {
		at := b.offset.Add(places[i].Mul(px * b.zoom))
		size := f32.Pt(float32(gtx.Dp(unit.Dp(sc.Width))), float32(gtx.Dp(unit.Dp(sc.Height))))
		rects[i] = image.Rectangle{Min: at.Round(), Max: at.Add(size.Mul(b.zoom)).Round()}
	}
	b.moveHand(gtx, screens, rects, places, selected)
	b.waiting = 0
	for i, sc := range screens {
		if rects[i].Overlaps(image.Rectangle{Max: b.size}) && b.drawsSnapshot(sc, selected) && !b.ready(sc, px) {
			if want := b.snapKey(sc, px); b.snapshotOf(sc, want).key != want {
				b.waiting++
			}
		}
	}
	b.hits = b.hits[:0]
	if b.way == nil {
		b.layoutFlowOnce(gtx, screens, rects, selected)
	}
	for i, sc := range screens {
		place, r := places[i], rects[i]
		at := b.offset.Add(place.Mul(px * b.zoom))
		size := image.Pt(gtx.Dp(unit.Dp(sc.Width)), gtx.Dp(unit.Dp(sc.Height)))
		b.frames = append(b.frames, boardFrame{sc.Name, place, image.Rectangle{Min: r.Min.Sub(image.Pt(0, titleH)), Max: r.Max}})
		if titleFits(image.Rect(r.Min.X, r.Min.Y-titleH, r.Max.X, r.Min.Y), rects, i) {
			left, right := b.titleMarks(gtx, th, sc.Name, r)
			at, room := at.Add(f32.Pt(float32(left), 0)), r.Dx()-left-right
			dims := layoutFrameTitle(gtx, th, sc.Name, at, room)
			if s, ok := statuses[sc.Name]; ok {
				gap := gtx.Dp(6)
				layoutTitleStatus(gtx, th, s, image.Pt(int(at.X)+dims.Size.X+gap, int(at.Y)-gtx.Dp(frameTitle)-dims.Size.Y/2), room-dims.Size.X-gap)
			}
		}

		radius := int(frameRadius * px * b.zoom)
		if !r.Overlaps(image.Rectangle{Max: b.size}) {
			// off the window: neither drawn nor rendered, which zoomed in
			// left most frames' snapshots to render before the visible ones
			continue
		}
		arriving := b.layoutArriving(gtx, sc.Name, r)
		rounded := clip.UniformRRect(r, radius).Push(gtx.Ops)
		ground := sess.reg.Background
		if th, ok := sess.reg.Themes[sc.Theme]; ok {
			ground = th.Background
		}
		if snap, ok := b.frameSnapshot(sc, selected, px); ok && snap.key.scale == 0 {
			paint.FillShape(gtx.Ops, ground, clip.Rect(r).Op())
		} else if ok {
			snap.paint(gtx.Ops, at, px*b.zoom)
		} else {
			b.layoutLive(gtx, sess, sc, at, size, selected, px)
		}
		if b.edits[sc.Name] != nil {
			b.layoutOver(gtx, func(gtx layout.Context) { b.layoutBefore(gtx, sc.Name, ground, r, at, px*b.zoom) })
		}
		if b.way != nil && b.way.step(sc.Name) < 0 {
			veil := appCanvasBg
			veil.A = veilAlpha
			paint.FillShape(gtx.Ops, veil, clip.Rect(r).Op())
		}
		rounded.Pop()
		if col, ok := b.outlineColor(sc.Name, selected); ok {
			w := gtx.Dp(2)
			outline := clip.UniformRRect(r.Inset(-w/2), radius+w/2)
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: outline.Path(gtx.Ops), Width: float32(w)}.Op())
		} else if frameEdge.A > 0 {
			w := gtx.Dp(1)
			edge := clip.UniformRRect(r.Inset(-w/2), radius+w/2)
			paint.FillShape(gtx.Ops, frameEdge, clip.Stroke{Path: edge.Path(gtx.Ops), Width: float32(w)}.Op())
		}
		arriving()
	}
	if b.way != nil {
		b.layoutWay(gtx, screens, rects, px)
	}
	b.layoutFlags(gtx, th, screens, rects, titleH)
	b.renderNear(screens, rects, selected, px)
	framePlaces := make(map[string]f32.Point, len(b.frames))
	for _, f := range b.frames {
		framePlaces[f.name] = f.place
	}
	b.layoutNotes(gtx, th, notes, framePlaces)
	b.layoutOver(gtx, func(gtx layout.Context) { b.layoutHand(gtx, th, px) })
	b.layoutPicked(gtx)
	switch {
	case b.pressed && b.moved:
		pointer.CursorGrabbing.Add(gtx.Ops)
	case b.hand():
		pointer.CursorGrab.Add(gtx.Ops)
	case b.hover && b.hitAt(b.pointer) != "":
		pointer.CursorPointer.Add(gtx.Ops)
	case b.tool == toolNote:
		pointer.CursorCrosshair.Add(gtx.Ops)
	default:
		pointer.CursorDefault.Add(gtx.Ops)
	}
	return zoomed
}

// layoutLive draws a frame from its widgets or, while a gesture moves the
// board, from its picture once there is one as big as the frame.
func (b *board) layoutLive(gtx layout.Context, sess *Session, sc *dsl.Screen, at f32.Point, size image.Point, selected string, px float32) {
	area := clip.Rect{Max: size}
	r := image.Rectangle{Min: at.Round(), Max: at.Add(layout.FPt(size).Mul(b.zoom)).Round()}
	// the model's pointer is not the user's gesture: what they are at goes on
	// live under it, and so does what moves by itself
	inUse := b.writing || b.hover && b.pointer.Round().In(r) || loops(sc.Root)
	pictured := b.moving || b.model.moving && !inUse
	pictured = pictured && b.render != nil && (sc.Name == selected || b.zoom >= liveZoom)
	if !b.moving && inUse {
		delete(b.pictures, sc.Name)
	}
	version := b.contents[sc.Name].version
	pic := b.pictures[sc.Name]
	taken := pic != nil && pic.version == version
	if pictured && taken {
		if snap := pic.snap.Load(); snap != nil && snap.key.scale >= px*b.zoom {
			snap.shrunk(px*b.zoom).paint(gtx.Ops, at, px*b.zoom)
			// still laid out, to be seen nowhere: its widgets keep the focus
			// and learn that the pointer left them
			area = clip.Rect{}
		}
	}
	defer op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(b.zoom, b.zoom)).Offset(at)).Push(gtx.Ops).Pop()
	defer area.Push(gtx.Ops).Pop()
	fgtx := gtx
	fgtx.Constraints = layout.Exact(size)
	if pictured && !taken {
		// ops of its own, which the picture reads after this frame's are reset
		fgtx.Ops = new(op.Ops)
		m := op.Record(fgtx.Ops)
		sess.Layout(fgtx, sc)
		frame := m.Stop()
		frame.Add(gtx.Ops)
		b.takePicture(sc.Name, version, frame, size, px)
	} else {
		sess.Layout(fgtx, sc)
	}
	if sc.Name != selected {
		// over its widgets, so a click selects the frame and does not
		// press what it is on; the board, around, still gets it
		event.Op(gtx.Ops, &b.cover)
	}
}

// loops reports whether something in n moves all the time.
func loops(n *dsl.Node) bool {
	_, ok := n.Prop(dsl.LoopProp)
	return ok || slices.ContainsFunc(n.Children, loops)
}

// takePicture draws frame off screen, as big as it shows and at liveZoom at
// least, for the frames of the gesture to come; without one, too big or
// failed, the frame stays live.
func (b *board) takePicture(screen string, version int, frame op.CallOp, size image.Point, px float32) {
	pic := &framePicture{version: version}
	if b.pictures == nil {
		b.pictures = map[string]*framePicture{}
	}
	b.pictures[screen] = pic
	zoom := max(b.zoom, liveZoom)
	size = layout.FPt(size).Mul(zoom).Round()
	if size.X <= 0 || size.Y <= 0 || max(size.X, size.Y) > maxPictureSide {
		return
	}
	invalidate := b.invalidate
	go func() {
		ops := new(op.Ops)
		op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(zoom, zoom))).Add(ops)
		frame.Add(ops)
		img, err := shoot(ops, size)
		if err != nil {
			return
		}
		snap := newSnapshot(snapKey{version, px, px * zoom}, img, bigHalvings)
		pic.snap.Store(&snap)
		if invalidate != nil {
			invalidate()
		}
	}()
}

// covering is the smallest snapshot kept of the screen, as it is now, that
// fills its frame at the zoom without being stretched.
func (b *board) covering(sc *dsl.Screen, px float32) (snapshot, bool) {
	if b.snaps == nil {
		return snapshot{}, false
	}
	var best snapshot
	zoomed, _ := b.snaps.last(sc.Name)
	big, _ := b.bigs.last(sc.Name)
	for _, s := range []snapshot{zoomed, big.shrunk(px * b.zoom)} {
		fits := s.key.version == b.contents[sc.Name].version && s.key.px == px && s.key.scale >= px*b.zoom
		if fits && (best.key.scale == 0 || s.key.scale < best.key.scale) {
			best = s
		}
	}
	return best, best.key.scale > 0
}

// ready reports whether the gesture under way can go on without a new
// snapshot of the screen: a zoom asked for one of every frame at each step.
func (b *board) ready(sc *dsl.Screen, px float32) bool {
	_, ok := b.covering(sc, px)
	return b.moving && ok
}

// renderNear asks for what the user may go to next, once the frames in the
// window have their snapshots: those of the frames up to half a window away,
// which a drag brings in, then every screen in full size, for a zoom.
func (b *board) renderNear(screens []*dsl.Screen, rects []image.Rectangle, selected string, px float32) {
	if b.render == nil || b.zoom >= liveZoom || b.waiting > 0 || b.model.moving {
		return
	}
	window := image.Rectangle{Max: b.size}
	near := image.Rectangle{Min: b.size.Div(-2), Max: b.size.Add(b.size.Div(2))}
	for i, sc := range screens {
		if rects[i].Overlaps(near) && !rects[i].Overlaps(window) && !b.ready(sc, px) {
			if want := b.snapKey(sc, px); b.snapshotOf(sc, want).key != want {
				b.waiting++
			}
		}
	}
	if b.waiting > 0 || b.bigs == nil {
		return
	}
	b.renderBigs(screens, rects, selected, px)
}

// renderBigs asks for the screens' full size snapshots, the nearest to the
// middle of the window first, as many as bigsLimit holds.
func (b *board) renderBigs(screens []*dsl.Screen, rects []image.Rectangle, selected string, px float32) {
	order := make([]int, len(screens))
	for i := range order {
		order[i] = i
	}
	distance := func(i int) float32 {
		d := layout.FPt(rects[i].Min.Add(rects[i].Max)).Mul(0.5).Sub(b.middle())
		return d.X*d.X + d.Y*d.Y
	}
	slices.SortFunc(order, func(i, j int) int { return cmp.Compare(distance(i), distance(j)) })
	wanted, bytes := map[string]bool{}, 0
	for _, i := range order {
		sc := screens[i]
		if sc.Name == selected {
			continue
		}
		bytes += bigBytes(sc, px)
		if bytes > bigsLimit {
			b.bigs.keep(func(name string) bool { return wanted[name] })
			return
		}
		wanted[sc.Name] = true
		want := snapKey{b.contents[sc.Name].version, px, px * liveZoom}
		if big, rendering := b.bigs.last(sc.Name); big.key != want && rendering < maxBigRenders {
			b.bigs.of(sc, want, b.render, b.invalidate)
		}
	}
}

// bigBytes is the size of a screen's full size snapshot, a third more for the halved ones.
func bigBytes(sc *dsl.Screen, px float32) int {
	return int(4 * px * px * float32(sc.Width*sc.Height) * 4 / 3)
}

// frameSnapshot is the snapshot to draw a frame from. Till the one at the
// zoom's scale comes the frame is laid out live, sharp; with more than
// maxWaitingLive such frames it is another at least as big as the frame, never
// one stretched, or a zero one, for the bare ground. The selected frame, which
// takes clicks and typing, is always live, and so is every frame from liveZoom
// on, where few fit the window and a snapshot would be bigger than the window.
func (b *board) frameSnapshot(sc *dsl.Screen, selected string, px float32) (snapshot, bool) {
	if !b.drawsSnapshot(sc, selected) {
		return snapshot{}, false
	}
	if s, ok := b.covering(sc, px); ok && b.moving {
		return s, true
	}
	want := b.snapKey(sc, px)
	s := b.snapshotOf(sc, want)
	if s.key == want {
		return s, true
	}
	if b.waiting <= maxWaitingLive {
		return snapshot{}, false
	}
	big, _ := b.bigs.last(sc.Name)
	if s.key.scale < px*b.zoom || big.key.scale >= px*b.zoom && big.key.version > s.key.version {
		s = big
	}
	if s.key.scale < px*b.zoom {
		return snapshot{}, true
	}
	return s.shrunk(px * b.zoom), true
}

func (b *board) drawsSnapshot(sc *dsl.Screen, selected string) bool {
	return b.render != nil && sc.Name != selected && b.zoom < liveZoom
}

// snapKey is the snapshot a frame wants at the zoom, a thumbnail too; past
// liveZoom, where frames draw live, a thumbnail takes one at liveZoom.
func (b *board) snapKey(sc *dsl.Screen, px float32) snapKey {
	return snapKey{b.contents[sc.Name].version, px, snapScale(min(b.zoom, liveZoom), px)}
}

// titleFits reports whether frame i's title, at title, stays clear of every
// other frame: zoomed out, the rows' gap gets thinner than a title, and a
// title over the frame above is left out, as Figma does.
func titleFits(title image.Rectangle, frames []image.Rectangle, i int) bool {
	for j, f := range frames {
		if j != i && f.Overlaps(title) {
			return false
		}
	}
	return true
}

// layoutFrameTitle draws a frame's name above it, at the same text size
// whatever the zoom, as a board does; a name wider than the frame (width, in
// pixels) ends in an ellipsis rather than running over the next frame's.
func layoutFrameTitle(gtx layout.Context, th *material.Theme, name string, at f32.Point, width int) layout.Dimensions {
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: frameTitleColor}.Add(gtx.Ops)
	return drawFrameTitle(gtx, th, name, at, width, m.Stop())
}

// drawFrameTitle draws a frame's title above at, its glyphs painted with
// material.
func drawFrameTitle(gtx layout.Context, th *material.Theme, name string, at f32.Point, width int, material op.CallOp) layout.Dimensions {
	l := widget.Label{MaxLines: 1}
	tgtx := gtx
	tgtx.Constraints = layout.Constraints{Max: image.Pt(max(width, 0), gtx.Dp(40))}
	m := op.Record(gtx.Ops)
	dims := l.Layout(tgtx, th.Shaper, font.Font{Typeface: "sans-serif"}, 12, name, material)
	call := m.Stop()
	defer op.Offset(image.Pt(int(at.X), int(at.Y)-dims.Size.Y-gtx.Dp(frameTitle))).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return dims
}
