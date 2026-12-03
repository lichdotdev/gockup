package gockup

import (
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/layout"

	"github.com/lichdotdev/gockup/dsl"
	"github.com/lichdotdev/gockup/store"
)

func paged(name, group, body string) dsl.Decl {
	return dsl.Decl{Kind: dsl.ScreenDecl, Name: name, Group: group, Text: `screen "` + name + `" { ` + body + ` }`}
}

// windowAndModel are a window on two projects, P open and Q not, and the
// model's own connection to the same database.
func windowAndModel(t *testing.T) (a *studio, model *store.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gockup.db")
	open := func() *store.DB {
		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	db := open()
	for _, p := range []string{"P", "Q"} {
		if err := db.Replace(p, []dsl.Decl{
			{Kind: dsl.FragmentDecl, Name: "Gap", Text: `fragment Gap { Spacer }`},
			paged("A", "One", "Gap"), paged("B", "One", "Spacer"), paged("C", "Two", `Note text="Gap"`),
		}, nil); err != nil {
			t.Fatal(err)
		}
	}
	reg := NewRegistry()
	reg.Register("Note", Component{
		Props:  []Prop{{Name: "text", Type: String}},
		Layout: func(*Ctx) layout.Dimensions { return layout.Dimensions{} },
	})
	a = newStudio(single(reg), db, func() {})
	a.act("open:P")
	return a, open()
}

func put(t *testing.T, db *store.DB, project string, d dsl.Decl) {
	t.Helper()
	if err := db.Put(project, "", d); err != nil {
		t.Fatal(err)
	}
}

func TestChangesToAnotherProjectWaitToBeSeen(t *testing.T) {
	a, model := windowAndModel(t)
	// Gap is drawn by A; C only has its name in a text
	put(t, model, "Q", dsl.Decl{Kind: dsl.FragmentDecl, Name: "Gap", Text: `fragment Gap { Box }`})
	put(t, model, "Q", paged("D", "Two", "Spacer"))
	a.act("home")
	has(t, a.homeScreen(), `name="Q" detail="4 screens · 1 components" updated="2 screens changed by the model"`)
	if strings.Count(a.homeScreen(), "changed by the model") != 1 {
		t.Error("P is told changed too")
	}
	checkUI(t, a)

	// a window opened later knows too
	a = newStudio(a.sys, a.db, func() {})
	a.act("open:Q")
	checkUI(t, a)
	has(t, a.projectScreen(), `ChangedPage name="One" count="1" open="page:One"`, `ChangedPage name="Two" count="1"`,
		`edited="1 changed by the model"`, `open="page:One" dot="#34e08f"`)
	if !a.outlined["A"] || a.outlined["B"] || a.outlined["C"] || !a.outlined["D"] {
		t.Errorf("outlined %v", a.outlined)
	}
	a.act("sel:screen:A")
	a.act("page-all")
	if src := a.projectScreen(); strings.Contains(src, `ChangedPage name="One"`) || !strings.Contains(src, `ChangedPage name="Two"`) {
		t.Error("A was seen, D was not")
	}
	a.act("seen-all")
	if strings.Contains(a.projectScreen(), "ChangedStrip") || len(a.marked) != 0 {
		t.Errorf("marked all as seen, still marked: %v", a.marked)
	}
	a.act("home")
	if strings.Contains(a.homeScreen(), "changed by the model") {
		t.Error("the project's card still tells the changes")
	}
}

func TestTheUsersOwnChangesAreSeen(t *testing.T) {
	a, _ := windowAndModel(t)
	a.act("dup:screen:A")
	a.act("grp:screen:B" + groupSep + "Two")
	a.act("undo")
	if len(a.marked) != 0 {
		t.Errorf("marked %v", a.marked)
	}
	a.act("home")
	if strings.Contains(a.homeScreen(), "changed by the model") {
		t.Error("the card tells the user's changes as the model's")
	}
}

// A click between a write of the model's and the window's next look at the
// database reloads the project: the write is the model's all the same.
func TestAClickRightAfterTheModelsWriteDoesNotHideIt(t *testing.T) {
	a, model := windowAndModel(t)
	put(t, model, "P", paged("B", "One", "Box"))
	a.act("dup:screen:C")
	if !a.outlined["B"] || len(a.outlined) != 1 {
		t.Errorf("outlined %v, want B", a.outlined)
	}
}

func TestAChangeTakenBackIsNotOne(t *testing.T) {
	a, model := windowAndModel(t)
	put(t, model, "P", paged("B", "One", "Box"))
	a.catchUp()
	put(t, model, "P", paged("B", "One", "Spacer"))
	a.catchUp()
	if len(a.outlined) != 0 {
		t.Errorf("outlined %v", a.outlined)
	}
}

func TestAProjectTheModelCreatesIsAllNew(t *testing.T) {
	a, model := windowAndModel(t)
	if err := model.CreateProject("New", ""); err != nil {
		t.Fatal(err)
	}
	put(t, model, "New", paged("A", "", "Spacer"))
	a.act("home")
	has(t, a.homeScreen(), `updated="1 screen changed by the model"`)
}

func TestTheStripNamesAFewPages(t *testing.T) {
	a, model := windowAndModel(t)
	for _, g := range []string{"G1", "G2", "G3", "G4", "G5", "G6"} {
		put(t, model, "P", paged("in "+g, g, "Spacer"))
	}
	a.act("page-all")
	src := a.projectScreen()
	has(t, src, `ChangedStrip more="and 2 more"`)
	if n := strings.Count(src, "ChangedPage "); n != changedPagesShown {
		t.Errorf("%d pages named", n)
	}
	checkUI(t, a)
}
