package store

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
	if err := db.CreateProject("P", ""); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateProject("P", ""); err == nil {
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
	if err := db.Replace("P", []dsl.Decl{screen("A"), screen("B")}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Replace("P", []dsl.Decl{screen("C"), screen("A")}, nil); err != nil {
		t.Fatal(err)
	}
	if got := names(t, db, "P"); got != "screen:C screen:A" {
		t.Errorf("decls = %s", got)
	}
	// a failed import leaves the project as it was
	if err := db.Replace("P", []dsl.Decl{screen("X"), screen("X")}, nil); err == nil {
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
	if err := b.CreateProject("P", ""); err != nil {
		t.Fatal(err)
	}
	if v2, _ := a.Version(); v2 == v1 {
		t.Error("version did not change after another connection wrote")
	}
}

func TestMigrations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g.db")
	// a database from before migrations: the first schema, user_version 0
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(schema + `INSERT INTO projects (name) VALUES ('Old');`); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.MarkSynced("Old", nil, nil); err != nil {
		t.Errorf("synced_hash missing after migrating an old database: %v", err)
	}
	var v int
	db.db.QueryRow("PRAGMA user_version").Scan(&v)
	if v != len(migrations) {
		t.Errorf("user_version = %d, want %d", v, len(migrations))
	}
	// opening again applies nothing twice
	db.Close()
	if db, err = Open(path); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if _, err := db.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)+1)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "newer than this build") {
		t.Errorf("a newer database opened: %v", err)
	}
}

func TestReplaceUnchanged(t *testing.T) {
	db := open(t)
	v1 := []dsl.Decl{screen("A")}
	v2 := []dsl.Decl{screen("A"), screen("B")}
	if err := db.ReplaceUnchanged("P", v1, nil); err != nil {
		t.Fatalf("new project: %v", err)
	}
	if err := db.ReplaceUnchanged("P", v2, nil); err != nil {
		t.Fatalf("project unchanged since the import: %v", err)
	}
	if err := db.Put("P", "", screen("C")); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceUnchanged("P", v1, nil); !errors.Is(err, ErrChanged) {
		t.Errorf("work after the import was overwritten: %v", err)
	}
	if got := names(t, db, "P"); got != "screen:A screen:B screen:C" {
		t.Errorf("refused import still changed the project: %s", got)
	}
	cur, _ := db.Decls("P")
	if err := db.MarkSynced("P", cur, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceUnchanged("P", v1, nil); err != nil {
		t.Errorf("after an export: %v", err)
	}
	if err := db.Put("P", "", screen("D")); err != nil {
		t.Fatal(err)
	}
	if err := db.Replace("P", v2, nil); err != nil {
		t.Errorf("forced: %v", err)
	}
	if err := db.CreateProject("Empty", ""); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceUnchanged("Empty", v1, nil); err != nil {
		t.Errorf("an empty project has nothing to lose: %v", err)
	}
}

func TestAssets(t *testing.T) {
	db := open(t)
	if err := db.CreateProject("P", ""); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../x.svg", "a/b.png", ".hidden.svg", "x.gif", ""} {
		if err := db.PutAsset("P", bad, []byte("x")); err == nil {
			t.Errorf("asset %q accepted", bad)
		}
	}
	if err := db.PutAsset("P", "big.png", make([]byte, MaxAssetSize+1)); err == nil {
		t.Error("oversized asset accepted")
	}
	if err := db.PutAsset("P", "a.svg", []byte("<svg/>")); err != nil {
		t.Fatal(err)
	}
	if err := db.PutAsset("P", "a.svg", []byte("<svg></svg>")); err != nil {
		t.Fatal(err)
	}
	got, err := db.Assets("P")
	if err != nil || len(got) != 1 || string(got["a.svg"]) != "<svg></svg>" {
		t.Errorf("assets = %q, %v", got, err)
	}
	// an asset changed after the import is work an import must not drop
	if err := db.Replace("P", nil, map[string][]byte{"a.svg": []byte("<svg/>")}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutAsset("P", "b.png", []byte("png")); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceUnchanged("P", nil, nil); !errors.Is(err, ErrChanged) {
		t.Errorf("unsynced asset dropped: %v", err)
	}
	if err := db.DeleteAsset("P", "b.png"); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceUnchanged("P", nil, map[string][]byte{"../evil.svg": nil}); err == nil {
		t.Error("import with an unsafe asset name accepted")
	}
	if err := db.DeleteAsset("P", "b.png"); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting a missing asset: %v", err)
	}
}

