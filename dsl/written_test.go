package dsl

import "testing"

func TestExpandedNodesKnowWhereTheyWereWritten(t *testing.T) {
	decls := []Decl{
		{FragmentDecl, "Card", `fragment Card { Box { Inset { Slot } } }`, ""},
		{ScreenDecl, "A", `screen "A" { Flex { Card { Button text="Go" } } }`, ""},
	}
	f, err := ParseDecls(decls)
	if err != nil {
		t.Fatal(err)
	}
	w, err := ParseWritten(decls[1].Text)
	if err != nil {
		t.Fatal(err)
	}
	flex, card := w.Root, w.Root.Children[0]
	button := card.Children[0]
	label := decls[1].Label()
	root := f.Screens[0].Root
	box := root.Children[0]
	if !root.WrittenAt(label, flex.Off) || root.WrittenAt(label, card.Off) {
		t.Errorf("Flex: off %d calls %v", root.Off, root.Calls)
	}
	if !box.WrittenAt(label, card.Off) || box.Type != "Box" {
		t.Errorf("the Card call should stand for its Box: %+v", box)
	}
	if b := box.Children[0].Children[0]; b.Type != "Button" || !b.WrittenAt(label, button.Off) {
		t.Errorf("the Button in Card's slot: %+v", b)
	}
	if box.Children[0].WrittenAt(label, card.Off) {
		t.Error("Card's Inset is not the call")
	}
}
