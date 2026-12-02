package dsl

import (
	"strings"
	"testing"
)

func TestParseNote(t *testing.T) {
	f, err := Parse(`screen "Login" { Spacer }
// why the eye
note "Note 1" on="Login" status=doing x=64 y=210.5 by="user" date="2026-12-01" text="Password gets an eye:\nthe review asked"
note "Free" text="Recovery flow to draw"`)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Notes) != 2 {
		t.Fatalf("notes = %d", len(f.Notes))
	}
	n := *f.Notes[0]
	want := Note{Name: "Note 1", On: "Login", Status: NoteDoing, X: 64, Y: 210.5, By: "user", Date: "2026-12-01", Text: "Password gets an eye:\nthe review asked", Line: 3}
	n.Source = ""
	if n != want {
		t.Errorf("note = %#v\nwant %#v", n, want)
	}
	if !strings.HasPrefix(f.Notes[0].Source, "// why the eye\nnote") {
		t.Errorf("source = %q", f.Notes[0].Source)
	}
	if free := f.Notes[1]; free.On != "" || free.Status != NoteTodo {
		t.Errorf("free note = %#v, want no screen and to do", free)
	}
}

func TestBadNotes(t *testing.T) {
	for src, want := range map[string]string{
		`note "A" status=later`:              "status",
		`note "A" color="#fff"`:              "unknown note property",
		`note "A" x="1"`:                     "x must be a number",
		`note "A" on=Login`:                  "on must be",
		`note "A" text="a" { Spacer }`:       "expected",
		`note "A" text="a" note "A" text=""`: "duplicate note",
		`note A text="a"`:                    "note name string",
	} {
		if _, err := Parse(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", src, err, want)
		}
	}
}

func TestNoteDecls(t *testing.T) {
	d, err := ParseDecl(`note "N" on="A" text="hi"`)
	if err != nil || d != (Decl{NoteDecl, "N", `note "N" on="A" text="hi"`, ""}) {
		t.Fatalf("decl = %#v, %v", d, err)
	}
	if d.Label() != `note "N"` {
		t.Errorf("label = %s", d.Label())
	}
	decls := []Decl{{ScreenDecl, "A", `screen "A" { Spacer }`, ""}, d}
	f, err := ParseDecls(decls)
	if err != nil || len(f.Notes) != 1 || f.Notes[0].On != "A" {
		t.Fatalf("file notes = %v, %v", f, err)
	}
	if _, err := ParseDecls(append(decls, d)); err == nil || !strings.Contains(err.Error(), "duplicate note") {
		t.Errorf("a note twice: %v", err)
	}
	back, err := Parse(JoinDecls(decls))
	if err != nil || len(back.Notes) != 1 {
		t.Errorf("joined: %v, %v", back, err)
	}
}

func TestRenameScreenMovesItsNotes(t *testing.T) {
	decls := []Decl{
		{ScreenDecl, "A", `screen "A" { Spacer }`, ""},
		{NoteDecl, "N", `note "N" on="A" text="A stays"`, ""},
	}
	out, err := RenameScreen(decls, "A", "B")
	if err != nil {
		t.Fatal(err)
	}
	if out[1].Text != `note "N" on="B" text="A stays"` {
		t.Errorf("note = %s", out[1].Text)
	}
}
