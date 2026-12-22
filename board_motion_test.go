package gockup

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/lichdotdev/gockup/dsl"
	"github.com/lichdotdev/gockup/store"
)

func parsedRoot(t *testing.T, body string) *dsl.Node {
	t.Helper()
	f, err := dsl.Parse(`screen "S" { ` + body + ` }`)
	if err != nil {
		t.Fatal(err)
	}
	return f.Screens[0].Root
}

func TestChangedNodesAreTheOnesWrittenAnew(t *testing.T) {
	many := func(text string) string {
		var b strings.Builder
		for i := range 2 * maxStops {
			fmt.Fprintf(&b, "Text text=%q\n", fmt.Sprint(text, i))
		}
		return b.String()
	}
	for name, c := range map[string]struct {
		old, new string
		want     []string // type, and text if it has one
	}{
		"nothing":               {`Flex { Text text="a" }`, "Flex {\n  Text text=\"a\" }", nil},
		"a property":            {`Flex { Text text="a" Text text="b" }`, `Flex { Text text="a" Text text="c" }`, []string{"Text c"}},
		"one added":             {`Flex { Text text="a" Text text="b" }`, `Flex { Text text="a" Text text="new" Text text="b" }`, []string{"Text new"}},
		"added and edited":      {`Flex { Text text="a" Box radius=1 }`, `Flex { Text text="a" Text text="new" Box radius=2 }`, []string{"Text new", "Box"}},
		"one taken out":         {`Flex { Text text="a" Inset { Text text="b" Spacer } }`, `Flex { Text text="a" Inset { Text text="b" } }`, []string{"Inset"}},
		"another type":          {`Flex { Text text="a" }`, `Flex { Box }`, []string{"Box"}},
		"a container and in it": {`Flex spacing=1 { Text text="a" }`, `Flex spacing=2 { Text text="b" }`, []string{"Flex", "Text b"}},
		"too many are one":      {`Flex { Text text="a" Inset { ` + many("x") + ` } }`, `Flex { Text text="b" Inset { ` + many("y") + ` } }`, []string{"Text b", "Inset"}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, n := range changedNodes(parsedRoot(t, c.old), parsedRoot(t, c.new)) {
				v, _ := n.Prop("text")
				got = append(got, strings.TrimSpace(n.Type+" "+v.Str))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestANewScreenIsMadeOfAFewParts(t *testing.T) {
	root := parsedRoot(t, `Box { Flex { Text text="a" Flex { Text text="b" Text text="c" Text text="d" } } }`)
	if got := partsOf(root); len(got) != 4 || got[0].Type != "Text" {
		t.Errorf("%d parts, want the four texts", len(got))
	}
	if got := partsOf(parsedRoot(t, `Spacer`)); len(got) != 1 {
		t.Errorf("%d parts of a screen of one node, want it", len(got))
	}
}

// painted is a 100x100 snapshot at 1 px per dp, on white, with rects in black.
func painted(rects ...image.Rectangle) snapshot {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for _, r := range rects {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				img.SetRGBA(x, y, color.RGBA{A: 0xff})
			}
		}
	}
	return newSnapshot(snapKey{1, 1, 1}, img, 0)
}

func TestChangesComeOneByOneOnlyWhenNothingElseMoved(t *testing.T) {
	sc := &dsl.Screen{Name: "S", Width: 100, Height: 100}
	field, button := image.Rect(20, 20, 60, 30), image.Rect(20, 50, 60, 60)
	e := func(before snapshot) *edit {
		e := &edit{before: before}
		e.found.Store(&found{[]image.Rectangle{field, button}, 1})
		return e
	}
	stops := stopsOf(sc, e(painted(button)), painted(field))
	if len(stops) != 2 || stops[0].cover.max.X > 70 || stops[1].cover.empty() {
		t.Errorf("each change should have its own cover: %+v", stops)
	}
	// a line under them moved
	stops = stopsOf(sc, e(painted(image.Rect(0, 80, 100, 82))), painted(field, image.Rect(0, 90, 100, 92)))
	if len(stops) != 2 || stops[0].cover.max != f32.Pt(100, 100) || !stops[1].cover.empty() {
		t.Errorf("the whole frame should come at the first stop: %+v", stops)
	}
}

// pointerStudio is a studio on a project the model writes to from a
// connection of its own, its window drawn by frame at a time the test moves.
type pointerStudio struct {
	t     *testing.T
	a     *studio
	model *store.DB
	now   time.Time
	input input.Router
}

func newPointerStudio(t *testing.T, decls ...dsl.Decl) *pointerStudio {
	path := t.TempDir() + "/p.db"
	open := func() *store.DB {
		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	p := &pointerStudio{t: t, model: open(), now: time.Now()}
	if err := p.model.Replace("P", decls, nil); err != nil {
		t.Fatal(err)
	}
	sys := single(NewRegistry())
	p.a = newStudio(sys, open(), func() {})
	sys.layoutMu = &p.a.mu
	p.a.act("open:P")
	p.frame()
	p.a.board.zoom = 0.9 // under liveZoom, where frames draw from snapshots
	return p
}

func (p *pointerStudio) frame() *op.Ops {
	p.a.mu.Lock()
	defer p.a.mu.Unlock()
	ops := new(op.Ops)
	p.a.frame(layout.Context{Ops: ops, Now: p.now, Source: p.input.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1400, 900))})
	p.input.Frame(ops)
	return ops
}

// pass draws the window through d, at 60 frames a second.
func (p *pointerStudio) pass(d time.Duration) {
	for end := p.now.Add(d); p.now.Before(end); {
		p.now = p.now.Add(16 * time.Millisecond)
		p.frame()
	}
}

// until draws frames till done, in real time for what is under way off the window.
func (p *pointerStudio) until(what string, done func() bool) {
	p.t.Helper()
	for range 400 {
		p.frame()
		p.a.mu.Lock()
		ok := done()
		p.a.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	p.t.Fatalf("never %s", what)
}

func (p *pointerStudio) write(d dsl.Decl) {
	p.t.Helper()
	if err := p.model.Put("P", "", d); err != nil {
		p.t.Fatal(err)
	}
	p.a.mu.Lock()
	defer p.a.mu.Unlock()
	if !p.a.catchUp() {
		p.t.Fatal("the window saw no write")
	}
	p.now = time.Now()
}

func screenDecl(name, body string) dsl.Decl {
	return dsl.Decl{Kind: dsl.ScreenDecl, Name: name, Text: fmt.Sprintf("screen %q width=200 height=200 { %s }", name, body)}
}

func box(col string) string {
	return fmt.Sprintf(`Box color=%q { Sized width=100 height=40 { Spacer } }`, col)
}

func TestThePointerGoesToEachChange(t *testing.T) {
	p := newPointerStudio(t, screenDecl("A", `Flex { `+box("#ff0000")+box("#00ff00")+` }`), screenDecl("B", "Spacer"))
	p.a.act("sel:screen:B")
	b := &p.a.board
	p.until("drew A's snapshot", func() bool { _, ok := b.drawnNow("A"); return ok })

	p.write(screenDecl("A", `Flex { `+box("#0000ff")+box("#00ffff")+` }`))
	p.until("went to the changes", func() bool { return len(b.model.queue) == 2 })
	first := b.model.queue[0]
	if first.area.min.Y != 0 || first.area.max.Y != 40 || first.cover.empty() || first.cover.max.Y > 60 {
		t.Errorf("the first stop: %+v", first)
	}

	// the second box is as it was till the pointer gets there
	blue := func() bool {
		t.Helper()
		img, err := shoot(p.frame(), image.Pt(1400, 900))
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(b.frames, func(f boardFrame) bool { return f.name == "A" })
		at := b.offset.Add(b.frames[i].place.Add(f32.Pt(10, 60)).Mul(b.zoom)).Round()
		return img.RGBAAt(at.X, at.Y).B > 0x80
	}
	p.pass(b.model.travel + revealFor)
	if blue() {
		t.Error("the second change shows with the pointer at the first")
	}
	p.pass(lookFor - revealFor)
	if len(b.model.queue) != 1 {
		t.Fatalf("%d stops left, want the second", len(b.model.queue))
	}
	p.pass(b.model.travel + revealFor)
	if !blue() {
		t.Error("the second change does not show with the pointer at it")
	}

	p.pass(lookFor)
	if len(b.edits) != 0 || !b.model.shown {
		t.Errorf("after the last: %d edits left, pointer shown %v; want none, and it waiting", len(b.edits), b.model.shown)
	}
	p.now = p.now.Add(waitFor + fadeFor)
	p.frame()
	if b.model.shown {
		t.Error("the pointer never leaves")
	}
}

func TestThePointerMakesANewScreen(t *testing.T) {
	p := newPointerStudio(t, screenDecl("A", "Spacer"))
	b := &p.a.board
	p.frame()
	p.write(screenDecl("New", `Flex { `+box("#ff0000")+box("#00ff00")+` }`))
	p.until("went to the new screen", func() bool { return len(b.model.queue) > 0 })
	for _, s := range b.model.queue {
		if s.screen != "New" || s.cover.empty() || s.ground.A == 0 {
			t.Errorf("a part of the new screen is not hidden till the pointer is there: %+v", s)
		}
	}
	if got := b.arrival("New", b.edits["New"].at.Add(arriveFor/2)); got <= 0 || got >= 1 {
		t.Errorf("New halfway in: %v", got)
	}
}

func TestThePointerSkipsFramesOutOfSight(t *testing.T) {
	p := newPointerStudio(t, screenDecl("A", "Spacer"), screenDecl("B", "Spacer"))
	b := &p.a.board
	p.frame()
	b.offset = f32.Pt(-1e5, 0)
	p.write(screenDecl("B", box("#ff0000")))
	p.frame()
	if len(b.edits)+len(b.model.queue) != 0 {
		t.Errorf("%d edits and %d stops out of sight", len(b.edits), len(b.model.queue))
	}
}

func TestThePointerHasTheAgentsName(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{screenDecl("A", "Spacer")}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	for client, want := range map[string]string{"claude-code": "Claude Code", "codex-mcp-client": "Codex", "my-script": unknownWriter} {
		var out strings.Builder
		in := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":%q}}}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"write_item","arguments":{"project":"P","source":"screen \"A\" { Box }"}}}
`, client)
		if err := NewRegistry().ServeMCP(db, strings.NewReader(in), &out); err != nil {
			t.Fatal(err)
		}
		if got := a.writer(); got != want {
			t.Errorf("%s writes as %q, want %q", client, got, want)
		}
	}
}

// A frame that came late made the pointer jump over what it missed.
func TestThePointerDoesNotJumpAfterALateFrame(t *testing.T) {
	p := newPointerStudio(t, screenDecl("A", "Spacer"), screenDecl("B", "Spacer"))
	b := &p.a.board
	p.write(screenDecl("B", box("#ff0000")))
	p.until("left for the change", func() bool { return b.model.moving })
	p.pass(100 * time.Millisecond)
	gone := p.now.Sub(b.model.since)
	p.now = p.now.Add(150 * time.Millisecond)
	p.frame()
	if step := p.now.Sub(b.model.since) - gone; step > longFrame {
		t.Errorf("the pointer went %v on in one frame, want %v at most", step, longFrame)
	}
}

// replaying is a window the pointer moves in, the rest of it replayed.
func replaying(t *testing.T) *pointerStudio {
	p := newPointerStudio(t, screenDecl("A", `Flex { `+box("#ff0000")+` }`), screenDecl("B", "Spacer"))
	b := &p.a.board
	p.a.act("sel:screen:B")
	p.until("drew the snapshots", func() bool { _, ok := b.drawnNow("A"); return ok })
	p.write(screenDecl("A", `Flex { `+box("#0000ff")+` }`))
	p.until("left for the change", func() bool { return b.model.moving && !p.laidOut() })
	return p
}

// laidOut draws a frame and reports whether the whole window was laid out for it.
func (p *pointerStudio) laidOut() bool {
	was := p.a.uiSess.frame
	ops := new(op.Ops)
	p.a.frame(layout.Context{Ops: ops, Now: p.now, Source: p.input.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1400, 900))})
	p.input.Frame(ops)
	return p.a.uiSess.frame != was
}

func TestAReplayedWindowLooksLaidOut(t *testing.T) {
	p := replaying(t)
	size := image.Pt(1400, 900)
	for _, d := range []time.Duration{100 * time.Millisecond, p.a.board.model.travel} {
		p.pass(d)
		was := p.a.uiSess.frame
		replayed, err := shoot(p.frame(), size)
		if err != nil {
			t.Fatal(err)
		}
		if p.a.uiSess.frame != was {
			t.Fatal("the window was laid out for a frame only the pointer moved in")
		}
		p.a.still.ok = false
		whole, err := shoot(p.frame(), size)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(replayed.Pix, whole.Pix) {
			t.Errorf("%v on, the replayed window is not the one laid out", d)
		}
	}
}

func TestInputReachesAReplayedWindow(t *testing.T) {
	p := replaying(t)
	b := &p.a.board
	for _, c := range []struct {
		key  key.Name
		want tool
	}{{"H", toolHand}, {"V", toolMove}} {
		if p.laidOut() {
			t.Fatal("not replayed")
		}
		p.input.Queue(key.Event{Name: c.key, State: key.Press})
		if !p.laidOut() || b.tool != c.want {
			t.Errorf("%s pressed in a replayed window: the tool is %v, want %v", c.key, b.tool, c.want)
		}
		p.until("replayed again", func() bool { return !p.laidOut() })
	}

	at := b.offset.Add(b.frames[slices.IndexFunc(b.frames, func(f boardFrame) bool { return f.name == "A" })].place.Add(f32.Pt(30, 100)).Mul(b.zoom))
	mouse := func(kind pointer.Kind, buttons pointer.Buttons) {
		p.input.Queue(pointer.Event{Kind: kind, Source: pointer.Mouse, Buttons: buttons, Position: at})
	}
	mouse(pointer.Move, 0)
	p.frame()
	mouse(pointer.Press, pointer.ButtonPrimary)
	p.frame()
	mouse(pointer.Release, 0)
	p.frame()
	if p.a.selName != "A" {
		t.Errorf("a click on A in a replayed window: %s is selected", p.a.selName)
	}
}

func TestAWindowAskedForAFrameIsLaidOut(t *testing.T) {
	p := replaying(t)
	if p.laidOut() {
		t.Fatal("not replayed")
	}
	p.a.invalidate()
	if !p.laidOut() {
		t.Error("what changed off the window does not show till the pointer stops")
	}
}
