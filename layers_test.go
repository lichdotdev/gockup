package gockup

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/lichdotdev/gockup/dsl"
)

func TestTheSelectedScreenShowsItsLayers(t *testing.T) {
	db := testDB(t)
	screen := `screen "A" { Flex { Card { Button text="Go" } } }`
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.FragmentDecl, Name: "Card", Text: `fragment Card { Box { Slot } }`},
		{Kind: dsl.ScreenDecl, Name: "A", Text: screen},
	}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("sel:screen:A")
	src := a.projectScreen()
	for _, want := range []string{`LayerRow name="Flex"`, `LayerRow name="Card" detail="" icon="component.svg"`, `LayerRow name="Button" detail="Go"`} {
		if !strings.Contains(src, want) {
			t.Errorf("no %s in the sidebar", want)
		}
	}
	card := strings.Index(screen, "Card")
	a.act(fmt.Sprintf("layer:%d", card))
	if want := (layerRef{`screen "A"`, card}); a.layer != want {
		t.Errorf("layer = %v, want %v", a.layer, want)
	}
	a.act(fmt.Sprintf("fold:layer%sscreen \"A\"%s%d", groupSep, groupSep, card))
	if strings.Contains(a.projectScreen(), `LayerRow name="Button"`) {
		t.Error("the Card folded still shows its Button")
	}
}

func TestTheHighlightedLayerIsOutlinedOnItsFrame(t *testing.T) {
	decls := []dsl.Decl{
		{Kind: dsl.FragmentDecl, Name: "Card", Text: `fragment Card { Box color="#ffffff" { Spacer width=40 height=40 } }`},
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" width=100 height=100 { Center { Card } }`},
	}
	f, err := dsl.ParseDecls(decls)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(NewRegistry())
	s.highlight = layerRef{`screen "A"`, strings.Index(decls[1].Text, "Card")}
	img, err := s.render(f.Screens[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	// the Card is the 40x40 box in the middle: 30..70
	highlighted := func(c color.NRGBA) bool {
		// the GPU's sRGB round trip may be off by one
		near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 1 }
		return near(c.R, highlightColor.R) && near(c.G, highlightColor.G) && near(c.B, highlightColor.B) && c.A == highlightColor.A
	}
	if got := color.NRGBAModel.Convert(img.At(31, 50)).(color.NRGBA); !highlighted(got) {
		t.Errorf("Card's edge is %v, want the highlight", got)
	}
	if got := color.NRGBAModel.Convert(img.At(50, 50)).(color.NRGBA); highlighted(got) {
		t.Error("the highlight fills the Card")
	}
}

func TestDraggingTheSidebarsEdgeResizesIt(t *testing.T) {
	s := newNoteStudio(t)
	drag := func(dx float32) {
		at := f32.Pt(float32(sideMargin+s.a.sideWidth-3), 400)
		s.send(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
			pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at.Add(f32.Pt(dx, 0))},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at.Add(f32.Pt(dx, 0))},
		)
		s.frame()
	}
	drag(50)
	if s.a.sideWidth != sideDefault+50 || s.a.board.covered.X != sideDefault+50+2*sideMargin {
		t.Errorf("width %d, board covered %d after dragging 50 right", s.a.sideWidth, s.a.board.covered.X)
	}
	// the context menu still opens 8dp past the card's right edge: the row
	// starts 24dp in, 10 around the card and 14 inside it
	s.a.act("menu:screen:A")
	if want := fmt.Sprintf("dx=%d", sideDefault+50+8-14); !strings.Contains(s.a.projectScreen(), want) {
		t.Errorf("the row's menu does not open beside the wider sidebar: no %s", want)
	}
	s.a.act("menu-close")
	drag(-1000)
	if s.a.sideWidth != sideMin {
		t.Errorf("width %d after dragging far left, want %d", s.a.sideWidth, sideMin)
	}
	drag(1000)
	if s.a.sideWidth != sideMax {
		t.Errorf("width %d after dragging far right, want %d", s.a.sideWidth, sideMax)
	}
}

// Drag events queued between two frames are all in the handle's place at the
// last frame: adding each to the width already moved made the edge overshoot
// and come back, flickering.
func TestTheSidebarsEdgeFollowsTheDragBetweenFrames(t *testing.T) {
	s := newNoteStudio(t)
	at := f32.Pt(float32(sideMargin+s.a.sideWidth-3), 400)
	s.send(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at})
	s.router.Queue(
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at.Add(f32.Pt(10, 0))},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at.Add(f32.Pt(20, 0))},
	)
	s.frame()
	s.frame()
	if s.a.sideWidth != sideDefault+20 {
		t.Errorf("width %d after a 20 drag in two steps, want %d", s.a.sideWidth, sideDefault+20)
	}
	s.send(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at.Add(f32.Pt(30, 0))})
	if s.a.sideWidth != sideDefault+30 {
		t.Errorf("width %d after the pointer went to 30, want %d", s.a.sideWidth, sideDefault+30)
	}
}

