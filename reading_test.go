package gockup

import (
	"testing"

	"github.com/lichdotdev/gockup/dsl"
	"github.com/lichdotdev/gockup/store"
)

// A write from outside held the window for the whole project to be parsed
// again: 60ms and more in one of 400 screens.
func TestAWriteFromOutsideIsReadBeforeTheWindowWaits(t *testing.T) {
	path := t.TempDir() + "/p.db"
	open := func() *store.DB {
		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	db, model := open(), open()
	put := func(body string) {
		t.Helper()
		if err := model.Put("P", "", dsl.Decl{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { ` + body + ` }`}); err != nil {
			t.Fatal(err)
		}
	}
	if err := model.CreateProject("P", ""); err != nil {
		t.Fatal(err)
	}
	put("Spacer")
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	if a.readAhead() != nil {
		t.Error("read the project with nothing written")
	}
	put("Flex")
	a.ahead = a.readAhead()
	if a.ahead == nil {
		t.Fatal("did not read the write")
	}
	if !a.catchUp() || a.file != a.ahead.file {
		t.Error("the load parsed again what was read ahead")
	}

	put("Box")
	a.ahead = a.readAhead()
	put("Stack")
	if !a.catchUp() || a.file.Screens[0].Root.Type != "Stack" {
		t.Errorf("shows %s, want the last write, made after the reading", a.file.Screens[0].Root.Type)
	}
}
