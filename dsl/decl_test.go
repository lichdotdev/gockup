package dsl

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitAndJoin(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"lib.gockup":  "fragment Title text=\"\" { H4 text=$text }\nscreen \"Showcase\" { Title }",
		"main.gockup": "import \"lib.gockup\"\n\n// the card\nfragment Card { Box { Slot } }\n\nscreen \"A\" width=200 {\n  Card { Title text=\"Hi\" }\n}\n",
	})
	decls, err := SplitFile(filepath.Join(dir, "main.gockup"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Decl{
		{FragmentDecl, "Card", "// the card\nfragment Card { Box { Slot } }", ""},
		{FragmentDecl, "Title", `fragment Title text="" { H4 text=$text }`, ""},
		{ScreenDecl, "A", "screen \"A\" width=200 {\n  Card { Title text=\"Hi\" }\n}", ""},
	}
	if len(decls) != len(want) {
		t.Fatalf("decls = %#v", decls)
	}
	for i := range want {
		if decls[i] != want[i] {
			t.Errorf("decl %d = %#v, want %#v", i, decls[i], want[i])
		}
	}
	f, err := Parse(JoinDecls(decls))
	if err != nil {
		t.Fatal(err)
	}
	if got := dump(f.Screens[0].Root); got != `Box { H4 text="Hi" }` {
		t.Errorf("joined file expands to %s", got)
	}
}

func TestParseDecl(t *testing.T) {
	d, err := ParseDecl("  screen \"A\" { Spacer }\n")
	if err != nil || d != (Decl{ScreenDecl, "A", `screen "A" { Spacer }`, ""}) {
		t.Errorf("decl = %#v, %v", d, err)
	}
	for src, want := range map[string]string{
		`fragment A { X } fragment B { Y }`:  "exactly one",
		``:                                   "exactly one",
		`import "x.gockup" screen "A" { X }`: "cannot import",
		`screen "A" {`:                       "line 1",
	} {
		if _, err := ParseDecl(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", src, err, want)
		}
	}
}

func TestParseDecls(t *testing.T) {
	decls := []Decl{
		{FragmentDecl, "Card", `fragment Card title="" { Box { H6 text=$title } }`, ""},
		{ScreenDecl, "A", `screen "A" { Card title="x" }`, ""},
	}
	f, err := ParseDecls(decls)
	if err != nil {
		t.Fatal(err)
	}
	if got := dump(f.Screens[0].Root); got != `Box { H6 text="x" }` {
		t.Errorf("expanded = %s", got)
	}
	if f.Screens[0].Root.File != "fragment Card" || f.Screens[0].Root.Children[0].Props[0].File != `screen "A"` {
		t.Errorf("labels: node %q, value %q", f.Screens[0].Root.File, f.Screens[0].Root.Children[0].Props[0].File)
	}
	bad := append(decls, Decl{ScreenDecl, "B", "screen \"B\" {\n  Card nope=1\n}", ""})
	if _, err := ParseDecls(bad); err == nil || err.Error() != `screen "B": line 2: fragment Card has no parameter "nope"` {
		t.Errorf("err = %v", err)
	}
	dup := append(decls, decls[1])
	if _, err := ParseDecls(dup); err == nil || !strings.Contains(err.Error(), "duplicate screen") {
		t.Errorf("err = %v", err)
	}
}

func TestGroups(t *testing.T) {
	src := `fragment Loose { Box }

group "Auth" {
  // the tab bar's cell
  fragment Tab label="" {
    Box { H6 text=$label }
  }

  fragment Field { Box }
}

group "Sign in" {
  screen "Login" {
    Tab label="x"
  }
}
`
	dir := writeFiles(t, map[string]string{"a.gockup": src})
	decls, err := SplitFile(filepath.Join(dir, "a.gockup"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Decl{
		{FragmentDecl, "Loose", "fragment Loose { Box }", ""},
		{FragmentDecl, "Tab", "// the tab bar's cell\nfragment Tab label=\"\" {\n  Box { H6 text=$label }\n}", "Auth"},
		{FragmentDecl, "Field", "fragment Field { Box }", "Auth"},
		{ScreenDecl, "Login", "screen \"Login\" {\n  Tab label=\"x\"\n}", "Sign in"},
	}
	if len(decls) != len(want) {
		t.Fatalf("decls = %#v", decls)
	}
	for i := range want {
		if decls[i] != want[i] {
			t.Errorf("decl %d = %#v\nwant %#v", i, decls[i], want[i])
		}
	}
	// writing them back and reading again changes nothing, indentation included
	if got := JoinDecls(decls); got != src {
		t.Errorf("joined:\n%s\nwant:\n%s", got, src)
	}
	for _, bad := range []string{`group "" { }`, `group "A" { fragment X { Box }`, `group A { }`} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}
