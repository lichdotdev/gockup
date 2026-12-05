package gockup

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/lichdotdev/gockup/dsl"
)

func TestTryingAJourneyDragsARowToItsPlace(t *testing.T) {
	decls := []dsl.Decl{
		{Kind: dsl.MotionDecl, Name: "Make room", Text: `motion "Make room" ease=linear { at 100% y=-100 }`},
		{Kind: dsl.ScreenDecl, Name: "List", Text: `screen "List" width=360 height=300 {
  state order=ab
  Flex axis=vertical {
    When order=ab {
      Text text="A" dragAxis=y id="rowA" dropAt=100 drop="order=ba"
      Text text="B" follow="Make room" followId="rowA"
    }
    When order=ba { Text text="B"  Text text="A" }
  }
}`},
		{Kind: dsl.JourneyDecl, Name: "Reorder", Text: `journey "Reorder" from="List"`},
	}
	drag := func(dy float32) map[string]any {
		return map[string]any{"text": "A", "drag": map[string]any{"x": 0, "y": dy}}
	}
	told := tried(t, decls, "Reorder", drag(110))
	wantTold(t, told, `dragged "A" by 0,110: the screen changed, now with order=ba`)
	if strings.Contains(told, "did nothing") {
		t.Errorf("a drop is told as a click that did nothing:\n%s", told)
	}
	if told := tried(t, decls, "Reorder", drag(40)); strings.Contains(told, "order=ba") {
		t.Errorf("dropped short, it still moved:\n%s", told)
	}
}

const dragSrc = `
motion "Make room" ease=linear { at 100% y=-20 }
screen "A" width=20 height=60 {
  state order=ab
  Flex axis=vertical {
    Box color="#ff0000" dragAxis=y id="rowA" dropAt=20 drop="order=ba" { Spacer width=20 height=20 }
    Box color="#0000ff" follow="Make room" followId="rowA" { Spacer width=20 height=20 }
  }
}`

// dragLayout lays sc out with the events router has queued, at start plus at.
func dragLayout(sess *Session, sc *dsl.Screen, router *input.Router, ops *op.Ops, at time.Time) {
	ops.Reset()
	sess.Layout(layout.Context{Ops: ops, Source: router.Source(), Now: at, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(20, 60))}, sc)
	router.Frame(ops)
}

// A row being dragged leads what follows it, is drawn over the rest and,
// dropped short, goes back.
func TestADragLeadsItsFollowsAndGoesBack(t *testing.T) {
	f, err := dsl.Parse(dragSrc)
	if err != nil {
		t.Fatal(err)
	}
	if probs := NewRegistry().Validate(f); len(probs) > 0 {
		t.Fatal(probs)
	}
	sess, sc := NewSession(NewRegistry()), f.Screens[0]
	var router input.Router
	ops := new(op.Ops)
	start := time.Now()
	lay := func(at time.Duration) { dragLayout(sess, sc, &router, ops, start.Add(at)) }
	lay(0)
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(10, 10)},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(10, 20)},
	)
	lay(0)
	if got := sess.driven["A|rowA"]; got != 0.5 {
		t.Fatalf("dragged 10 of 20: the follows are at %v, want halfway", got)
	}
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(10, 20)})
	lay(time.Second)
	lay(time.Second + dragBackFor/2)
	if got := sess.driven["A|rowA"]; got <= 0 || got >= 0.5 {
		t.Errorf("halfway back: %v", got)
	}
	lay(time.Second + dragBackFor)
	if got := sess.driven["A|rowA"]; got != 0 || sess.stateNow(sc, "order") != "ab" {
		t.Errorf("back: %v, order=%s", got, sess.stateNow(sc, "order"))
	}
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(10, 10)},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(10, 20)},
	)
	lay(2 * time.Second)
	// a render has a router of its own, which cancels the drag: it starts back from 10 down as the render draws
	img, err := sess.renderAt(sc, 1, 1, []time.Duration{0})
	if err != nil {
		t.Fatal(err)
	}
	// the red row is 10 down, over the blue one, which made room halfway
	if r, b := redAt(img[0], 10, 25), blueAt(img[0], 10, 25); r != 0xff || b != 0 {
		t.Errorf("where they meet: red %d blue %d, want the dragged one over", r, b)
	}
}

func TestADragIsChecked(t *testing.T) {
	for src, want := range map[string]string{
		`screen "A" { state s=a Flex { Spacer dragAxis=z dropAt=10 } }`:                                            "dragAxis is the axis",
		`screen "A" { state s=a Flex { Spacer dragAxis=y } }`:                                                      "dragAxis needs dropAt",
		`screen "A" { state s=a Flex { Spacer dropAt=10 } }`:                                                       "dropAt goes with a dragAxis",
		`screen "A" { state s=a Flex { Spacer dragAxis=y dropAt=0 } }`:                                             "not 0",
		`screen "A" { state s=a Flex { Spacer drop="s=b" } }`:                                                      "drop goes with a dragAxis",
		`screen "A" { state s=a Flex { Spacer dragAxis=y dropAt=10 drop="t=b" } }`:                                 `has no state "t"`,
		"motion \"M\" { at 0% x=1 }\nscreen \"A\" { Flex { Spacer follow=\"M\" followId=\"d\" Spacer id=\"d\" } }": "a Scroll or a node with a dragAxis",
	} {
		f, err := dsl.Parse(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		probs := NewRegistry().Validate(f)
		if len(probs) == 0 || !strings.Contains(probs[0].Msg, want) {
			t.Errorf("%s: %v, want %q", src, probs, want)
		}
	}
}
