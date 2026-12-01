package gockup

import (
	"strings"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/lichdotdev/gockup/dsl"
)

func TestAppActions(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.FragmentDecl, Name: "Gap", Text: `fragment Gap { Spacer }`},
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Gap }`},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Box goto="A" }`},
	}); err != nil {
		t.Fatal(err)
	}
	a := newStudio(NewRegistry(), db, func() {})
	check := func(step string) {
		t.Helper()
		// the generated UI must hold together; its gotos are actions, not screens
		for _, p := range a.ui.Validate(&dsl.File{Screens: []*dsl.Screen{a.view}}) {
			if !strings.Contains(p.Msg, "goto") {
				t.Errorf("%s: app UI problem: %s", step, p)
			}
		}
		a.uiSess.Layout(layout.Context{Ops: new(op.Ops)}, a.view)
	}
	check("home")
	a.act("open:P")
	if a.view.Name != "project" || a.selKind != dsl.ScreenDecl || a.selName != "A" || a.canvas.Name != "A" {
		t.Fatalf("open: view %s, selected %s %s", a.view.Name, a.selKind, a.selName)
	}
	check("project")
	a.act("sel:fragment:Gap")
	if a.canvas == nil || a.canvas.Name != "component Gap" {
		t.Errorf("component canvas = %v, err %v", a.canvas, a.loadErr)
	}
	check("component")
	a.act("move:screen:0:B")
	if decls, _ := db.Decls("P"); decls[1].Name != "B" {
		t.Errorf("move: %v", decls)
	}
	a.act("del:screen:A")
	if a.status != "" || len(a.decls) != 3 {
		t.Fatal("first click deleted")
	}
	a.act("del:screen:A")
	if !strings.Contains(a.status, "not deleted") {
		t.Errorf("deleting the goto target: status %q", a.status)
	}
	a.act("del:screen:B")
	a.act("del:screen:B")
	if len(a.decls) != 2 {
		t.Errorf("after delete: %v (status %q)", a.decls, a.status)
	}
	a.act("del-project:P")
	a.act("home")
	a.act("del-project:P")
	if a.confirm == "" {
		t.Error("a click elsewhere should reset the confirmation, so this one only arms it")
	}
	a.act("del-project:P")
	if ps, _ := db.Projects(); len(ps) != 0 {
		t.Errorf("projects = %v", ps)
	}
	a.act("new-project")
	a.act("home")
	a.act("new-project")
	if ps, _ := db.Projects(); len(ps) != 2 || a.project != "Untitled 2" {
		t.Errorf("projects = %v, open %q", ps, a.project)
	}
	check("new project")
}
