package gockup

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/lichdotdev/gockup/dsl"
)

const motionSrc = `
motion "Fade" dur=400 ease=linear { at 0% opacity=0 }
motion "Grow" dur=400 ease=linear { at 0% height=0 }
screen "Fade" width=20 height=20 { Box color="#ff0000" enter="Fade" { Spacer width=20 height=20 } }
screen "Grow" width=20 height=60 {
  Flex axis=vertical {
    Box color="#ff0000" enter="Grow" { Spacer width=20 height=20 }
    Box color="#0000ff" { Spacer width=20 height=20 }
  }
}
screen "New" width=20 height=20 {
  state on=no
  Overlay { When on=yes { Box color="#ff0000" enter="Fade" { Spacer width=20 height=20 } } }
}`

func motionScreens(t *testing.T) *dsl.File {
	t.Helper()
	f, err := dsl.Parse(motionSrc)
	if err != nil {
		t.Fatal(err)
	}
	if probs := NewRegistry().Validate(f); len(probs) > 0 {
		t.Fatal(probs)
	}
	return f
}

func redAt(img image.Image, x, y int) uint32 { r, _, _, _ := img.At(x, y).RGBA(); return r >> 8 }

// shown is how much of the red box covers the white ground, 0 to 255.
func shown(img image.Image, x, y int) uint32  { _, g, _, _ := img.At(x, y).RGBA(); return 0xff - g>>8 }
func blueAt(img image.Image, x, y int) uint32 { _, _, b, _ := img.At(x, y).RGBA(); return b >> 8 }