func TestPlaces(t *testing.T) {
	db := open(t)
	if err := db.Replace("P", []dsl.Decl{screen("A"), screen("B")}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Place("P", "A", 120, -40.5); err != nil {
		t.Fatal(err)
	}
	if err := db.Place("P", "nope", 1, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("placing a missing screen: %v", err)
	}
	// a rename keeps the place
	if err := db.Put("P", "A", screen("A2")); err != nil {
		t.Fatal(err)
	}
	got, err := db.Places("P")
	if err != nil || len(got) != 1 || got["A2"] != [2]float32{120, -40.5} {
		t.Errorf("places = %v, %v", got, err)
	}
}

func TestGroups(t *testing.T) {
	db := open(t)
	if err := db.Replace("P", []dsl.Decl{{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`, Group: "Flow"}, screen("B")}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Put("P", "", dsl.Decl{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Box }`}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetGroup("P", dsl.ScreenDecl, "B", " Flow "); err != nil {
		t.Fatal(err)
	}
	if err := db.SetGroup("P", dsl.ScreenDecl, "nope", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("grouping a missing screen: %v", err)
	}
	decls, err := db.Decls("P")
	if err != nil || decls[0].Group != "Flow" || decls[1].Group != "Flow" {
		t.Errorf("an overwrite must keep the group, SetGroup trims it: %#v, %v", decls, err)
	}
}

func TestUndo(t *testing.T) {
	db := open(t)
	if err := db.Undo("P", time.Time{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("undo with no project: %v", err)
	}
	if err := db.Replace("P", []dsl.Decl{screen("A"), screen("B")}, nil); err != nil {
		t.Fatal(err)
	}
	steps := []func() error{
		func() error { return db.Place("P", "A", 10, 20) },
		func() error { return db.Move("P", dsl.ScreenDecl, "B", 0) },
		func() error { return db.Move("P", dsl.ScreenDecl, "B", 0) }, // changes nothing, so nothing to undo
		func() error { return db.SetGroup("P", dsl.ScreenDecl, "A", "G") },
		func() error { return db.Delete("P", dsl.ScreenDecl, "A") },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"B A(G) @10,20", "B A @10,20", "A B @10,20", "A B", ""} {
		if err := db.Undo("P", time.Time{}); err != nil {
			t.Fatal(err)
		}
		if got := describe(t, db); got != want {
			t.Errorf("after undo: %q, want %q", got, want)
		}
	}
	if err := db.Undo("P", time.Time{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("undo past the import: %v", err)
	}
	// a change from before since, when the project was opened, stays
	if err := db.Replace("P", []dsl.Decl{screen("A")}, nil); err != nil {
		t.Fatal(err)
	}
	opened := time.Now()
	if err := db.Place("P", "A", 5, 5); err != nil {
		t.Fatal(err)
	}
	if err := db.Undo("P", opened); err != nil {
		t.Fatal(err)
	}
	if err := db.Undo("P", opened); !errors.Is(err, ErrNotFound) {
		t.Errorf("undo of the import made before the project was opened: %v", err)
	}
	if got := describe(t, db); got != "A" {
		t.Errorf("after undo since opening: %q", got)
	}
}

func describe(t *testing.T, db *DB) string {
	t.Helper()
	decls, err := db.Decls("P")
	if err != nil {
		t.Fatal(err)
	}
	places, _ := db.Places("P")
	var parts []string
	for _, d := range decls {
		s := d.Name
		if d.Group != "" {
			s += "(" + d.Group + ")"
		}
		parts = append(parts, s)
	}
	for _, name := range slices.Sorted(maps.Keys(places)) {
		parts = append(parts, fmt.Sprintf("@%g,%g", places[name][0], places[name][1]))
	}
	return strings.Join(parts, " ")
}

func TestRedo(t *testing.T) {
	db := open(t)
	if err := db.Replace("P", []dsl.Decl{screen("A"), screen("B")}, nil); err != nil {
		t.Fatal(err)
	}
	opened := time.Now()
	if err := db.Redo("P", opened); !errors.Is(err, ErrNotFound) {
		t.Errorf("redo with nothing undone: %v", err)
	}
	if err := db.Place("P", "A", 10, 20); err != nil {
		t.Fatal(err)
	}
	if err := db.Move("P", dsl.ScreenDecl, "B", 0); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		do   func(string, time.Time) error
		want string
	}{
		{db.Undo, "A B @10,20"},
		{db.Undo, "A B"},
		{db.Redo, "A B @10,20"},
		{db.Undo, "A B"},
		{db.Redo, "A B @10,20"},
		{db.Redo, "B A @10,20"},
	} {
		if err := step.do("P", opened); err != nil {
			t.Fatal(err)
		}
		if got := describe(t, db); got != step.want {
			t.Errorf("got %q, want %q", got, step.want)
		}
	}
	if err := db.Redo("P", opened); !errors.Is(err, ErrNotFound) {
		t.Errorf("redo past the last change: %v", err)
	}
	// a new change after an undo drops what could be redone
	if err := db.Undo("P", opened); err != nil {
		t.Fatal(err)
	}
	if err := db.SetGroup("P", dsl.ScreenDecl, "A", "G"); err != nil {
		t.Fatal(err)
	}
	if err := db.Redo("P", opened); !errors.Is(err, ErrNotFound) {
		t.Errorf("redo after a new change: %v", err)
	}
	if err := db.Undo("P", opened); err != nil {
		t.Fatal(err)
	}
	if got := describe(t, db); got != "A B @10,20" {
		t.Errorf("undo of the new change: %q", got)
	}
}

func TestLastChange(t *testing.T) {
	db := open(t)
	if err := db.Replace("P", []dsl.Decl{screen("A")}, nil); err != nil {
		t.Fatal(err)
	}
	first, err := db.LastChange("P")
	if err != nil || first == 0 {
		t.Fatalf("after the import: %d, %v", first, err)
	}
	if err := db.Place("P", "A", 1, 1); err != nil {
		t.Fatal(err)
	}
	if last, _ := db.LastChange("P"); last <= first {
		t.Errorf("a change left the last change at %d, was %d", last, first)
	}
	if err := db.Undo("P", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if last, _ := db.LastChange("P"); last != first {
		t.Errorf("after an undo: %d, want %d", last, first)
	}
}

func TestArrange(t *testing.T) {
	db := open(t)
	if err := db.Replace("P", []dsl.Decl{screen("A"), screen("B")}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Place("P", "A", 5, 5); err != nil {
		t.Fatal(err)
	}
	if err := db.Arrange("P", map[string][2]float32{"A": {0, 0}, "B": {400, 0}}); err != nil {
		t.Fatal(err)
	}
	if got := describe(t, db); got != "A B @0,0 @400,0" {
		t.Errorf("arranged: %q", got)
	}
	if err := db.Arrange("P", map[string][2]float32{"nope": {1, 1}}); !errors.Is(err, ErrNotFound) {
		t.Errorf("arranging a missing screen: %v", err)
	}
	// one change, one undo
	if err := db.Undo("P", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := describe(t, db); got != "A B @5,5" {
		t.Errorf("after undo: %q", got)
	}
}

func TestRename(t *testing.T) {
	db := open(t)
	decls := []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Image src="a.svg" }`, Group: "G"},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Box goto="A" }`},
	}
	if err := db.Replace("P", decls, map[string][]byte{"a.svg": []byte("<svg/>")}); err != nil {
		t.Fatal(err)
	}
	if err := db.Place("P", "A", 7, 7); err != nil {
		t.Fatal(err)
	}
	next := []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "Start", Text: `screen "Start" { Image src="a.svg" }`, Group: "G"},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Box goto="Start" }`},
	}
	if err := db.Rename("P", dsl.ScreenDecl, "A", "Start", next); err != nil {
		t.Fatal(err)
	}
	if got := describe(t, db); got != "Start(G) B @7,7" {
		t.Errorf("after rename: %q", got)
	}
	if d, _ := db.Decls("P"); d[1].Text != `screen "B" { Box goto="Start" }` {
		t.Errorf("B = %q", d[1].Text)
	}
	if err := db.Rename("P", dsl.ScreenDecl, "B", "Start", next); err == nil {
		t.Error("renamed B onto Start")
	}
	if err := db.Rename("P", "asset", "a.svg", "b.svg", nil); err != nil {
		t.Fatal(err)
	}
	if a, _ := db.Assets("P"); a["b.svg"] == nil || a["a.svg"] != nil {
		t.Errorf("assets = %v", a)
	}
	if err := db.Rename("P", "asset", "b.svg", "b.txt", nil); err == nil {
		t.Error("renamed an asset to a .txt")
	}
	// one change, one undo each, the asset's name included
	if err := db.Undo("P", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if a, _ := db.Assets("P"); a["a.svg"] == nil || a["b.svg"] != nil {
		t.Errorf("undo of the asset's rename: %v", a)
	}
	if err := db.Undo("P", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := describe(t, db); got != "A(G) B @7,7" {
		t.Errorf("after two undos: %q", got)
	}
}

func TestUndoBringsDeletedAssetsBack(t *testing.T) {
	db := open(t)
	if err := db.Replace("P", []dsl.Decl{screen("A")}, map[string][]byte{"a.svg": []byte("<svg a/>")}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteAsset("P", "a.svg"); err != nil {
		t.Fatal(err)
	}
	if a, _ := db.Assets("P"); len(a) != 0 {
		t.Fatalf("after delete: %v", a)
	}
	// the name is free again for a new asset
	if err := db.PutAsset("P", "a.svg", []byte("<svg new/>")); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteAsset("P", "a.svg"); err != nil {
		t.Fatal(err)
	}
	if err := db.Undo("P", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if a, _ := db.Assets("P"); string(a["a.svg"]) != "<svg new/>" {
		t.Errorf("undo of the second delete: %q", a)
	}
	db.Undo("P", time.Time{}) // the put
	if err := db.Undo("P", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if a, _ := db.Assets("P"); string(a["a.svg"]) != "<svg a/>" {
		t.Errorf("undo of the first delete: %q", a)
	}
	if err := db.Redo("P", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if a, _ := db.Assets("P"); len(a) != 0 {
		t.Errorf("redo of the first delete: %v", a)
	}
	// an import over the project gives its assets back on undo too
	db.Undo("P", time.Time{})
	if err := db.Replace("P", []dsl.Decl{screen("A")}, map[string][]byte{"b.svg": []byte("<svg b/>")}); err != nil {
		t.Fatal(err)
	}
	db.Undo("P", time.Time{})
	if a, _ := db.Assets("P"); string(a["a.svg"]) != "<svg a/>" || a["b.svg"] != nil {
		t.Errorf("undo of the import: %v", a)
	}
}

func TestDeletedAssetGoesWithItsLastHistory(t *testing.T) {
	db := open(t)
	if err := db.Replace("P", []dsl.Decl{screen("A")}, map[string][]byte{"a.svg": []byte("<svg/>")}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteAsset("P", "a.svg"); err != nil {
		t.Fatal(err)
	}
	rows := func() int {
		var n int
		db.db.QueryRow("SELECT count(*) FROM assets").Scan(&n)
		return n
	}
	if rows() != 1 {
		t.Fatal("the deleted asset's bytes are gone at once")
	}
	for i := range historyLimit + 1 {
		if err := db.Place("P", "A", float32(i), 0); err != nil {
			t.Fatal(err)
		}
	}
	if rows() != 0 {
		t.Error("a deleted asset no history needs is still kept")
	}
}

func note(name, on string) dsl.Decl {
	return dsl.Decl{Kind: dsl.NoteDecl, Name: name, Text: fmt.Sprintf(`note %q on=%q text="why"`, name, on)}
}

func TestNotesAreStoredAndUndone(t *testing.T) {
	db := open(t)
	if err := db.Replace("P", []dsl.Decl{screen("A"), screen("B"), note("N1", "A"), note("N2", "B")}, nil); err != nil {
		t.Fatal(err)
	}
	if got := names(t, db, "P"); got != "screen:A screen:B note:N1 note:N2" {
		t.Fatalf("decls = %s", got)
	}
	if err := db.DeleteScreen("P", "A", []string{"N1"}); err != nil {
		t.Fatal(err)
	}
	if got := names(t, db, "P"); got != "screen:B note:N2" {
		t.Errorf("after deleting A and its note: %s", got)
	}
	if err := db.Undo("P", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := names(t, db, "P"); got != "screen:A screen:B note:N1 note:N2" {
		t.Errorf("one undo brings A and its note back: %s", got)
	}
}

func TestJourneysAreStoredAndUndone(t *testing.T) {
	db := open(t)
	j := dsl.Decl{Kind: dsl.JourneyDecl, Name: "J", Text: `journey "J" from="A"`}
	if err := db.Replace("P", []dsl.Decl{screen("A")}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Put("P", "", j); err != nil {
		t.Fatal(err)
	}
	if err := db.Delete("P", dsl.JourneyDecl, "J"); err != nil {
		t.Fatal(err)
	}
	if got := names(t, db, "P"); got != "screen:A" {
		t.Errorf("after deleting it: %s", got)
	}
	if err := db.Undo("P", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := names(t, db, "P"); got != "screen:A journey:J" {
		t.Errorf("after undoing: %s", got)
	}
}

func TestSettings(t *testing.T) {
	db := open(t)
	if v, err := db.Setting("theme"); v != "" || err != nil {
		t.Fatalf("unset = %q, %v", v, err)
	}
	for _, v := range []string{"light", "dark"} {
		if err := db.SetSetting("theme", v); err != nil {
			t.Fatal(err)
		}
		if got, _ := db.Setting("theme"); got != v {
			t.Errorf("theme = %q, want %q", got, v)
		}
	}
	if err := db.SetSetting("theme", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.Setting("theme"); got != "" {
		t.Errorf("forgotten theme = %q", got)
	}
}

func TestMoveIntoIsOneChange(t *testing.T) {
	db := open(t)
	if err := db.Replace("P", []dsl.Decl{screen("A"), screen("B"), screen("C")}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.MoveInto("P", dsl.ScreenDecl, "C", "G", 0); err != nil {
		t.Fatal(err)
	}
	if got := describe(t, db); got != "C(G) A B" {
		t.Errorf("after MoveInto: %q", got)
	}
	if err := db.Undo("P", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := describe(t, db); got != "A B C" {
		t.Errorf("after undo: %q", got)
	}
}

func TestDuplicate(t *testing.T) {
	db := open(t)
	a := screen("A")
	a.Group = "G"
	if err := db.Replace("P", []dsl.Decl{a, screen("B")}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Duplicate("P", "A", screen("A copy"), &[2]float32{400, 0}); err != nil {
		t.Fatal(err)
	}
	if got := describe(t, db); got != "A(G) A copy(G) B @400,0" {
		t.Errorf("after Duplicate: %q", got)
	}
	if err := db.Duplicate("P", "A", screen("A copy"), nil); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("a second copy of the same name: %v", err)
	}
	if err := db.Duplicate("P", "nope", screen("X"), nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("a copy of nothing: %v", err)
	}
	if err := db.Undo("P", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := describe(t, db); got != "A(G) B" {
		t.Errorf("after undo: %q", got)
	}
}

func TestDesignSystem(t *testing.T) {
	db := open(t)
	if err := db.CreateProject("P", "lich"); err != nil {
		t.Fatal(err)
	}
	if ds, err := db.DesignSystem("P"); err != nil || ds != "lich" {
		t.Errorf("DesignSystem = %q, %v; want lich", ds, err)
	}
	if err := db.SetDesignSystem("P", "material"); err != nil {
		t.Fatal(err)
	}
	ps, err := db.Projects()
	if err != nil || len(ps) != 1 || ps[0].DesignSystem != "material" {
		t.Errorf("Projects = %+v, %v; want P on material", ps, err)
	}
	if _, err := db.DesignSystem("Gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("DesignSystem of a missing project = %v, want ErrNotFound", err)
	}
	if err := db.SetDesignSystem("Gone", "x"); err == nil {
		t.Error("SetDesignSystem on a missing project succeeded")
	}
}

func TestUndoKeepsTheDatesOfTheScreensItLeaves(t *testing.T) {
	db := open(t)
	if err := db.Replace("P", []dsl.Decl{screen("A"), screen("B")}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec("UPDATE screens SET updated_at = '2020-01-02 03:04:05'"); err != nil {
		t.Fatal(err)
	}
	if err := db.Put("P", "", dsl.Decl{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer width=1 }`}); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second with the first's temporary table gone
		if err := db.Undo("P", time.Time{}); err != nil {
			t.Fatal(err)
		}
		edited, err := db.ScreensEdited("P")
		if err != nil || edited["A"].Year() != 2020 || edited["B"].Year() == 2020 {
			t.Errorf("after undo: %v, %v", edited, err)
		}
		if err := db.Redo("P", time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSeenIsKeptByProject(t *testing.T) {
	db := open(t)
	if err := db.Replace("Old", nil, nil); err != nil {
		t.Fatal(err)
	}
	if seen, err := db.Seen("Old"); seen != nil || err != nil {
		t.Errorf("nothing kept: %v, %v", seen, err)
	}
	if err := db.CreateProject("New", ""); err != nil {
		t.Fatal(err)
	}
	if seen, err := db.Seen("New"); seen == nil || len(seen) != 0 || err != nil {
		t.Errorf("a new project: %v, %v", seen, err)
	}
	want := map[string]uint64{"screen A": 1<<64 - 1}
	if err := db.SetSeen("New", want); err != nil {
		t.Fatal(err)
	}
	if err := db.RenameProject("New", "Newer"); err != nil {
		t.Fatal(err)
	}
	if seen, err := db.Seen("Newer"); !maps.Equal(seen, want) || err != nil {
		t.Errorf("kept %v, %v", seen, err)
	}
	if _, err := db.Seen("None"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such project: %v", err)
	}
}
