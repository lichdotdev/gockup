package gockup

import (
	"bytes"
	"fmt"
	"hash/maphash"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	xdraw "golang.org/x/image/draw"

	"github.com/lichdotdev/gockup/dsl"
	"github.com/lichdotdev/gockup/store"
)

// ImageNode is the builtin that draws a project's asset.
const ImageNode = "Image"

var imageComponent = Component{
	Doc: "draws an asset, an .svg or a .png; with only width or height it keeps the aspect, with neither its " +
		"own size (an SVG's viewBox, a PNG's pixels, in dp)",
	Props: []Prop{
		{Name: "src", Type: String, Doc: "the asset's name", Check: func(s string) string {
			if !slices.Contains(store.AssetExts, strings.ToLower(filepath.Ext(s))) {
				return "an asset is one of " + strings.Join(store.AssetExts, ", ")
			}
			return ""
		}},
		{Name: "width", Type: Number, Doc: "dp"},
		{Name: "height", Type: Number, Doc: "dp"},
		{Name: "color", Type: Color, Doc: "paints the image this color, keeping its alpha: a one-color icon in any color"},
	},
	Layout: layoutImage,
}

// SetAssets hands the session the assets its Image nodes draw, by name.
func (s *Session) SetAssets(assets map[string][]byte) {
	s.assets = assets
	s.rasters = map[rasterKey]*image.RGBA{}
	s.imageOps = map[rasterKey]paint.ImageOp{}
	s.naturals = map[string][2]float32{}
}

type rasterKey struct {
	src    string
	size   image.Point
	tinted bool
	tint   color.NRGBA
}

// imageCache keeps the assets' images across sessions, by what is in the
// asset: each load of a project and each render over MCP is a session.
type imageCache struct {
	mu       sync.Mutex
	limit    int
	bytes    int
	images   map[imageKey]drawnImage
	naturals map[uint64][2]float32
}

type imageKey struct {
	print uint64
	rasterKey
}

// drawnImage is a raster and its one handle: a new handle uploads it to the
// GPU again.
type drawnImage struct {
	raster *image.RGBA
	op     paint.ImageOp
}

// sharedImagesLimit is the pixels kept, in bytes: some fifty images the size of a screen.
const sharedImagesLimit = 256 << 20

var sharedImages = imageCache{limit: sharedImagesLimit}

// image is the image at key, made with draw the first time.
// shortcut: past the limit every image is dropped; drop the oldest ones if a
// project ever shows more than that at once.
func (s *imageCache) image(key imageKey, draw func() (*image.RGBA, error)) (drawnImage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if img, ok := s.images[key]; ok {
		return img, nil
	}
	img, err := draw()
	if err != nil {
		return drawnImage{}, err
	}
	if s.images == nil || s.bytes+len(img.Pix) > s.limit {
		s.images, s.bytes = map[imageKey]drawnImage{}, 0
	}
	s.bytes += len(img.Pix)
	s.images[key] = drawnImage{img, paint.NewImageOp(img)}
	return s.images[key], nil
}

// natural is naturalSize, remembered.
func (s *imageCache) natural(name string, data []byte) ([2]float32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	print := maphash.Bytes(contentSeed, data)
	if size, ok := s.naturals[print]; ok {
		return size, nil
	}
	size, err := naturalSize(name, data)
	if err != nil {
		return size, err
	}
	if s.naturals == nil {
		s.naturals = map[uint64][2]float32{}
	}
	s.naturals[print] = size
	return size, nil
}

