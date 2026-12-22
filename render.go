package gockup

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"sync"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/lichdotdev/gockup/dsl"
)

// Load parses and validates a mockup file. A parse error leaves the file nil;
// validation problems still return the file so it can be previewed.
func (r *Registry) Load(path string) (*dsl.File, []Problem, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	return r.LoadSource(string(src), path)
}

// LoadSource is Load for src not yet written to path; path resolves its
// imports and its assets (AssetDir).
func (r *Registry) LoadSource(src, path string) (*dsl.File, []Problem, error) {
	f, err := dsl.ParseAt(src, path)
	if err != nil {
		return nil, nil, err
	}
	assets, err := AssetsBeside(path)
	if err != nil {
		return nil, nil, err
	}
	return f, append(r.Validate(f), missingAssets(f, assets)...), nil
}

// LoadDecls parses and validates a project's declarations against its
// assets, as LoadSource a file.
func (r *Registry) LoadDecls(decls []dsl.Decl, assets map[string][]byte) (*dsl.File, []Problem, error) {
	f, err := dsl.ParseDecls(decls)
	if err != nil {
		return nil, nil, err
	}
	return f, append(r.Validate(f), missingAssets(f, assets)...), nil
}

// settleTime is how far the clock moves before the frame a render keeps:
// longer than any enter animation a design system plays. A screen's own
// motions can make it longer (settleOf).
const settleTime = time.Second

// RenderPNG draws one frame of the screen offscreen; scale is pixels per dp.
func (s *Session) RenderPNG(sc *dsl.Screen, scale float32) ([]byte, error) {
	img, err := s.render(sc, scale)
	if err != nil {
		return nil, err
	}
	return encodePNG(img)
}

const (
	// overviewMaxWidth is where an overview starts a new row of screens, in pixels.
	overviewMaxWidth = 2400
	// overviewGap separates the screens of an overview, in pixels.
	overviewGap = 24
)

var overviewBg = color.NRGBA{R: 0x80, G: 0x80, B: 0x88, A: 0xff}

// RenderOverview draws the screens side by side in rows, in file order, on one
// image: a whole flow at a glance for one image's cost.
func (s *Session) RenderOverview(screens []*dsl.Screen, scale float32) ([]byte, error) {
	imgs := make([]*image.RGBA, len(screens))
	for i, sc := range screens {
		img, err := s.render(sc, scale)
		if err != nil {
			return nil, err
		}
		imgs[i] = img
	}
	return sheetPNG(imgs)
}

// RenderFramesPNG draws the screen at each of times after it opens, side by
// side on one image, in order: an animation for a reader of still pictures.
func (s *Session) RenderFramesPNG(sc *dsl.Screen, scale float32, times []time.Duration) ([]byte, error) {
	imgs, err := s.renderAt(sc, scale, scale, times)
	if err != nil {
		return nil, err
	}
	return sheetPNG(imgs)
}

func sheetPNG(imgs []*image.RGBA) ([]byte, error) {
	sizes := make([]image.Point, len(imgs))
	for i, img := range imgs {
		sizes[i] = img.Bounds().Size()
	}
	places, size := overviewPlaces(sizes)
	sheet := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(overviewBg), image.Point{}, draw.Src)
	for i, img := range imgs {
		draw.Draw(sheet, img.Bounds().Add(places[i]), img, image.Point{}, draw.Src)
	}
	return encodePNG(sheet)
}

func overviewPlaces(sizes []image.Point) ([]image.Point, image.Point) {
	return rowPlaces(sizes, overviewMaxWidth, overviewGap)
}

// rowPlaces lays boxes out left to right, gap apart, starting a row where the
// next would pass rowWidth; it returns each box's corner and the sheet's size.
func rowPlaces(sizes []image.Point, rowWidth, gap int) ([]image.Point, image.Point) {
	places := make([]image.Point, len(sizes))
	var size, at image.Point
	rowH := 0
	for i, b := range sizes {
		if at.X > 0 && at.X+b.X > rowWidth {
			at = image.Pt(0, at.Y+rowH+gap)
			rowH = 0
		}
		places[i] = at
		size = image.Pt(max(size.X, at.X+b.X), max(size.Y, at.Y+b.Y))
		rowH = max(rowH, b.Y)
		at.X += b.X + gap
	}
	return places, size
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// renderMu keeps the off-screen renders one at a time: EGL crashed making two
// GPU contexts at once (a board snapshot and render_screen, say).
var renderMu sync.Mutex

// layoutTurn keeps their layouts one at a time, so that a window drawing
// waits for one of them at most.
var layoutTurn sync.Mutex

// offscreen is kept between renders: making its GPU context costs ~50ms, a
// frame on it ~3ms. Guarded by renderMu.
var offscreen *headless.Window

// offscreenOf returns a window at least size big; a render of a smaller size
// takes its top left corner. It only grows: a new one compiles the GPU's
// shaders again, a few hundred ms.
func offscreenOf(size image.Point) (*headless.Window, error) {
	if offscreen != nil {
		if have := offscreen.Size(); size.X <= have.X && size.Y <= have.Y {
			return offscreen, nil
		}
		size = image.Pt(max(size.X, offscreen.Size().X), max(size.Y, offscreen.Size().Y))
	}
	if offscreen != nil {
		offscreen.Release()
		offscreen = nil
	}
	w, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		return nil, fmt.Errorf("headless renderer unavailable: %w", err)
	}
	offscreen = w
	return w, nil
}

