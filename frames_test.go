package gockup

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

// blinkRegistry has Blink, red for its first half second on screen, then green.
func blinkRegistry() *Registry {
	r := NewRegistry()
	r.Register("Blink", Component{Layout: func(c *Ctx) layout.Dimensions {
		since := State[time.Time](c, nil)
		if since.IsZero() {
			*since = c.Gtx.Now
		}
		col := color.NRGBA{G: 0xff, A: 0xff}
		if c.Gtx.Now.Sub(*since) < 500*time.Millisecond {
			col = color.NRGBA{R: 0xff, A: 0xff}
			c.Gtx.Execute(op.InvalidateCmd{})
		}
		size := c.Gtx.Constraints.Max
		paint.FillShape(c.Gtx.Ops, col, clip.Rect{Max: size}.Op())
		return layout.Dimensions{Size: size}
	}})
	return r
}

func TestRenderScreenDrawsTheMomentsAsked(t *testing.T) {
	args := func(more map[string]any) map[string]any {
		more["project"] = "P"
		return more
	}
	resps := mcpCall(t, blinkRegistry(), testDB(t),
		call("create_project", args(map[string]any{})),
		call("write_item", args(map[string]any{"source": `screen "A" width=20 height=20 { Blink }`})),
		call("render_screen", args(map[string]any{"screen": "A"})),
		call("render_screen", args(map[string]any{"screen": "A", "at": 100})),
		call("render_screen", args(map[string]any{"screen": "A", "at": 1000, "frames": 3})),
		call("render_screen", args(map[string]any{"frames": 3})),
		call("render_screen", args(map[string]any{"screen": "A", "frames": 99})),
		call("render_screen", args(map[string]any{"screen": "A", "at": -1})),
	)
	for i, want := range map[int]string{5: "name the screen too", 6: "at most", 7: "between 0"} {
		if txt, isErr := toolText(t, resps[i]); !isErr || !strings.Contains(txt, want) {
			t.Errorf("call %d: %q, want %q", i, txt, want)
		}
	}
	red := func(img image.Image, x int) bool { r, g, _, _ := img.At(x, 10).RGBA(); return r > 0 && g == 0 }
	if img := toolImage(t, resps[2]); red(img, 10) {
		t.Error("settled, Blink is still red")
	}
	if img := toolImage(t, resps[3]); !red(img, 10) {
		t.Error("at 100ms, Blink is not red")
	}
	if txt, _ := toolText(t, resps[4]); !strings.Contains(txt, "0, 500, 1000 ms") {
		t.Errorf("strip told %q", txt)
	}
	// 20px frames at scale 2 are 40 wide, overviewGap apart
	strip := toolImage(t, resps[4])
	if w := strip.Bounds().Dx(); w != 3*40+2*overviewGap {
		t.Fatalf("strip %d wide", w)
	}
	if !red(strip, 20) || red(strip, 40+overviewGap+20) || red(strip, 2*(40+overviewGap)+20) {
		t.Error("the strip is not red, then green, then green")
	}
}

func toolImage(t *testing.T, resp map[string]any) image.Image {
	t.Helper()
	for _, c := range resp["result"].(map[string]any)["content"].([]any) {
		c := c.(map[string]any)
		if c["type"] != "image" {
			continue
		}
		b, err := base64.StdEncoding.DecodeString(c["data"].(string))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	t.Fatal("no image")
	return nil
}