func TestSelectingAScreenEntersItsFolder(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`, Group: "Flow"},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`, Group: "Flow"},
		{Kind: dsl.ScreenDecl, Name: "C", Text: `screen "C" { Spacer }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("sel:screen:B")
	if !a.paged || a.page != "Flow" || len(a.boardScreens()) != 2 {
		t.Errorf("after selecting B: paged %v page %q, %d screens on the board", a.paged, a.page, len(a.boardScreens()))
	}
	a.act("sel:screen:C")
	if !a.paged || a.page != "" || len(a.boardScreens()) != 1 {
		t.Errorf("a screen in no folder opens Ungrouped: paged %v page %q, %d screens", a.paged, a.page, len(a.boardScreens()))
	}
}

func TestFoldersStartClosedButTheSelectedOnes(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.FragmentDecl, Name: "Gap", Text: `fragment Gap { Spacer }`, Group: "Bits"},
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Gap }`, Group: "One"},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`, Group: "Two"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	src := a.projectScreen()
	if strings.Contains(src, `Row name="A"`) || strings.Contains(src, `Row name="B"`) {
		t.Error("at open, with nothing selected, a folder is open")
	}
	a.act("page:One")
	src = a.projectScreen()
	if !strings.Contains(src, `Row name="A"`) || strings.Contains(src, `Row name="B"`) {
		t.Errorf("in One: A's folder open (selected), B's closed; A shown %v, B shown %v", strings.Contains(src, `Row name="A"`), strings.Contains(src, `Row name="B"`))
	}
	a.act("folder:" + string(dsl.ScreenDecl) + groupSep + "Two")
	if !strings.Contains(a.projectScreen(), `Row name="B"`) {
		t.Error("a click on the closed folder does not open it")
	}
	a.act("tab:fragment")
	if strings.Contains(a.projectScreen(), `Row name="Gap"`) {
		t.Error("a component folder starts open")
	}
}

func TestTheScreensRowFoldsItsWholeTree(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Overlay { Flex { Spacer } } }`}}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("sel:screen:A")
	fold := "fold:layer" + groupSep + `screen "A"`
	src := a.projectScreen()
	if !strings.Contains(src, `Row name="A"`) || !strings.Contains(src, "fold="+strconv.Quote(fold)) {
		t.Fatalf("the screen's row has no fold:\n%s", src)
	}
	if root := src[strings.Index(src, `LayerRow name="Overlay"`):]; !strings.Contains(root[:strings.Index(root, "\n")], `fold=""`) {
		t.Error("the root layer has a chevron of its own")
	}
	a.act(fold)
	if src := a.projectScreen(); strings.Contains(src, "LayerRow") {
		t.Errorf("the screen folded still shows layers:\n%s", src)
	}
}

func TestADeepTreeShrinksItsStepAndScrollsWhatStillOverflows(t *testing.T) {
	indents := func(screen string) (steps []int, width int) {
		db := testDB(t)
		if err := db.Replace("P", []dsl.Decl{{Kind: dsl.ScreenDecl, Name: "A", Text: screen}}, nil); err != nil {
			t.Fatal(err)
		}
		a := newStudio(single(NewRegistry()), db, func() {})
		a.act("open:P")
		a.act("sel:screen:A")
		src := a.projectScreen()
		i := strings.Index(src, "LayerScroll width=")
		if i < 0 {
			t.Fatal("no LayerScroll in the sidebar")
		}
		width, _ = strconv.Atoi(strings.Fields(src[i+len("LayerScroll width="):])[0])
		prev := -1
		for line := range strings.SplitSeq(src, "\n") {
			if !strings.Contains(line, "LayerRow ") {
				continue
			}
			at := strings.Index(line, " indent=")
			n, _ := strconv.Atoi(strings.Fields(line[at+len(" indent="):])[0])
			if prev >= 0 {
				steps = append(steps, n-prev)
			}
			prev = n
		}
		return steps, width
	}
	view := sideDefault - sideTreeInset

	steps, width := indents(`screen "A" { Flex { Flex { Text text="x" } } }`)
	if steps[0] != layerStep || width != view {
		t.Errorf("shallow tree: steps %v, width %d; want %d and %d", steps, width, layerStep, view)
	}

	deep := strings.Repeat("Flex { ", 12) + `Text text="x"` + strings.Repeat(" }", 12)
	steps, width = indents(`screen "A" { ` + deep + ` }`)
	if steps[0] >= layerStep || steps[0] < layerStepMin {
		t.Errorf("12 levels: step %d, want under %d and at least %d", steps[0], layerStep, layerStepMin)
	}
	if width != view {
		t.Errorf("12 levels: width %d, want the sidebar's %d", width, view)
	}

	deeper := strings.Repeat("Flex { ", 40) + `Text text="x"` + strings.Repeat(" }", 40)
	steps, width = indents(`screen "A" { ` + deeper + ` }`)
	if steps[0] != layerStepMin || width <= view {
		t.Errorf("40 levels: step %d, width %d; want %d and wider than %d", steps[0], width, layerStepMin, view)
	}
}
