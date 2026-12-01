package dsl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestImport(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"lib/base.gockup":  `fragment Title text="" { H4 text=$text }`,
		"lib/cards.gockup": "import \"base.gockup\"\nfragment Card title=\"\" { Box { Title text=$title Slot } }\nscreen \"Showcase\" { Card }",
		// a diamond and a cycle: base comes twice, main imports itself through other
		"other.gockup": `import "main.gockup" import "lib/base.gockup"`,
		"main.gockup":  "import \"lib/cards.gockup\"\nimport \"other.gockup\"\nscreen \"A\" { Card title=\"Hi\" { Body text=\"x\" } }",
	})
	f, err := ParseFile(filepath.Join(dir, "main.gockup"))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Screens) != 1 {
		t.Errorf("imported screens leaked in: %d screens", len(f.Screens))
	}
	if got := dump(f.Screens[0].Root); got != `Box { H4 text="Hi" Body text="x" }` {
		t.Errorf("expanded = %s", got)
	}
	var rel []string
	for _, d := range f.Deps {
		r, _ := filepath.Rel(dir, d)
		rel = append(rel, r)
	}
	if strings.Join(rel, " ") != "lib/cards.gockup lib/base.gockup other.gockup" {
		t.Errorf("deps = %v", rel)
	}
	h4 := f.Screens[0].Root.Children[0]
	// the node comes from base.gockup, its text value was written in main.gockup
	if h4.File != filepath.Join(dir, "lib", "base.gockup") || h4.Props[0].File != "" {
		t.Errorf("H4 file = %q, its text from %q", h4.File, h4.Props[0].File)
	}
}

func TestImportErrors(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"a.gockup":      `fragment Dup { A }`,
		"b.gockup":      `fragment Dup { B }`,
		"bad.gockup":    "fragment F {\n  A text=$nope\n}",
		"broken.gockup": `fragment {`,
	})
	cases := map[string]string{
		`import "missing.gockup" screen "S" { A }`:               `line 1: import "missing.gockup": open ` + filepath.Join(dir, "missing.gockup") + `: no such file or directory`,
		`import "a.txt" screen "S" { A }`:                        `line 1: import "a.txt": only .gockup files can be imported`,
		`import "a.gockup" import "b.gockup" screen "S" { Dup }`: `line 1: fragment "Dup" is defined in both ` + filepath.Join(dir, "a.gockup") + ` and ` + filepath.Join(dir, "b.gockup"),
		`import "bad.gockup" screen "S" { A }`:                   filepath.Join(dir, "bad.gockup") + `: line 2: fragment F has no parameter "nope"`,
		`import "broken.gockup" screen "S" { A }`:                filepath.Join(dir, "broken.gockup") + `: line 1: expected fragment name, got "{"`,
		`import screen "S" { A }`:                                `line 1: expected the imported file's path, got "screen"`,
	}
	for src, want := range cases {
		_, err := ParseAt(src, filepath.Join(dir, "main.gockup"))
		if err == nil || err.Error() != want {
			t.Errorf("ParseAt(%q) = %v\nwant %s", src, err, want)
		}
	}
	if _, err := Parse(`import "a.gockup" screen "S" { A }`); err == nil || err.Error() != "line 1: import needs the importing file's path" {
		t.Errorf("Parse with import = %v", err)
	}
}
