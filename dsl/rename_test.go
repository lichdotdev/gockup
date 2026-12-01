package dsl

import "testing"

func renameDecls() []Decl {
	return []Decl{
		{FragmentDecl, "Link", `fragment Link to="" { Box goto=$to }`, ""},
		{FragmentDecl, "Back", `fragment Back open="Home" { Link to=$open { Logo } }`, ""},
		{FragmentDecl, "Logo", `fragment Logo src="logo.svg" { Image src=$src }`, ""},
		{ScreenDecl, "Home", `screen "Home" { Flex { Text text="Home" Box goto="Login" Logo } }`, "G"},
		{ScreenDecl, "Login", "screen \"Login\" {\n  Back\n  Link to=\"Home\"\n  Image src=\"logo.svg\"\n  Text text=\"logo.svg\"\n}", ""},
	}
}

func TestRenameScreen(t *testing.T) {
	got, err := RenameScreen(renameDecls(), "Home", "Start")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`fragment Link to="" { Box goto=$to }`,
		`fragment Back open="Start" { Link to=$open { Logo } }`,
		`fragment Logo src="logo.svg" { Image src=$src }`,
		`screen "Start" { Flex { Text text="Home" Box goto="Login" Logo } }`,
		"screen \"Login\" {\n  Back\n  Link to=\"Start\"\n  Image src=\"logo.svg\"\n  Text text=\"logo.svg\"\n}",
	}
	for i := range want {
		if got[i].Text != want[i] {
			t.Errorf("decl %d:\n%s\nwant\n%s", i, got[i].Text, want[i])
		}
	}
	if got[3].Name != "Start" || got[3].Group != "G" {
		t.Errorf("renamed decl = %#v", got[3])
	}
}

func TestRenameFragment(t *testing.T) {
	got, err := RenameFragment(renameDecls(), "Link", "NavLink")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Name != "NavLink" || got[0].Text != `fragment NavLink to="" { Box goto=$to }` ||
		got[1].Text != `fragment Back open="Home" { NavLink to=$open { Logo } }` ||
		got[4].Text != "screen \"Login\" {\n  Back\n  NavLink to=\"Home\"\n  Image src=\"logo.svg\"\n  Text text=\"logo.svg\"\n}" {
		t.Errorf("renamed:\n%s\n%s\n%s", got[0].Text, got[1].Text, got[4].Text)
	}
	if _, err := RenameFragment(renameDecls(), "Link", "nav link"); err == nil {
		t.Error("a fragment name with a space was taken")
	}
}

func TestRenameAsset(t *testing.T) {
	got, err := RenameAsset(renameDecls(), "logo.svg", "brand.svg")
	if err != nil {
		t.Fatal(err)
	}
	if got[2].Text != `fragment Logo src="brand.svg" { Image src=$src }` ||
		got[4].Text != "screen \"Login\" {\n  Back\n  Link to=\"Home\"\n  Image src=\"brand.svg\"\n  Text text=\"logo.svg\"\n}" {
		t.Errorf("renamed:\n%s\n%s", got[2].Text, got[4].Text)
	}
}
