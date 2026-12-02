package gockup

import (
	"slices"
	"strings"
	"testing"

	"github.com/lichdotdev/gockup/dsl"
)

func TestUsages(t *testing.T) {
	decls := []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "Login", Text: `screen "Login" { Card { Card } }`},
		{Kind: dsl.ScreenDecl, Name: "Home", Text: `screen "Home" { Screen }`},
		{Kind: dsl.ScreenDecl, Name: "Broken", Text: `screen "Broken" { Card {`},
		{Kind: dsl.FragmentDecl, Name: "Card", Text: `fragment Card { Box { Slot } }`},
		{Kind: dsl.FragmentDecl, Name: "Screen", Text: `fragment Screen { Card }`},
	}
	got := usages(decls, "Card")
	want := []itemUse{{dsl.ScreenDecl, "Login", 2}, {dsl.FragmentDecl, "Screen", 1}}
	if !slices.Equal(got, want) {
		t.Errorf("usages of Card = %v, want %v (Home only through Screen)", got, want)
	}
}

func TestTheInspectorListsAComponentsUses(t *testing.T) {
	s := newNoteStudio(t,
		dsl.Decl{Kind: dsl.FragmentDecl, Name: "Card", Text: `fragment Card { Spacer }`},
		dsl.Decl{Kind: dsl.FragmentDecl, Name: "Lone", Text: `fragment Lone { Spacer }`},
		dsl.Decl{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Card }`},
	)
	s.a.act("inspector")
	s.a.act("sel:fragment:Card")
	src := s.a.projectScreen()
	if !strings.Contains(src, "USED IN · 1") || !strings.Contains(src, `name="B" count="" open="sel:screen:B"`) {
		t.Errorf("Card's uses are not in the inspector")
	}
	s.a.act("sel:fragment:Lone")
	if !strings.Contains(s.a.projectScreen(), "Used nowhere") {
		t.Errorf("Lone is not used nowhere")
	}
}
