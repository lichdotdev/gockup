package gockup

import (
	"image"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget/material"
)

var layoutSize = image.Pt(400, 400)

func TestToastCountsFromFirstDraw(t *testing.T) {
	p := &preview{}
	th := material.NewTheme()
	draw := func(now time.Time) bool {
		gtx := layout.Context{Ops: new(op.Ops), Now: now, Constraints: layout.Exact(layoutSize)}
		return p.layoutToast(gtx, th).Size.Y > 0
	}
	p.notify(0, nil)
	// the window gets no frames while hidden; the first one comes much later
	shown := time.Now().Add(time.Minute)
	if !draw(shown) {
		t.Fatal("toast expired before it was ever drawn")
	}
	if !draw(shown.Add(toastDuration - time.Millisecond)) {
		t.Error("toast gone before toastDuration on screen")
	}
	if draw(shown.Add(toastDuration)) {
		t.Error("toast still up after toastDuration")
	}
}
