package gockup

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

func TestRoundRectGoesClockwiseFromTheTopLeft(t *testing.T) {
	r := image.Rect(10, 20, 110, 70) // 100 by 50, 300 round
	for _, c := range []struct {
		t    float32
		want f32.Point
	}{
		{0, f32.Pt(10, 20)},
		{50.0 / 300, f32.Pt(60, 20)},
		{125.0 / 300, f32.Pt(110, 45)},
		{200.0 / 300, f32.Pt(60, 70)},
		{275.0 / 300, f32.Pt(10, 45)},
	} {
		if got := roundRect(r, c.t); got.Sub(c.want).X*got.Sub(c.want).X+got.Sub(c.want).Y*got.Sub(c.want).Y > 0.01 {
			t.Errorf("roundRect(%v) = %v, want %v", c.t, got, c.want)
		}
	}
}

func TestTheModelsChangesMove(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.FragmentDecl, Name: "Gap", Text: `fragment Gap { Spacer }`},
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Gap }`},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("sel:screen:B")

	// the model edits Gap, which A uses, then adds C
	if err := db.Put("P", "", dsl.Decl{Kind: dsl.FragmentDecl, Name: "Gap", Text: `fragment Gap { Box }`}); err != nil {
		t.Fatal(err)
	}
	a.refreshFromOutside()
	if err := db.Put("P", "", dsl.Decl{Kind: dsl.ScreenDecl, Name: "C", Text: `screen "C" { Spacer }`}); err != nil {
		t.Fatal(err)
	}
	a.refreshFromOutside()
	m := a.board.motion
	if a.board.working != "C" || !m["C"].added || m["A"].added || len(m) != 2 {
		t.Errorf("motion %v, working on %q", m, a.board.working)
	}
	if ui := a.projectScreen(); !strings.Contains(ui, `{ Working color=`) {
		t.Errorf("the toast does not tell the model is at work:\n%s", ui)
	}

	gtx := layout.Context{Ops: new(op.Ops), Now: m["C"].at}
	r := image.Rect(0, 0, 100, 100)
	if got := a.board.arrival("C", gtx.Now.Add(arriveFor/2)); got <= 0 || got >= 1 {
		t.Errorf("C halfway in: %v", got)
	}
	if got := a.board.arrival("A", gtx.Now); got != 1 {
		t.Errorf("an edited frame arrives at once: %v", got)
	}

	// the title's band of light, laid out mid-lap, pushes and pops in order
	gtx.Now = m["C"].at.Add(shimmerFor / 2)
	a.board.layoutTitleShimmer(gtx, material.NewTheme(), "C", f32.Pt(0, 40), 200, image.Pt(80, 16))

	// a frame keeps moving while the model is at work on it, then stops
	gtx.Now = m["C"].at.Add(workingFor - time.Millisecond)
	a.board.layoutMotion(gtx, "C", r, 0)
	if _, ok := a.board.motion["C"]; !ok {
		t.Error("C stopped while the model is at work on it")
	}
	gtx.Now = m["C"].at.Add(workingFor)
	a.board.layoutMotion(gtx, "C", r, 0)
	a.board.layoutMotion(gtx, "A", r, 0)
	if len(a.board.motion) != 0 {
		t.Errorf("still moving: %v", a.board.motion)
	}
	a.board.workingUntil = time.Time{}
	if ui := a.projectScreen(); !strings.Contains(ui, `{ Image src="edit.svg"`) {
		t.Errorf("the toast still tells the model is at work:\n%s", ui)
	}
}
