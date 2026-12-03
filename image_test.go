package gockup

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"strings"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"

	"github.com/lichdotdev/gockup/dsl"
)

// a 24x12 viewBox with its left half filled in the icon sets' currentColor
const halfSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 12"><rect x="0" y="0" width="12" height="12" fill="currentColor"/></svg>`

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImageSize(t *testing.T) {
	assets := map[string][]byte{"half.svg": []byte(halfSVG), "pic.png": pngOf(t, 40, 20)}
	for src, want := range map[string]image.Point{
		`Image src="half.svg"`:                        {24, 12},
		`Image src="half.svg" width=48`:               {48, 24},
		`Image src="half.svg" height=6`:               {12, 6},
		`Image src="half.svg" width=10 height=10`:     {10, 10},
		`Image src="pic.png"`:                         {40, 20},
		`Image src="pic.png" height=40`:               {80, 40},
		`Image src="pic.png" width=4 color="#ff0000"`: {4, 2},
	} {
		f, err := dsl.Parse(`screen "A" { Flex { ` + src + ` } }`)
		if err != nil {
			t.Fatal(err)
		}
		s := NewSession(NewRegistry())
		s.SetAssets(assets)
		dims := s.Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Constraints{Max: image.Pt(500, 500)}}, f.Screens[0])
		if dims.Size != want {
			t.Errorf("%s: size %v, want %v", src, dims.Size, want)
		}
	}
}

// The minifiers write an arc's flags together, and the number after them too.
func TestSVGArcsWithTheirFlagsTogether(t *testing.T) {
	svg := func(d string) []byte {
		return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="` + d + `"/></svg>`)
	}
	for _, c := range []struct{ compact, spaced string }{
		{"M2 12a10 10 0 0120 0z", "M2 12 a 10 10 0 0 1 20 0 z"},
		{"M2 12a10 10 0 1020 0 10 10 0 00-20 0z", "M2 12 a 10 10 0 1 0 20 0 a 10 10 0 0 0 -20 0 z"},
		{"M12 12A.5.5 0 0012.5 12.5L20 20H4z", "M12 12 A .5 .5 0 0 0 12.5 12.5 L 20 20 H 4 z"},
		{"M2 12a1e1 10 0 0,1 20,0z", "M2 12 a 10 10 0 0 1 20 0 z"},
	} {
		got, err := raster("a.svg", svg(c.compact), image.Pt(48, 48))
		if err != nil {
			t.Fatal(err)
		}
		want, err := raster("a.svg", svg(c.spaced), image.Pt(48, 48))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(want.Pix, func(b uint8) bool { return b != 0 }) {
			t.Fatalf("%s draws nothing", c.spaced)
		}
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("%s is not drawn as %s", c.compact, c.spaced)
		}
	}
}

func TestSVGStrokesScaleWithTheIcon(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">` +
		`<path d="M12 0v10"/><path d="M0 18h24" stroke-dasharray="6" stroke-dashoffset="3"/></svg>`)
	for _, size := range []image.Point{{12, 12}, {24, 24}, {96, 96}, {240, 240}, {96, 48}} {
		img, err := raster("a.svg", svg, size)
		if err != nil {
			t.Fatal(err)
		}
		unit := float64(size.X) / 24
		width := 0.0
		for x := range size.X {
			width += float64(img.RGBAAt(x, size.Y/4).A) / 0xff
		}
		if math.Abs(width-2*unit) > 0.1 {
			t.Errorf("at %v the line is %.2f px wide, want %.2f", size, width, 2*unit)
		}
		// dashes of 6 from 3 in: drawn to 3, then nothing to 9, then drawn to 15
		row := size.Y * 18 / 24
		for at, want := range map[float64]bool{1.5: true, 6: false, 12: true} {
			if got := img.RGBAAt(int(at*unit), row).A > 0x40; got != want {
				t.Errorf("at %v the dashes at %g are drawn %v, want %v", size, at, got, want)
			}
		}
	}
}

