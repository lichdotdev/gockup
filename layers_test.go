package gockup

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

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
	a := newStudio(NewRegistry(), db, func() {})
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
	if got := color.NRGBAModel.Convert(img.At(31, 50)).(color.NRGBA); got != highlightColor {
		t.Errorf("Card's edge is %v, want the highlight", got)
	}
	if got := color.NRGBAModel.Convert(img.At(50, 50)).(color.NRGBA); got == highlightColor {
		t.Error("the highlight fills the Card")
	}
}
