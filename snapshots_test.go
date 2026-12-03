package gockup

import (
	"fmt"
	"image"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

// snapshotStudio is a studio on a project of decls whose board renders are
// counted by screen instead of drawn.
type snapshotStudio struct {
	t        *testing.T
	a        *studio
	mu       sync.Mutex
	rendered map[string]int
}

func newSnapshotStudio(t *testing.T, decls []dsl.Decl, assets map[string][]byte) *snapshotStudio {
	db := testDB(t)
	if err := db.Replace("P", decls, assets); err != nil {
		t.Fatal(err)
	}
	s := &snapshotStudio{t: t, a: newStudio(single(NewRegistry()), db, func() {}), rendered: map[string]int{}}
	s.a.act("open:P")
	s.a.selKind, s.a.selName = dsl.ScreenDecl, "Selected"
	return s
}

// shows lays the board out until the screens it renders anew are want, and
// fails on any other.
func (s *snapshotStudio) shows(when string, want ...string) {
	s.t.Helper()
	s.mu.Lock()
	clear(s.rendered)
	s.mu.Unlock()
	s.a.board.render = func(sc *dsl.Screen, _, _ float32) (*image.RGBA, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.rendered[sc.Name]++
		return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
	}
	var got []string
	for range 20 {
		s.a.uiSess.Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(1280, 800))}, s.a.view)
		time.Sleep(5 * time.Millisecond)
		s.mu.Lock()
		got = slices.Sorted(maps.Keys(s.rendered))
		s.mu.Unlock()
	}
	if !slices.Equal(got, want) {
		s.t.Errorf("%s: rendered %v, want %v", when, got, want)
	}
}

// Any write threw every snapshot away: the whole board drew live, at a frame
// or two a second, till all of them had rendered again.
func TestAWriteRendersOnlyTheScreensItChanges(t *testing.T) {
	svg := func(w int) []byte {
		return fmt.Appendf(nil, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d 10"><rect width="5" height="5"/></svg>`, w)
	}
	screen := func(name, body string) dsl.Decl {
		return dsl.Decl{Kind: dsl.ScreenDecl, Name: name, Text: fmt.Sprintf("screen %q { %s }", name, body)}
	}
	fragment := func(body string) dsl.Decl {
		return dsl.Decl{Kind: dsl.FragmentDecl, Name: "Gap", Text: "fragment Gap { " + body + " }"}
	}
	s := newSnapshotStudio(t, []dsl.Decl{
		fragment("Spacer width=1"),
		screen("Selected", "Spacer"), screen("Alone", "Spacer"),
		screen("Composed", "Gap"), screen("Drawn", `Image src="a.svg"`),
	}, map[string][]byte{"a.svg": svg(10)})
	s.shows("opened", "Alone", "Composed", "Drawn")
	write := func(dc dsl.Decl) {
		t.Helper()
		if err := s.a.db.Put("P", "", dc); err != nil {
			t.Fatal(err)
		}
		s.a.refreshFromOutside()
	}
	write(screen("Alone", "Spacer height=2"))
	s.shows("a screen changed", "Alone")
	write(fragment("Spacer width=2"))
	s.shows("a fragment changed", "Composed")
	write(dsl.Decl{Kind: dsl.FragmentDecl, Name: "Unused", Text: "fragment Unused { Spacer }"})
	s.shows("a fragment no screen uses")
	if err := s.a.db.PutAsset("P", "a.svg", svg(20)); err != nil {
		t.Fatal(err)
	}
	s.a.refreshFromOutside()
	s.shows("an asset changed", "Drawn")
}

// Each version of a screen queued a render of its own: a burst of writes left
// minutes of renders of versions nobody would see.
func TestABurstOfVersionsRendersTheLastOne(t *testing.T) {
	started, release := make(chan float32, 8), make(chan struct{})
	b := &board{render: func(_ *dsl.Screen, _, scale float32) (*image.RGBA, error) {
		started <- scale
		<-release
		return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
	}}
	sc := &dsl.Screen{Name: "A"}
	ask := func(scale float32) snapshot { return b.snapshotOf(sc, snapKey{scale: scale}) }
	ask(1)
	<-started
	for scale := range 5 {
		ask(float32(scale + 2))
	}
	close(release)
	if got := <-started; got != 6 {
		t.Errorf("rendered %v after the one it was at, want the last asked for, 6", got)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ask(6).key.scale == 6 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if s := ask(6); s.key.scale != 6 || len(started) > 0 {
		t.Errorf("shows %v with %d renders more", s.key.scale, len(started))
	}
}

// Every frame waiting for its snapshot drew live: on a board of many, a
// second a frame till the last snapshot came.
func TestNoFrameDrawsLiveWhileManyWait(t *testing.T) {
	live := map[string]bool{}
	r := NewRegistry()
	r.Register("Probe", Component{Props: []Prop{{Name: "of", Type: String}}, Layout: func(c *Ctx) layout.Dimensions {
		live[c.String("of")] = true
		return layout.Dimensions{}
	}})
	b := board{zoom: 0.1, render: func(*dsl.Screen, float32, float32) (*image.RGBA, error) { select {} }}
	var screens []*dsl.Screen
	for i := range 20 {
		f, err := dsl.Parse(fmt.Sprintf(`screen "%d" width=100 height=100 { Probe of="%d" }`, i, i))
		if err != nil {
			t.Fatal(err)
		}
		screens = append(screens, f.Screens...)
	}
	sess := NewSession(r)
	for range 3 {
		clear(live)
		b.layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(800, 600))}, material.NewTheme(), sess, screens, nil, nil, "19")
		if !live["19"] || len(live) != 1 {
			t.Errorf("live %v, want the selected 19 alone", slices.Sorted(maps.Keys(live)))
		}
	}
	clear(live)
	b.layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(800, 600))}, material.NewTheme(), sess, screens[:maxWaitingLive], nil, nil, "")
	if len(live) != maxWaitingLive {
		t.Errorf("live %v, want the %d waiting", slices.Sorted(maps.Keys(live)), maxWaitingLive)
	}
}