func layoutImage(c *Ctx) layout.Dimensions {
	src := c.String("src")
	data, ok := c.sess.assets[src]
	if !ok {
		return errorBox(c.Gtx, fmt.Sprintf("no asset %q", src))
	}
	natural, ok := c.sess.naturals[src]
	if !ok {
		var err error
		if natural, err = sharedImages.natural(src, data); err != nil {
			return errorBox(c.Gtx, fmt.Sprintf("asset %q: %v", src, err))
		}
		c.sess.naturals[src] = natural
	}
	w, h := c.Number("width"), c.Number("height")
	switch {
	case c.Has("width") && c.Has("height"):
	case c.Has("width"):
		h = w * natural[1] / natural[0]
	case c.Has("height"):
		w = h * natural[0] / natural[1]
	default:
		w, h = natural[0], natural[1]
	}
	size := image.Pt(c.Gtx.Dp(unit.Dp(w)), c.Gtx.Dp(unit.Dp(h)))
	if size.X <= 0 || size.Y <= 0 {
		return layout.Dimensions{}
	}
	key := rasterKey{src: src, size: size}
	if c.Has("color") {
		key.tinted, key.tint = true, c.Color("color")
	}
	imgOp, ok := c.sess.imageOps[key]
	if !ok {
		drawn, err := sharedImages.image(imageKey{maphash.Bytes(contentSeed, data), key}, func() (*image.RGBA, error) {
			img, err := raster(src, data, size)
			if err == nil && key.tinted {
				tint(img, key.tint)
			}
			return img, err
		})
		if err != nil {
			return errorBox(c.Gtx, fmt.Sprintf("asset %q: %v", src, err))
		}
		imgOp = drawn.op
		c.sess.rasters[key], c.sess.imageOps[key] = drawn.raster, imgOp
	}
	imgOp.Add(c.Gtx.Ops)
	defer clip.Rect{Max: size}.Push(c.Gtx.Ops).Pop()
	paint.PaintOp{}.Add(c.Gtx.Ops)
	return layout.Dimensions{Size: size}
}

func isSVG(name string) bool { return strings.EqualFold(filepath.Ext(name), ".svg") }

// naturalSize is the asset's own width and height, in dp.
func naturalSize(name string, data []byte) ([2]float32, error) {
	if isSVG(name) {
		icon, err := parseSVG(data)
		if err != nil {
			return [2]float32{}, err
		}
		if icon.ViewBox.W <= 0 || icon.ViewBox.H <= 0 {
			return [2]float32{}, fmt.Errorf("the SVG has no viewBox size")
		}
		return [2]float32{float32(icon.ViewBox.W), float32(icon.ViewBox.H)}, nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return [2]float32{}, err
	}
	return [2]float32{float32(cfg.Width), float32(cfg.Height)}, nil
}

const (
	svgNumber = `[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?`
	svgSep    = `[\s,]*`
	svgQuoted = `\s*=\s*(?:"[^"]*"|'[^']*')`
)

var (
	svgPathData = regexp.MustCompile(`\sd` + svgQuoted)
	// a path's arcs: the letter and all the numbers up to the next one
	svgArcs = regexp.MustCompile(`[aA][^a-df-zA-DF-Z"']*`)
	// an arc's radii and rotation, its two flags, and the point it goes to
	svgArc = regexp.MustCompile(`(` + svgNumber + svgSep + svgNumber + svgSep + svgNumber + `)` + svgSep +
		`([01])` + svgSep + `([01])` + svgSep + `(` + svgNumber + svgSep + svgNumber + `)`)
	svgRoot     = regexp.MustCompile(`<svg\s[^>]*>`)
	svgRootSize = regexp.MustCompile(`\s(?:width|height)` + svgQuoted)
)

// plainSVG is data without what oksvg cannot read and then drops, with the
// path or the viewBox it is in: arc flags with no space between them (0 01.5)
// and a size in a unit it does not know (1em), which a viewBox overrides.
func plainSVG(data []byte) []byte {
	data = svgPathData.ReplaceAllFunc(data, func(d []byte) []byte {
		return svgArcs.ReplaceAllFunc(d, func(arcs []byte) []byte {
			return svgArc.ReplaceAll(arcs, []byte("$1 $2 $3 $4 "))
		})
	})
	root := svgRoot.FindIndex(data)
	if root == nil || !bytes.Contains(data[root[0]:root[1]], []byte("viewBox")) {
		return data
	}
	return slices.Concat(data[:root[0]], svgRootSize.ReplaceAll(data[root[0]:root[1]], nil), data[root[1]:])
}

func parseSVG(data []byte) (*oksvg.SvgIcon, error) {
	data = plainSVG(data)
	// oksvg does not know currentColor, the color of most icon sets; black is
	// what a color= tint then repaints
	data = bytes.ReplaceAll(data, []byte("currentColor"), []byte("#000000"))
	return oksvg.ReadIconStream(bytes.NewReader(data), oksvg.IgnoreErrorMode)
}

