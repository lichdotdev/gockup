package gockup

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/lichdotdev/gockup/dsl"
)

func overviewStudio(t *testing.T, decls ...dsl.Decl) *studio {
	db := testDB(t)
	if err := db.Replace("P", decls, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	return a
}

func groupedScreen(name, group string) dsl.Decl {
	return dsl.Decl{Kind: dsl.ScreenDecl, Name: name, Group: group, Text: `screen "` + name + `" { Spacer }`}
}

func TestAProjectWithGroupsOpensOnTheOverview(t *testing.T) {
	a := overviewStudio(t, groupedScreen("A", "G1"), groupedScreen("B", "G1"), groupedScreen("C", "G2"), groupedScreen("D", ""))
	ui := a.projectScreen()
	if !a.overview() || a.selName != "" {
		t.Fatalf("overview %v, selected %q", a.overview(), a.selName)
	}
	for _, want := range []string{`PageCard weight=1 name="G1" count="2 screens" edited="Edited just now"`, `name="G2" count="1 screen"`, `name="Ungrouped" count="1 screen"`, `Crumb text="Overview"`} {
		if !strings.Contains(ui, want) {
			t.Errorf("no %s in\n%s", want, ui)
		}
	}
	if strings.Contains(ui, "ToolBar") || strings.Contains(ui, "PresentButton") {
		t.Error("the overview shows the board's tools")
	}
	a.uiSess.Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(1200, 800))}, a.view)

	a.act("page:G2")
	if a.overview() || a.selName != "C" || strings.Contains(a.projectScreen(), "PageCard") {
		t.Errorf("in G2: overview %v, selected %q", a.overview(), a.selName)
	}
	a.act("page-all")
	if !a.overview() {
		t.Error("the Overview row does not go back to it")
	}
	a.act("dup:screen:C")
	if a.overview() || a.page != "G2" || a.selName != "C copy" {
		t.Errorf("a copy made from the overview: page %q, selected %q", a.page, a.selName)
	}
}

func TestAProjectWithNoGroupsOpensOnTheBoard(t *testing.T) {
	a := overviewStudio(t, groupedScreen("A", ""), groupedScreen("B", ""))
	if a.overview() || a.selName != "A" || len(a.boardScreens()) != 2 {
		t.Errorf("overview %v, selected %q, %d on the board", a.overview(), a.selName, len(a.boardScreens()))
	}
}

func TestDeletingThePagesSelectedScreenSelectsAnotherOfThePage(t *testing.T) {
	a := overviewStudio(t, groupedScreen("A", "G1"), groupedScreen("B", "G2"), groupedScreen("C", "G2"))
	a.act("sel:screen:B")
	a.act("del:screen:B")
	a.act("del:screen:B")
	if a.page != "G2" || a.selName != "C" {
		t.Errorf("page %q, selected %q", a.page, a.selName)
	}
	a.act("del:screen:C")
	a.act("del:screen:C")
	if !a.overview() {
		t.Errorf("the page's last screen deleted: paged %v, selected %q", a.paged, a.selName)
	}
}

func TestAPageGoneLeavesTheComponentSelected(t *testing.T) {
	a := overviewStudio(t, dsl.Decl{Kind: dsl.FragmentDecl, Name: "Gap", Text: `fragment Gap { Spacer }`}, groupedScreen("A", "G1"), groupedScreen("B", "G2"))
	a.act("page:G2")
	a.act("sel:fragment:Gap")
	a.act("grp:screen:B" + groupSep + "G1")
	if a.paged || a.selName != "Gap" {
		t.Errorf("paged %v, selected %q", a.paged, a.selName)
	}
}

func TestFreeNotesShowOnEveryPage(t *testing.T) {
	a := overviewStudio(t, groupedScreen("A", "G1"), groupedScreen("B", "G2"),
		dsl.Decl{Kind: dsl.NoteDecl, Name: "N", Text: `note "N" x=10 y=10 text="free"`},
		dsl.Decl{Kind: dsl.NoteDecl, Name: "M", Text: `note "M" on="A" x=10 y=10 text="pinned"`})
	a.act("page:G2")
	if notes := a.boardNotes(a.boardScreens()); len(notes) != 1 || notes[0].Name != "N" {
		t.Errorf("notes on G2: %v", notes)
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.Local)
	for want, at := range map[string]time.Time{
		"just now":     now.Add(-10 * time.Second),
		"1 minute ago": now.Add(-time.Minute),
		"2 hours ago":  now.Add(-2 * time.Hour),
		"yesterday":    now.Add(-13 * time.Hour),
		"Dec 1":        now.AddDate(0, 0, -2),
		"Dec 3, 2025":  now.AddDate(-1, 0, 0),
	} {
		if got := ago(at, now); got != want {
			t.Errorf("%v: %q, want %q", at, got, want)
		}
	}
}