func TestAMotionPlaysAsTheScreenOpens(t *testing.T) {
	f := motionScreens(t)
	imgs, err := NewSession(NewRegistry()).renderAt(f.Screen("Fade"), 1, 1, []time.Duration{0, 200 * time.Millisecond, 400 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	none, half, full := shown(imgs[0], 10, 10), shown(imgs[1], 10, 10), shown(imgs[2], 10, 10)
	if none != 0 || full != 0xff || !(none < half && half < full) {
		t.Errorf("red at 0, 200 and 400ms: %d %d %d, want it fading in", none, half, full)
	}
}

func TestAMotionsHeightPushesWhatFollows(t *testing.T) {
	f := motionScreens(t)
	imgs, err := NewSession(NewRegistry()).renderAt(f.Screen("Grow"), 1, 1, []time.Duration{0, 200 * time.Millisecond, 400 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	// the blue box follows the red one's height: 0, 10, then 20dp down
	for i, top := range []int{0, 10, 20} {
		if blueAt(imgs[i], 10, top) != 0xff || top > 0 && blueAt(imgs[i], 10, top-1) == 0xff {
			t.Errorf("frame %d: the blue box does not start at %d", i, top)
		}
		if top > 0 && redAt(imgs[i], 10, top-1) != 0xff {
			t.Errorf("frame %d: no red above the blue box", i)
		}
	}
}

// A node a set shows plays its motion then, not when the screen opened.
func TestAMotionPlaysAsItsWhenHolds(t *testing.T) {
	f := motionScreens(t)
	sess := NewSession(NewRegistry())
	sc := f.Screen("New")
	if _, err := sess.renderAt(sc, 1, 1, []time.Duration{time.Second}); err != nil {
		t.Fatal(err)
	}
	sess.vars = map[string]map[string]string{"New": {"on": "yes"}}
	imgs, err := sess.renderAt(sc, 1, 1, []time.Duration{0, 400 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if shown(imgs[0], 10, 10) != 0 || shown(imgs[1], 10, 10) != 0xff {
		t.Errorf("red as it appears %d, after %d: want it fading in", shown(imgs[0], 10, 10), shown(imgs[1], 10, 10))
	}
}

// A node with a motion appears once while it stays on its screen, and again
// when it comes back.
func TestANodeAppearsWhenItWasNotThere(t *testing.T) {
	f := motionScreens(t)
	sess, sc := NewSession(NewRegistry()), f.Screen("New")
	start := time.Now()
	appearedAt := func(at time.Duration, on string) time.Time {
		sess.vars = map[string]map[string]string{"New": {"on": on}}
		sess.Layout(layout.Context{Ops: new(op.Ops), Now: start.Add(at), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(20, 20))}, sc)
		for _, a := range sess.appeared {
			return a.at
		}
		return time.Time{}
	}
	appearedAt(0, "no")
	for i, c := range []struct {
		at   time.Duration
		on   string
		want time.Duration
	}{{100, "yes", 100}, {200, "yes", 100}, {300, "no", 100}, {400, "yes", 400}} {
		if got := appearedAt(c.at*time.Millisecond, c.on).Sub(start); got != c.want*time.Millisecond {
			t.Errorf("step %d: appeared at %v, want %v", i, got, c.want*time.Millisecond)
		}
	}
	// a goto opens a screen: what is on it appears anew
	sess.replay()
	if got := appearedAt(500*time.Millisecond, "yes").Sub(start); got != 500*time.Millisecond {
		t.Errorf("after a goto, appeared at %v", got)
	}
}

func TestASnapshotWaitsForTheLongestMotion(t *testing.T) {
	f, err := dsl.Parse(`
motion "Slow" dur=3000 ease=linear { at 0% opacity=0 }
screen "A" width=20 height=20 { Box color="#ff0000" enter="Slow" { Spacer width=20 height=20 } }`)
	if err != nil {
		t.Fatal(err)
	}
	if got := settleOf(f.Screens[0]); got != 3*time.Second {
		t.Fatalf("settles after %v", got)
	}
	img, err := NewSession(NewRegistry()).render(f.Screens[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	if shown(img, 10, 10) != 0xff {
		t.Error("the snapshot is not of the motion's end")
	}
}

func TestAnEnterIsChecked(t *testing.T) {
	for src, want := range map[string]string{
		`screen "A" { Spacer enter="Nope" }`: `enter must name a motion of this project, got "Nope"`,
		`screen "A" { Spacer enter=Fade }`:   "enter must name a motion, a string",
		"motion \"G\" { at 0% height=0 }\nscreen \"A\" { Flex { Spacer weight=1 enter=\"G\" } }": "grows the height of a node with weight",
		`screen "A" { state on=no Flex { When on=yes enter="F" { Spacer } } }`:                   "goes on what is inside a When",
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
	f, _ := dsl.Parse("motion \"F\" { at 0% opacity=0 }\nfragment Row anim=\"\" { Spacer enter=$anim }\nscreen \"A\" { Flex { Row Row anim=\"F\" Spacer weight=1 enter=\"F\" } }")
	if probs := NewRegistry().Validate(f); len(probs) > 0 {
		t.Errorf("no motion, and one with weight that keeps the height: %v", probs)
	}
}

// The board renders a screen again when a motion it plays changes.
func TestAChangedMotionChangesTheScreensPrint(t *testing.T) {
	print := func(dur string) uint64 {
		f, err := dsl.Parse(`motion "F" dur=` + dur + ` { at 0% opacity=0 } screen "A" { Spacer enter="F" }`)
		if err != nil {
			t.Fatal(err)
		}
		return contentPrint(NewRegistry(), f.Screens[0], nil)
	}
	if print("200") == print("300") {
		t.Error("the screen's print did not change with its motion")
	}
}

func TestMCPWritesAndRendersAMotion(t *testing.T) {
	args := func(more map[string]any) map[string]any {
		more["project"] = "P"
		return more
	}
	resps := mcpCall(t, NewRegistry(), testDB(t),
		call("create_project", args(map[string]any{})),
		call("write_item", args(map[string]any{"source": `motion "Fade" dur=2000 ease=linear { at 0% opacity=0 }`})),
		call("write_item", args(map[string]any{"source": `screen "A" width=20 height=20 { Box color="#ff0000" enter="Fade" { Spacer width=20 height=20 } }`})),
		call("render_screen", args(map[string]any{"screen": "A", "frames": 3})),
		call("rename_item", args(map[string]any{"kind": "motion", "name": "Fade", "new": "Fade in"})),
		call("read_item", args(map[string]any{"kind": "screen", "name": "A"})),
		call("delete_item", args(map[string]any{"kind": "motion", "name": "Fade in"})),
	)
	for _, i := range []int{1, 2, 3, 4, 5} {
		if txt, isErr := toolText(t, resps[i]); isErr {
			t.Fatalf("call %d: %s", i, txt)
		}
	}
	if txt, _ := toolText(t, resps[3]); !strings.Contains(txt, "0, 1000, 2000 ms") {
		t.Errorf("the strip does not run to the motion's end: %q", txt)
	}
	if txt, _ := toolText(t, resps[5]); !strings.Contains(txt, `enter="Fade in"`) {
		t.Errorf("the enter did not follow the rename: %q", txt)
	}
	if txt, isErr := toolText(t, resps[6]); !isErr {
		t.Errorf("deleted a motion a screen plays: %q", txt)
	}
}

func layoutAt(sess *Session, sc *dsl.Screen, at time.Time) {
	sess.Layout(layout.Context{Ops: new(op.Ops), Now: at, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(20, 20))}, sc)
}

// A node with an exit is still drawn as its When stops holding, its motion
// played backwards, then gone.
func TestAnExitPlaysAsItsWhenStopsHolding(t *testing.T) {
	f, err := dsl.Parse(`
motion "Fade" dur=400 ease=linear { at 0% opacity=0 }
screen "A" width=20 height=20 {
  state on=yes
  Overlay { When on=yes { Box color="#ff0000" exit="Fade" { Spacer width=20 height=20 } } }
}`)
	if err != nil {
		t.Fatal(err)
	}
	sess, sc := NewSession(NewRegistry()), f.Screens[0]
	if _, err := sess.renderAt(sc, 1, 1, []time.Duration{0}); err != nil {
		t.Fatal(err)
	}
	sess.vars = map[string]map[string]string{"A": {"on": "no"}}
	imgs, err := sess.renderAt(sc, 1, 1, []time.Duration{0, 200 * time.Millisecond, 400 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	full, half, none := shown(imgs[0], 10, 10), shown(imgs[1], 10, 10), shown(imgs[2], 10, 10)
	if full != 0xff || none != 0 || !(none < half && half < full) {
		t.Errorf("red at 0, 200 and 400ms: %d %d %d, want it fading out", full, half, none)
	}
	if _, err := sess.renderAt(sc, 1, 1, []time.Duration{0}); err != nil {
		t.Fatal(err)
	}
	if len(sess.appeared) != 0 {
		t.Errorf("gone, it is still kept: %v", sess.appeared)
	}
}

// Shown again while it leaves, a node appears anew: its enter plays.
func TestANodeBackWhileLeavingEntersAgain(t *testing.T) {
	f, err := dsl.Parse(`
motion "Fade" dur=400 { at 0% opacity=0 }
screen "A" width=20 height=20 {
  state on=yes
  Overlay { When on=yes { Box enter="Fade" exit="Fade" { Spacer } } }
}`)
	if err != nil {
		t.Fatal(err)
	}
	sess, sc := NewSession(NewRegistry()), f.Screens[0]
	start := time.Now()
	layoutAt(sess, sc, start)
	sess.vars = map[string]map[string]string{"A": {"on": "no"}}
	layoutAt(sess, sc, start.Add(500*time.Millisecond))
	sess.vars["A"]["on"] = "yes"
	layoutAt(sess, sc, start.Add(600*time.Millisecond))
	for _, a := range sess.appeared {
		if !a.left.IsZero() || !a.at.Equal(start.Add(600*time.Millisecond)) {
			t.Errorf("back at 600ms: %+v", a)
		}
	}
}

// setAfter gives the state its value once the enter ends, as a click would,
// and only once; a render, where nothing is clicked, leaves the state be.
func TestSetAfterRunsAtTheMotionsEnd(t *testing.T) {
	f, err := dsl.Parse(`
motion "Move" dur=300 { at 100% y=20 }
screen "A" width=20 height=20 {
  state order=ab
  Overlay {
    When order=ab { Spacer }
    When order=moving { Box enter="Move" setAfter="order=ba" { Spacer } }
  }
}`)
	if err != nil {
		t.Fatal(err)
	}
	sc := f.Screens[0]
	sess := NewSession(NewRegistry())
	changed := 0
	sess.changed = func() { changed++ }
	sess.vars = map[string]map[string]string{"A": {"order": "moving"}}
	start := time.Now()
	for _, at := range []time.Duration{0, 200, 300, 400} {
		layoutAt(sess, sc, start.Add(at*time.Millisecond))
		if at < 300 && sess.stateNow(sc, "order") != "moving" {
			t.Fatalf("at %dms the state is %q already", at, sess.stateNow(sc, "order"))
		}
	}
	if got := sess.stateNow(sc, "order"); got != "ba" || changed != 1 {
		t.Errorf("after the motion: order=%s, told %d times", got, changed)
	}
	if sess.clicked == nil || sess.clicked.Type != "Box" {
		t.Errorf("the step is told as done by %v, want the Box", sess.clicked)
	}
	still := NewSession(NewRegistry())
	still.vars = map[string]map[string]string{"A": {"order": "moving"}}
	if _, err := still.renderAt(sc, 1, 1, []time.Duration{time.Second}); err != nil {
		t.Fatal(err)
	}
	if got := still.stateNow(sc, "order"); got != "moving" {
		t.Errorf("a render moved the state to %s", got)
	}
}

func TestAnExitAndASetAfterAreChecked(t *testing.T) {
	for src, want := range map[string]string{
		`screen "A" { Spacer exit="Nope" }`: `exit must name a motion of this project, got "Nope"`,
		`screen "A" { Spacer loop="Nope" }`: `loop must name a motion of this project, got "Nope"`,
		"motion \"F\" { at 0% opacity=0 }\nscreen \"A\" { state s=a Flex { Spacer setAfter=\"s=b\" } }":                 "setAfter goes with an enter",
		"motion \"F\" { at 0% opacity=0 }\nscreen \"A\" { state s=a Flex { Spacer enter=\"F\" setAfter=\"t=b\" } }":     `has no state "t"`,
		"motion \"F\" { at 0% opacity=0 }\nscreen \"A\" { state s=a Flex { Spacer enter=\"F\" setAfter=\"nothing\" } }": "setAfter must be a state and its value",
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

func TestALoopPlaysOverAndOver(t *testing.T) {
	f, err := dsl.Parse(`
motion "Pulse" dur=500 ease=linear { at 50% opacity=0 }
screen "A" width=20 height=20 { Box color="#ff0000" loop="Pulse" { Spacer width=20 height=20 } }`)
	if err != nil {
		t.Fatal(err)
	}
	imgs, err := NewSession(NewRegistry()).renderAt(f.Screens[0], 1, 1, []time.Duration{0, 250 * time.Millisecond, 500 * time.Millisecond, 750 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	var got []uint32
	for _, img := range imgs {
		got = append(got, shown(img, 10, 10))
	}
	if got[0] != 0xff || got[1] != 0 || got[2] != 0xff || got[3] != 0 {
		t.Errorf("red at 0, 250, 500, 750ms: %v, want it pulsing twice", got)
	}
}

// The board and a settled render draw a loop at its start, not wherever it
// happened to be.
func TestASnapshotDrawsALoopAtItsStart(t *testing.T) {
	f, err := dsl.Parse(`
motion "In" dur=300 ease=linear { at 0% opacity=0 }
screen "A" width=20 height=20 { Box color="#ff0000" loop="In" { Spacer width=20 height=20 } }`)
	if err != nil {
		t.Fatal(err)
	}
	sess := NewSession(NewRegistry())
	img, err := sess.render(f.Screens[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := shown(img, 10, 10); got != 0 {
		t.Errorf("snapshot shows %d of the box, want its start: none", got)
	}
	if sess.still {
		t.Error("the session stays still after the snapshot")
	}
}

func TestABoxClipsWhatIsInIt(t *testing.T) {
	src := func(clip string) *dsl.Screen {
		f, err := dsl.Parse(`
motion "Right" { at 0% x=10 at 100% x=10 }
screen "A" width=40 height=20 { Flex { Box clip=` + clip + ` { Spacer width=20 height=20  Box color="#ff0000" loop="Right" { Spacer width=20 height=20 } } } }`)
		if err != nil {
			t.Fatal(err)
		}
		return f.Screens[0]
	}
	for clip, out := range map[string]uint32{"false": 0xff, "true": 0} {
		img, err := NewSession(NewRegistry()).render(src(clip), 1)
		if err != nil {
			t.Fatal(err)
		}
		if shown(img, 15, 10) != 0xff || shown(img, 25, 10) != out {
			t.Errorf("clip=%s: red inside %d, outside %d, want 255 and %d", clip, shown(img, 15, 10), shown(img, 25, 10), out)
		}
	}
}