// scaleStrokes gives icon's strokes the scale of its target: oksvg draws them
// as wide as they are written at any size. Not when the target stretches it,
// the one case where oksvg scales them.
//
// shortcut: a transform inside the SVG that scales is not counted, for oksvg
// keeps it to itself; worth it when an icon set needs one.
func scaleStrokes(icon *oksvg.SvgIcon) {
	// what oksvg takes for the same scale on both axes
	const same = 1e-9
	x, y := icon.Transform.A*icon.Transform.A, icon.Transform.D*icon.Transform.D
	if math.Abs(x-y) > same*max(x, y) {
		return
	}
	for i := range icon.SVGPaths {
		p := &icon.SVGPaths[i]
		p.LineWidth *= icon.Transform.A
		p.DashOffset *= icon.Transform.A
		// paths share the dashes they inherit
		p.Dash = slices.Clone(p.Dash)
		for j := range p.Dash {
			p.Dash[j] *= icon.Transform.A
		}
	}
}

// raster draws the asset at size pixels; an SVG is rasterized at that size,
// so it stays sharp at any scale.
func raster(name string, data []byte, size image.Point) (*image.RGBA, error) {
	img := image.NewRGBA(image.Rectangle{Max: size})
	if isSVG(name) {
		icon, err := parseSVG(data)
		if err != nil {
			return nil, err
		}
		icon.SetTarget(0, 0, float64(size.X), float64(size.Y))
		scaleStrokes(icon)
		scanner := rasterx.NewScannerGV(size.X, size.Y, img, img.Bounds())
		icon.Draw(rasterx.NewDasher(size.X, size.Y, scanner), 1)
		return img, nil
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	xdraw.CatmullRom.Scale(img, img.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	return img, nil
}

// tint repaints every pixel col, keeping its coverage; img is premultiplied.
func tint(img *image.RGBA, col color.NRGBA) {
	for i := 0; i < len(img.Pix); i += 4 {
		a := uint32(img.Pix[i+3]) * uint32(col.A) / 0xff
		img.Pix[i] = uint8(uint32(col.R) * a / 0xff)
		img.Pix[i+1] = uint8(uint32(col.G) * a / 0xff)
		img.Pix[i+2] = uint8(uint32(col.B) * a / 0xff)
		img.Pix[i+3] = uint8(a)
	}
}

// CheckAsset reports whether data is an image Image can draw.
func CheckAsset(name string, data []byte) error {
	if _, err := naturalSize(name, data); err != nil {
		return fmt.Errorf("asset %q: %w", name, err)
	}
	return nil
}

// missingAssets reports the Image nodes whose src is not among assets.
func missingAssets(f *dsl.File, assets map[string][]byte) []Problem {
	var probs []Problem
	var walk func(n *dsl.Node)
	walk = func(n *dsl.Node) {
		if n.Type == ImageNode {
			if v, ok := n.Prop("src"); ok && v.Kind == dsl.String {
				if _, ok := assets[v.Str]; !ok {
					probs = append(probs, Problem{Line: n.Line, Msg: fmt.Sprintf("no asset %q", v.Str), File: n.File})
				}
			}
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	for _, s := range f.Screens {
		walk(s.Root)
	}
	return probs
}

// AssetDir is where a .gockup file's assets live: login.gockup's in login.assets.
func AssetDir(file string) string {
	return strings.TrimSuffix(file, filepath.Ext(file)) + ".assets"
}

// AssetsBeside reads the assets of a .gockup file from its AssetDir; a
// missing folder is no assets.
func AssetsBeside(file string) (map[string][]byte, error) {
	entries, err := os.ReadDir(AssetDir(file))
	if os.IsNotExist(err) {
		return map[string][]byte{}, nil
	}
	if err != nil {
		return nil, err
	}
	assets := map[string][]byte{}
	for _, e := range entries {
		if e.IsDir() || !slices.Contains(store.AssetExts, strings.ToLower(filepath.Ext(e.Name()))) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(AssetDir(file), e.Name()))
		if err != nil {
			return nil, err
		}
		assets[e.Name()] = data
	}
	return assets, nil
}