// lockLayout waits for this session's turn to lay out off screen, and returns
// what gives it back.
func (s *Session) lockLayout() func() {
	layoutTurn.Lock()
	if s.layoutMu != nil {
		s.layoutMu.Lock()
	}
	return func() {
		if s.layoutMu != nil {
			s.layoutMu.Unlock()
		}
		layoutTurn.Unlock()
	}
}

func (s *Session) render(sc *dsl.Screen, scale float32) (*image.RGBA, error) {
	return s.renderLaidOutAt(sc, scale, scale)
}

// renderLaidOutAt lays the screen out at layoutPx pixels per dp and draws it
// at scale: a board snapshot keeps the window's layout at every zoom.
func (s *Session) renderLaidOutAt(sc *dsl.Screen, layoutPx, scale float32) (*image.RGBA, error) {
	// at rest: its loops at their start
	still := func(gtx layout.Context) {
		s.still = true
		defer func() { s.still = false }()
		s.Layout(gtx, sc)
	}
	imgs, err := s.renderFrames(sc, layoutPx, scale, []time.Duration{settleOf(sc)}, still)
	if err != nil {
		return nil, err
	}
	return imgs[0], nil
}

// renderAt draws the screen once for each of times, how long after it opened,
// in order: what animates is caught at those moments.
func (s *Session) renderAt(sc *dsl.Screen, layoutPx, scale float32, times []time.Duration) ([]*image.RGBA, error) {
	return s.renderFrames(sc, layoutPx, scale, times, func(gtx layout.Context) { s.Layout(gtx, sc) })
}

// renderFrames draws the screen at times, laid out by lay, which runs on the
// session's turn to lay out.
func (s *Session) renderFrames(sc *dsl.Screen, layoutPx, scale float32, times []time.Duration, lay func(layout.Context)) ([]*image.RGBA, error) {
	size := image.Pt(int(float32(sc.Width)*scale), int(float32(sc.Height)*scale))
	if size.X <= 0 || size.Y <= 0 {
		// the GPU panics on an empty framebuffer
		return nil, fmt.Errorf("screen %q at scale %g has no pixels to render", sc.Name, scale)
	}
	ops := new(op.Ops)
	// a non-zero Source keeps widgets from drawing themselves as disabled
	var router input.Router
	start := time.Now()
	// the first frame starts enter animations (a dialog growing in); the ones
	// shot are laid out after it
	frame := func(at time.Duration) {
		defer s.lockLayout()()
		ops.Reset()
		k := scale / layoutPx
		op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(k, k))).Add(ops)
		lay(layout.Context{
			Source:      router.Source(),
			Ops:         ops,
			Now:         start.Add(at),
			Metric:      unit.Metric{PxPerDp: layoutPx, PxPerSp: layoutPx},
			Constraints: layout.Exact(image.Pt(int(float32(sc.Width)*layoutPx), int(float32(sc.Height)*layoutPx))),
		})
	}
	frame(0)
	if p := s.pointing; p != nil {
		// the pointer comes as the screen opens: a frame takes it in, and its
		// hover and press start from there
		router.Frame(ops)
		at := f32.Pt(p.at.X*scale, p.at.Y*scale)
		router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: at})
		if p.press {
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at})
		}
		frame(0)
	}
	if s.reg.Settle > 0 {
		time.Sleep(s.reg.Settle)
	}
	imgs := make([]*image.RGBA, len(times))
	for i, at := range times {
		frame(at)
		img, err := shoot(ops, size)
		if err != nil {
			return nil, err
		}
		imgs[i] = img
	}
	return imgs, nil
}

func shoot(ops *op.Ops, size image.Point) (*image.RGBA, error) {
	renderMu.Lock()
	defer renderMu.Unlock()
	w, err := offscreenOf(size)
	if err != nil {
		return nil, err
	}
	if err := w.Frame(ops); err != nil {
		return nil, err
	}
	// the whole window's height, so a bottom-left origin (OpenGL), which the
	// download flips, still leaves the render at the top
	img := image.NewRGBA(image.Rect(0, 0, size.X, w.Size().Y))
	if err := w.Screenshot(img); err != nil {
		return nil, err
	}
	// a copy: a SubImage would keep the whole window's height in memory
	tight := image.NewRGBA(image.Rectangle{Max: size})
	copy(tight.Pix, img.Pix)
	return tight, nil
}