func TestSVGSizeIsItsViewBoxWhateverItsWidthIsIn(t *testing.T) {
	for _, size := range []string{`height="1em" width="1em"`, `width='100%' height='100%'`, `width="48" height="24"`} {
		svg := strings.Replace(halfSVG, "<svg ", "<svg "+size+" ", 1)
		got, err := naturalSize("a.svg", []byte(svg))
		if err != nil || got != [2]float32{24, 12} {
			t.Errorf("%s: %v, %v", size, got, err)
		}
		img, err := raster("a.svg", []byte(svg), image.Pt(48, 24))
		if err != nil {
			t.Fatal(err)
		}
		// its rect has a width of its own, which stays
		if img.RGBAAt(6, 12).A != 0xff || img.RGBAAt(40, 12).A != 0 {
			t.Errorf("%s: not the left half drawn", size)
		}
	}
}

func TestSVGRasterAndTint(t *testing.T) {
	img, err := raster("half.svg", []byte(halfSVG), image.Pt(48, 24))
	if err != nil {
		t.Fatal(err)
	}
	if a := img.RGBAAt(6, 12).A; a != 0xff {
		t.Errorf("left half alpha = %d, want opaque", a)
	}
	if a := img.RGBAAt(40, 12).A; a != 0 {
		t.Errorf("right half alpha = %d, want clear", a)
	}
	tint(img, color.NRGBA{R: 0xff, A: 0xff})
	if got := img.RGBAAt(6, 12); got != (color.RGBA{R: 0xff, A: 0xff}) {
		t.Errorf("tinted = %v", got)
	}
}

func TestMissingAssetIsAProblem(t *testing.T) {
	decls := []dsl.Decl{{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Image src="nope.svg" }`}}
	_, probs, err := NewRegistry().LoadDecls(decls, nil)
	if err != nil || len(probs) != 1 || !strings.Contains(probs[0].String(), `no asset "nope.svg"`) {
		t.Errorf("problems = %v, %v", probs, err)
	}
	decls[0].Text = `screen "A" { Image src="x.gif" }`
	if _, probs, _ := NewRegistry().LoadDecls(decls, nil); len(probs) == 0 || !strings.Contains(probs[0].Msg, "one of .svg, .png") {
		t.Errorf("gif accepted: %v", probs)
	}
}

func TestClearColorHidesAnImage(t *testing.T) {
	f, err := dsl.Parse(`screen "A" { Image src="half.svg" color="#00000000" }`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(NewRegistry())
	s.SetAssets(map[string][]byte{"half.svg": []byte(halfSVG)})
	s.Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Constraints{Max: image.Pt(100, 100)}}, f.Screens[0])
	for k, img := range s.rasters {
		if a := img.RGBAAt(2, 2).A; a != 0 {
			t.Errorf("%v: alpha %d under a clear color, want 0", k, a)
		}
	}
	if len(s.rasters) != 1 {
		t.Errorf("rasters = %d", len(s.rasters))
	}
}

// Every write to a project made its sessions anew, and each decoded and
// scaled every image again with the window waiting.
func TestSessionsShareTheirImagesWhileTheAssetIsTheSame(t *testing.T) {
	f, err := dsl.Parse(`screen "A" { Image src="pic.png" }`)
	if err != nil {
		t.Fatal(err)
	}
	draw := func(asset []byte) paint.ImageOp {
		s := NewSession(NewRegistry())
		s.SetAssets(map[string][]byte{"pic.png": asset})
		s.Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Constraints{Max: image.Pt(100, 100)}}, f.Screens[0])
		for _, img := range s.imageOps {
			return img
		}
		t.Fatal("no image drawn")
		return paint.ImageOp{}
	}
	first := draw(pngOf(t, 40, 20))
	if draw(pngOf(t, 40, 20)) != first {
		t.Error("the same asset was drawn anew")
	}
	if draw(pngOf(t, 20, 40)) == first {
		t.Error("a changed asset kept its old image")
	}
}

func TestTheSharedImagesStayUnderTheirLimit(t *testing.T) {
	c := imageCache{limit: 3 * 4 * 10 * 10}
	for i := range 8 {
		if _, err := c.image(imageKey{print: uint64(i)}, func() (*image.RGBA, error) { return image.NewRGBA(image.Rect(0, 0, 10, 10)), nil }); err != nil {
			t.Fatal(err)
		}
		if c.bytes > c.limit || len(c.images)*4*10*10 != c.bytes {
			t.Fatalf("%d images, %d bytes, limit %d", len(c.images), c.bytes, c.limit)
		}
	}
}
