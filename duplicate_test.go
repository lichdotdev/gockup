package gockup

import (
	"strings"
	"testing"

	"github.com/lichdotdev/gockup/dsl"
)

func TestDuplicating(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.FragmentDecl, Name: "Card", Text: "// a card\nfragment Card { Box { Slot } }"},
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" width=200 { Card { Button text="A" goto="B" } }`, Group: "G"},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Place("P", "A", 100, 50); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("dup:screen:A")
	a.act("dup:screen:A")
	a.act("dup:fragment:Card")
	var got []string
	for _, d := range a.decls {
		got = append(got, d.Name+"("+d.Group+")")
	}
	if strings.Join(got, " ") != "Card() CardCopy() A(G) A copy 2(G) A copy(G) B()" {
		t.Errorf("after duplicating: %v", got)
	}
	if i := findDecl(a.decls, dsl.ScreenDecl, "A copy"); i < 0 || a.decls[i].Text != `screen "A copy" width=200 { Card { Button text="A" goto="B" } }` {
		t.Errorf("the copy's source: %+v", a.decls)
	}
	if i := findDecl(a.decls, dsl.FragmentDecl, "CardCopy"); i < 0 || a.decls[i].Text != "// a card\nfragment CardCopy { Box { Slot } }" {
		t.Errorf("the fragment copy's source: %+v", a.decls)
	}
	if p := a.places["A copy"]; p != [2]float32{320, 50} {
		t.Errorf("the copy's frame at %v, want beside A at 320,50", p)
	}
	if a.selKind != dsl.FragmentDecl || a.selName != "CardCopy" {
		t.Errorf("selected %s %s, want the last copy", a.selKind, a.selName)
	}
	if !strings.Contains(a.projectScreen(), `MenuItem text="Duplicate"`) {
		a.act("menu:screen:A")
		if !strings.Contains(a.projectScreen(), `MenuItem text="Duplicate" icon="copy.svg" key="Ctrl+D" open="dup:screen:A"`) {
			t.Error("no Duplicate in the row's menu")
		}
	}
}
