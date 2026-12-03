package gockup

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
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