// A render held every other up while it waited for its widgets to settle: a
// board of thirty screens took thirty times the wait.
func TestRendersSettleTogether(t *testing.T) {
	r := NewRegistry()
	r.Settle = 400 * time.Millisecond
	f, err := dsl.Parse(`screen "A" width=20 height=20 { Spacer }`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewSession(r).render(f.Screens[0], 1); err != nil { // makes the GPU's context
		t.Fatal(err)
	}
	const renders = 10
	start := time.Now()
	var wg sync.WaitGroup
	for range renders {
		wg.Go(func() {
			if _, err := NewSession(r).render(f.Screens[0], 1); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if took := time.Since(start); took > renders*r.Settle/2 {
		t.Errorf("%d renders took %v, each one's %v wait after the other", renders, took, r.Settle)
	}
}

// A frame was first rendered as a drag brought it into the window, and came
// in as the bare ground.
func TestFramesNearTheWindowAreReadyBeforeADrag(t *testing.T) {
	var mu sync.Mutex
	rendered := map[string]bool{}
	b := board{zoom: 0.5, render: func(sc *dsl.Screen, _, scale float32) (*image.RGBA, error) {
		mu.Lock()
		defer mu.Unlock()
		if scale < liveZoom { // every screen comes in full size too, later
			rendered[sc.Name] = true
		}
		return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
	}}
	var screens []*dsl.Screen
	places := map[string][2]float32{}
	for name, x := range map[string]float32{"In": 0, "Near": 1700, "Far": 2500} {
		f, err := dsl.Parse(fmt.Sprintf(`screen %q width=100 height=100 { Spacer }`, name))
		if err != nil {
			t.Fatal(err)
		}
		screens = append(screens, f.Screens...)
		places[name] = [2]float32{x, 0}
	}
	for range 20 {
		b.layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(800, 600))}, material.NewTheme(), NewSession(NewRegistry()), screens, places, nil, "")
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"In", "Near"}; !slices.Equal(slices.Sorted(maps.Keys(rendered)), want) {
		t.Errorf("rendered %v, want %v", slices.Sorted(maps.Keys(rendered)), want)
	}
}

// Every write made each screen's widgets anew, and one that is slow to make
// (a code view looking for its font) held the window while it was.
func TestWritesKeepTheSnapshotsWidgets(t *testing.T) {
	made := 0
	r := NewRegistry()
	r.Register("Slow", Component{Layout: func(c *Ctx) layout.Dimensions {
		State(c, func(*int) { made++ })
		return layout.Dimensions{}
	}})
	db := testDB(t)
	screen := func(body string) dsl.Decl {
		return dsl.Decl{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" width=20 height=20 { Flex { Slow ` + body + ` } }`}
	}
	if err := db.Replace("P", []dsl.Decl{screen("")}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(r), db, func() {})
	render := func() {
		t.Helper()
		if _, err := a.board.render(a.file.Screens[0], 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	a.act("open:P")
	render()
	if err := db.Put("P", "", screen("Spacer")); err != nil {
		t.Fatal(err)
	}
	a.refreshFromOutside()
	render()
	if made != 1 {
		t.Errorf("made the widget %d times, want once", made)
	}
	a.act("open:P")
	render()
	if made != 2 {
		t.Errorf("made %d times, want the project opened again to start over", made)
	}
}

// A snapshot smaller than the frame was stretched over it, blurred, till the
// one at the new zoom came. Zooming in shows the full size one kept ready,
// halved to a size near the frame's.
func TestAWaitingFrameIsNeverStretched(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	var blocked atomic.Bool
	b := board{zoom: 0.1, render: func(*dsl.Screen, float32, float32) (*image.RGBA, error) {
		if blocked.Load() {
			<-block
		}
		return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
	}}
	var screens []*dsl.Screen
	for i := range 2 * maxWaitingLive {
		f, err := dsl.Parse(fmt.Sprintf(`screen "%d" width=100 height=100 { Spacer }`, i))
		if err != nil {
			t.Fatal(err)
		}
		screens = append(screens, f.Screens...)
	}
	frame := func() {
		b.layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(800, 600))}, material.NewTheme(), NewSession(NewRegistry()), screens, nil, nil, "")
	}
	for range 40 {
		frame()
		time.Sleep(5 * time.Millisecond)
	}
	blocked.Store(true)
	for _, zoom := range []float32{0.15, 0.35, 0.9, 0.1} {
		b.zoom = zoom
		frame()
		for _, sc := range screens {
			if s, ok := b.frameSnapshot(sc, "", 1); !ok || s.key.scale < zoom || s.key.scale > max(2*zoom, 0.125) {
				t.Errorf("zoom %v: drew %s from a snapshot at %v (live %v)", zoom, sc.Name, s.key.scale, !ok)
			}
		}
	}
}

// A project of more screens than fit in memory keeps the full size of the
// ones nearest to the middle of the window.
func TestFullSizeSnapshotsStayUnderTheirLimit(t *testing.T) {
	b := board{zoom: 0.1, size: image.Pt(800, 600), render: func(*dsl.Screen, float32, float32) (*image.RGBA, error) {
		return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
	}}
	b.snaps, b.bigs = newSnapshots(0), newSnapshots(bigHalvings)
	var screens []*dsl.Screen
	var rects []image.Rectangle
	const side = 4000
	for i := range 12 {
		screens = append(screens, &dsl.Screen{Name: fmt.Sprint(i), Width: side, Height: side})
		rects = append(rects, image.Rect(0, 0, 400, 400).Add(image.Pt(i*400, 100)))
	}
	fit := bigsLimit / bigBytes(screens[0], 1)
	look := func(from int) {
		t.Helper()
		for range 60 {
			b.renderBigs(screens, rects, "", 1)
			time.Sleep(time.Millisecond)
		}
		b.bigs.mu.Lock()
		defer b.bigs.mu.Unlock()
		if _, near := b.bigs.done[fmt.Sprint(from)]; !near || len(b.bigs.done) != fit {
			t.Errorf("keeps %v, want %d with %d", slices.Sorted(maps.Keys(b.bigs.done)), fit, from)
		}
	}
	look(0)
	for i := range rects {
		rects[i] = rects[i].Sub(image.Pt(11*400, 0))
	}
	look(11)
}
