package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lichdotdev/gockup/dsl"
)

func open(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "sub", "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func screen(name string) dsl.Decl {
	return dsl.Decl{Kind: dsl.ScreenDecl, Name: name, Text: `screen "` + name + `" { Spacer }`}
}

func names(t *testing.T, db *DB, project string) string {
	t.Helper()
	decls, err := db.Decls(project)
	if err != nil {
		t.Fatal(err)
	}
	var ns []string
	for _, d := range decls {
		ns = append(ns, string(d.Kind)+":"+d.Name)
	}
	return strings.Join(ns, " ")
}

func TestItems(t *testing.T) {
	db := open(t)
	if err := db.CreateProject("P"); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateProject("P"); err == nil {
		t.Error("duplicate project created")
	}
	card := dsl.Decl{Kind: dsl.FragmentDecl, Name: "Card", Text: "fragment Card { Box }"}
	for _, d := range []dsl.Decl{screen("A"), screen("B"), card, screen("C")} {
		if err := db.Put("P", "", d); err != nil {
			t.Fatal(err)
		}
	}
	if got := names(t, db, "P"); got != "fragment:Card screen:A screen:B screen:C" {
		t.Errorf("decls = %s", got)
	}
	// overwriting keeps the position, renaming too
	if err := db.Put("P", "", dsl.Decl{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Box }`}); err != nil {
		t.Fatal(err)
	}
	if err := db.Put("P", "B", screen("B2")); err != nil {
		t.Fatal(err)
	}
	if err := db.Put("P", "B2", screen("C")); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("rename onto C: %v", err)
	}
	if err := db.Put("P", "nope", screen("D")); !errors.Is(err, ErrNotFound) {
		t.Errorf("replace missing: %v", err)
	}
	if err := db.Move("P", dsl.ScreenDecl, "C", 0); err != nil {
		t.Fatal(err)
	}
	if got := names(t, db, "P"); got != "fragment:Card screen:C screen:A screen:B2" {
		t.Errorf("after rename and move = %s", got)
	}
	if err := db.Move("P", dsl.ScreenDecl, "C", 99); err != nil {
		t.Fatal(err)
	}
	if err := db.Delete("P", dsl.ScreenDecl, "A"); err != nil {
		t.Fatal(err)
	}
	if got := names(t, db, "P"); got != "fragment:Card screen:B2 screen:C" {
		t.Errorf("after move to end and delete = %s", got)
	}
	if err := db.Put("P", "", dsl.Decl{Kind: "bogus", Name: "x"}); err == nil {
		t.Error("bogus kind accepted")
	}
	if err := db.Put("Q", "", screen("A")); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing project: %v", err)
	}
	ps, err := db.Projects()
	if err != nil || len(ps) != 1 || ps[0].Screens != 2 || ps[0].Fragments != 1 {
		t.Errorf("projects = %+v, %v", ps, err)
	}
	if err := db.DeleteProject("P"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Decls("P"); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted project still there: %v", err)
	}
}

func TestReplace(t *testing.T) {
	db := open(t)
	if err := db.Replace("P", []dsl.Decl{screen("A"), screen("B")}); err != nil {
		t.Fatal(err)
	}
	if err := db.Replace("P", []dsl.Decl{screen("C"), screen("A")}); err != nil {
		t.Fatal(err)
	}
	if got := names(t, db, "P"); got != "screen:C screen:A" {
		t.Errorf("decls = %s", got)
	}
	// a failed import leaves the project as it was
	if err := db.Replace("P", []dsl.Decl{screen("X"), screen("X")}); err == nil {
		t.Error("duplicate accepted")
	}
	if got := names(t, db, "P"); got != "screen:C screen:A" {
		t.Errorf("after failed import = %s", got)
	}
}

func TestVersionSeesOtherConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g.db")
	a, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	v1, _ := a.Version()
	if err := b.CreateProject("P"); err != nil {
		t.Fatal(err)
	}
	if v2, _ := a.Version(); v2 == v1 {
		t.Error("version did not change after another connection wrote")
	}
}
