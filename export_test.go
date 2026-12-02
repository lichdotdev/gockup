package gockup

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lichdotdev/gockup/dsl"
	"github.com/lichdotdev/gockup/store"
)

func TestWritePNGs(t *testing.T) {
	s := newNoteStudio(t, dsl.Decl{Kind: dsl.ScreenDecl, Name: "Login / error", Text: `screen "Login / error" width=100 height=50 { Spacer }`})
	dir := t.TempDir()
	if err := writePNGs(dir, s.a.file.Screens, s.a.renderer()); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][2]int{"A.png": {720, 1280}, "Login - error.png": {200, 100}} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != want[0] || b.Dy() != want[1] {
			t.Errorf("%s is %v, want %dx%d: 2x", name, b.Size(), want[0], want[1])
		}
	}
}

func TestExportThenImportGoesBothWays(t *testing.T) {
	db := testDB(t)
	decls := []dsl.Decl{{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Image src="logo.svg" }`}}
	logo := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"/>`)
	if err := db.Replace("P", decls, map[string][]byte{"logo.svg": logo}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "p.gockup")
	if err := exportProject(db, "P", file); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry()
	n, assets, err := r.importProject(file, "Q", db.ReplaceUnchanged)
	if err != nil || n != 1 || assets != 1 {
		t.Fatalf("import = %d, %d, %v; want 1 declaration, 1 asset", n, assets, err)
	}
	got, err := db.Decls("Q")
	if err != nil || len(got) != 1 || got[0].Text != decls[0].Text {
		t.Errorf("Q holds %v, %v", got, err)
	}
	// changed since the export: the import leaves it
	if err := db.Put("P", "", dsl.Decl{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.importProject(file, "P", db.ReplaceUnchanged); err == nil || !strings.Contains(err.Error(), store.ErrChanged.Error()) {
		t.Errorf("import over changed work = %v, want it refused", err)
	}
}

func TestAPagesMenuExportsIt(t *testing.T) {
	s := newNoteStudio(t)
	if err := s.a.db.Replace("P", []dsl.Decl{{Kind: dsl.ScreenDecl, Name: "A", Group: "Sign in", Text: `screen "A" { Spacer }`}}, nil); err != nil {
		t.Fatal(err)
	}
	s.a.act("open:P")
	s.a.act("ctx:pagemenu:Sign in")
	if src := s.a.projectScreen(); !strings.Contains(src, `MenuItem text="Export page as PNGs" icon="export.svg" open="export-page:Sign in"`) {
		t.Errorf("no Export page in the page's menu")
	}
	s.a.act("folder:screen" + groupSep + "Sign in")
	s.a.act("menu:screen:A")
	if src := s.a.projectScreen(); !strings.Contains(src, `open="export-png:A"`) {
		t.Errorf("no Export PNG in the screen's menu")
	}
}

func TestAnImportOpensItsProject(t *testing.T) {
	s := newNoteStudio(t)
	file := filepath.Join(t.TempDir(), "Signup.gockup")
	if err := os.WriteFile(file, []byte(`screen "Form" { Spacer }`), 0o644); err != nil {
		t.Fatal(err)
	}
	s.a.act("home")
	msg, err := s.a.importFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if s.a.project != "Signup" || msg != "Imported Signup: 1 declaration, 0 assets" {
		t.Errorf("after the import: project %q, %q", s.a.project, msg)
	}
}

func TestAPageHeadIsFilledUnderItsMenu(t *testing.T) {
	s := newNoteStudio(t)
	if err := s.a.db.Replace("P", []dsl.Decl{{Kind: dsl.ScreenDecl, Name: "A", Group: "Sign in", Text: `screen "A" { Spacer }`}}, nil); err != nil {
		t.Fatal(err)
	}
	s.a.act("open:P")
	head := `GroupHead name="Sign in" count="1" bg="#302824"`
	if strings.Contains(s.a.projectScreen(), head) {
		t.Fatal("the head is filled with no menu open")
	}
	s.a.act("ctx:pagemenu:Sign in")
	if !strings.Contains(s.a.projectScreen(), head) {
		t.Errorf("the head is not filled under its menu")
	}
}
