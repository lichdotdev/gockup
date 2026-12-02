package gockup

import (
	"image"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

func TestAppActions(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.FragmentDecl, Name: "Gap", Text: `fragment Gap { Spacer }`},
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Gap }`},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Box goto="A" }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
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

func TestAppReopensWhereItWasAfterARestart(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	before := newStudio(single(NewRegistry()), db, func() {})
	before.act("open:P")
	before.act("sel:screen:B")
	// what the restart hands the new build
	t.Setenv(appStateEnv, before.savedState())
	after := newStudio(single(NewRegistry()), db, func() {})
	if after.project != "P" || after.selKind != dsl.ScreenDecl || after.selName != "B" || after.view.Name != "project" {
		t.Errorf("reopened at project %q, %s %q, view %s", after.project, after.selKind, after.selName, after.view.Name)
	}
	if os.Getenv(appStateEnv) != "" {
		t.Error("state env leaked to a later restart")
	}
}

func TestAppSidebarGroups(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.FragmentDecl, Name: "Tab", Text: `fragment Tab { Spacer }`, Group: "Auth"},
		{Kind: dsl.FragmentDecl, Name: "Gap", Text: `fragment Gap { Spacer }`},
		{Kind: dsl.FragmentDecl, Name: "Field", Text: `fragment Field { Spacer }`, Group: "Auth"},
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Tab }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("tab:fragment")
	ui := a.projectScreen()
	for _, want := range []string{`Section title="COMPONENTS · 3"`, `Section title="AUTH"`, `Section title="UNGROUPED"`, `Section title="IMAGES · 0"`} {
		if !strings.Contains(ui, want) {
			t.Fatalf("assets tab, no %s:\n%s", want, ui)
		}
	}
	// folders start closed, but the selected item's
	if strings.Contains(a.projectScreen(), `Row name="Field"`) {
		t.Error("a closed group lists its items")
	}
	a.act("folder:fragment" + groupSep + "Auth")
	if !strings.Contains(a.projectScreen(), `Row name="Field"`) {
		t.Error("an opened group does not list its items")
	}
	// down from Tab goes past Gap, which is in no group, to after Field
	a.act("sel:fragment:Tab")
	a.act("move:fragment:2:Tab")
	if d, _ := db.Decls("P"); d[2].Name != "Tab" {
		t.Errorf("order = %v", d)
	}
	a.act("menu:fragment:Gap")
	a.act("sel:fragment:Gap")
	a.act("menu:fragment:Gap")
	if !strings.Contains(a.projectScreen(), `text="Move to Auth"`) {
		t.Error("the more menu does not offer the other groups")
	}
	a.act("newgrp:fragment:Gap")
	a.act("grp:fragment:Tab" + groupSep)
	d, _ := db.Decls("P")
	groups := map[string]string{}
	for _, x := range d {
		groups[x.Name] = x.Group
	}
	if groups["Gap"] != "Group 1" || groups["Tab"] != "" || groups["Field"] != "Auth" || a.menu != "" {
		t.Errorf("groups = %v, menu %q", groups, a.menu)
	}
	check := a.ui.Validate(&dsl.File{Screens: []*dsl.Screen{a.view}})
	for _, p := range check {
		if !strings.Contains(p.Msg, "goto") {
			t.Errorf("app UI problem: %s", p)
		}
	}
}

// The snapshots render in the background with the design system's
// components, whose text shaper the window uses too: the window's layout and
// theirs must never run at once (go test -race).
func TestSnapshotsDoNotLayOutWithTheWindow(t *testing.T) {
	th := material.NewTheme()
	r := NewRegistry()
	r.Register("Label", Component{Props: []Prop{{Name: "text", Type: String}}, Layout: func(c *Ctx) layout.Dimensions {
		return material.Body1(th, c.String("text")).Layout(c.Gtx)
	}})
	db := testDB(t)
	var decls []dsl.Decl
	for _, n := range []string{"A", "B", "C", "D"} {
		decls = append(decls, dsl.Decl{Kind: dsl.ScreenDecl, Name: n, Text: `screen "` + n + `" { Label text="shaped text, fi ffl" }`})
	}
	if err := db.Replace("P", decls, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(r), db, func() {})
	a.act("open:P")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		a.board.zoom *= 1.3 // new snapshot scales keep the background busy
		if a.board.zoom > 3 {
			a.board.zoom = 0.2
		}
		a.uiSess.Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(1280, 800))}, a.view)
		a.mu.Unlock()
	}
}

func TestTipShowsWhileThePointerIsOver(t *testing.T) {
	a := &studio{}
	ui := a.registry(material.NewTheme())
	f, err := dsl.Parse(`screen "A" { Inset left=50 top=50 { Tip text="Move" key="V" { Spacer width=20 height=20 } } }`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(ui)
	var router input.Router
	frame := func() {
		ops := new(op.Ops)
		s.Layout(layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(200, 200))}, f.Screens[0])
		router.Frame(ops)
	}
	hover := func() bool {
		for _, e := range s.state["A"] {
			if h, ok := e.v.(*tipState); ok {
				return h.hover
			}
		}
		return false
	}
	frame()
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(60, 60)})
	frame()
	if !hover() {
		t.Error("no tip with the pointer over the button")
	}
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(150, 150)})
	frame()
	if hover() {
		t.Error("the tip stays after the pointer left")
	}
}

func TestTipKeepsItsButtonClickable(t *testing.T) {
	a := &studio{}
	ui := a.registry(material.NewTheme())
	f, err := dsl.Parse(`screen "A" { Inset left=50 top=50 { Tip text="Hand" key="H" { Image src="hand.svg" width=16 goto="tool:hand" } } }`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(ui)
	s.SetAssets(appIcons())
	var got string
	s.Goto = func(target string) { got = target }
	var router input.Router
	frame := func() {
		ops := new(op.Ops)
		s.Layout(layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(200, 200))}, f.Screens[0])
		router.Frame(ops)
	}
	frame()
	at := f32.Pt(58, 58)
	// a real pointer hovers first, which opens the tip
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: at})
	frame()
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at},
	)
	frame()
	if got != "tool:hand" {
		t.Errorf("click on the tipped button: goto %q", got)
	}
}

func TestCtrlZUndoesTheLastChange(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("move:screen:0:B")
	var router input.Router
	frame := func() {
		ops := new(op.Ops)
		a.uiSess.Layout(layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(1200, 800))}, a.view)
		router.Frame(ops)
	}
	frame()
	router.Queue(
		key.Event{Name: "Z", State: key.Press, Modifiers: key.ModShortcut},
		key.Event{Name: "Z", State: key.Release, Modifiers: key.ModShortcut},
	)
	frame()
	if len(a.decls) != 2 || a.decls[0].Name != "A" {
		t.Errorf("after Ctrl+Z: %v, status %q", a.decls, a.status)
	}
	router.Queue(
		key.Event{Name: "Z", State: key.Press, Modifiers: key.ModShortcut | key.ModShift},
		key.Event{Name: "Z", State: key.Release, Modifiers: key.ModShortcut | key.ModShift},
	)
	frame()
	if len(a.decls) != 2 || a.decls[0].Name != "B" {
		t.Errorf("after Ctrl+Shift+Z: %v, status %q", a.decls, a.status)
	}
	a.act("redo")
	if a.status != "" {
		t.Errorf("redo with nothing undone: status %q", a.status)
	}
	a.act("undo")
	// the import came before the project was opened: it stays, and that is no error
	a.act("undo")
	if a.status != "" || len(a.decls) != 2 {
		t.Errorf("undo past the opening: %v, status %q", a.decls, a.status)
	}
}

func TestAppPagesGrid(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`},
		{Kind: dsl.ScreenDecl, Name: "C", Text: `screen "C" { Spacer }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("view:grid")
	ui := a.projectScreen()
	if strings.Count(ui, "Cell name=") != 3 || !strings.Contains(ui, `Cell name="A" open="sel:screen:A" border="#9b8cff"`) || strings.Contains(ui, "Row name=") {
		t.Errorf("grid:\n%s", ui)
	}
	a.uiSess.Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(1200, 800))}, a.view)
	a.act("sel:screen:B")
	if a.selName != "B" {
		t.Errorf("a click on a cell selects %q", a.selName)
	}
	a.act("tab:asset")
	if strings.Contains(a.projectScreen(), "ViewSwitch") {
		t.Error("the assets tab shows the list or grid switch of the pages")
	}
	a.act("tab:screen")
	a.act("view:list")
	if strings.Contains(a.projectScreen(), "Cell name=") {
		t.Error("the list still shows cells")
	}
}

func TestAppGroupViews(t *testing.T) {
	db := testDB(t)
	scr := func(name, group string) dsl.Decl {
		return dsl.Decl{Kind: dsl.ScreenDecl, Name: name, Group: group, Text: `screen "` + name + `" { Spacer }`}
	}
	if err := db.Replace("P", []dsl.Decl{scr("A", "G1"), scr("B", "G1"), scr("C", "G2"), scr("D", "")}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	onBoard := func() []string {
		var names []string
		for _, sc := range a.boardScreens() {
			names = append(names, sc.Name)
		}
		return names
	}
	if got := onBoard(); len(got) != 4 {
		t.Errorf("all screens: %v", got)
	}
	a.act("page:G1")
	ui := a.projectScreen()
	if got := onBoard(); !slices.Equal(got, []string{"A", "B"}) || !strings.Contains(ui, `Crumb text="G1"`) || !strings.Contains(ui, `GroupHead name="G1" count="2" bg="#9b8cff26"`) {
		t.Errorf("inside G1: board %v\n%s", got, ui)
	}
	if !a.board.fit {
		t.Error("entering a group does not frame its screens")
	}
	// a screen of another group takes the board to its group
	a.act("sel:screen:C")
	if got := onBoard(); !slices.Equal(got, []string{"C"}) {
		t.Errorf("after selecting C: %v", got)
	}
	a.act("page:")
	if got := onBoard(); !slices.Equal(got, []string{"D"}) || a.selName != "D" {
		t.Errorf("ungrouped: %v, selected %s", got, a.selName)
	}
	// a group emptied by a move leaves the board on every screen
	a.act("page:G2")
	a.act("grp:screen:C" + groupSep + "G1")
	if got := onBoard(); len(got) != 4 {
		t.Errorf("after G2 emptied: %v", got)
	}
	a.act("page:G1")
	a.act("page-all")
	if got := onBoard(); len(got) != 4 || strings.Contains(a.projectScreen(), `Crumb text="G1"`) {
		t.Errorf("all again: %v", got)
	}
	check := a.ui.Validate(&dsl.File{Screens: []*dsl.Screen{a.view}})
	for _, p := range check {
		if !strings.Contains(p.Msg, "goto") {
			t.Errorf("app UI problem: %s", p)
		}
	}
}

func TestAppTidyUp(t *testing.T) {
	db := testDB(t)
	scr := func(name, group string) dsl.Decl {
		return dsl.Decl{Kind: dsl.ScreenDecl, Name: name, Group: group, Text: `screen "` + name + `" width=360 height=640 { Spacer }`}
	}
	if err := db.Replace("P", []dsl.Decl{scr("A", "G1"), scr("B", "G1"), scr("C", "G2"), scr("D", "")}, nil); err != nil {
		t.Fatal(err)
	}
	// a mess: frames dragged on top of each other
	for _, n := range []string{"A", "B", "C", "D"} {
		if err := db.Place("P", n, 10, 10); err != nil {
			t.Fatal(err)
		}
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("tidy")
	places, _ := db.Places("P")
	rect := func(n string) image.Rectangle {
		p := places[n]
		return image.Rect(int(p[0]), int(p[1]), int(p[0])+360, int(p[1])+640)
	}
	names := []string{"A", "B", "C", "D"}
	for i, x := range names {
		for _, y := range names[i+1:] {
			if rect(x).Overlaps(rect(y)) {
				t.Errorf("after tidy up, %s %v is over %s %v", x, rect(x), y, rect(y))
			}
		}
	}
	// no goto between them, no journey: rows in the sidebar's order
	if places["A"][1] != places["D"][1] || !(places["A"][0] < places["B"][0] && places["B"][0] < places["C"][0] && places["C"][0] < places["D"][0]) {
		t.Errorf("screens on no journey, in rows: %v", places)
	}
	if !a.board.fit {
		t.Error("tidy up does not frame the result")
	}
	// one Ctrl+Z puts the mess back
	a.act("undo")
	if places, _ := db.Places("P"); places["B"] != [2]float32{10, 10} {
		t.Errorf("after undo: %v", places)
	}
	// inside a page, only its screens move, from where its frames start
	a.act("page:G1")
	a.act("tidy")
	places, _ = db.Places("P")
	if places["A"] != [2]float32{10, 10} || places["B"][0] <= places["A"][0] || places["C"] != [2]float32{10, 10} {
		t.Errorf("tidy up of G1: %v", places)
	}
}

func TestAppContextMenu(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`, Group: "G"},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("sel:screen:A")
	a.act("menu:screen:A")
	ui := a.projectScreen()
	for _, want := range []string{"Popover open=true", "ContextMenu {", `MenuItem text="New group"`, `MenuItem text="Remove from group"`, `MenuItem text="Delete"`} {
		if !strings.Contains(ui, want) {
			t.Errorf("open menu has no %s:\n%s", want, ui)
		}
	}
	if strings.Contains(ui, "MenuAction") {
		t.Error("the menu still opens as rows under the row")
	}
	// the first click on Delete asks again, the menu stays
	a.act("del:screen:A")
	if a.menu != "screen:A" || !strings.Contains(a.projectScreen(), `MenuItem text="Click again to delete"`) {
		t.Errorf("after one click on Delete: menu %q", a.menu)
	}
	a.act("menu-close")
	if a.menu != "" || strings.Contains(a.projectScreen(), "Popover open=true") {
		t.Error("menu-close left the menu open")
	}
	// a right click on another row opens its menu and leaves the selection be;
	// B's folder, Ungrouped, starts closed
	a.act("folder:screen" + groupSep)
	a.act("ctx:screen:B")
	if a.selName != "A" || a.menu != "screen:B" {
		t.Errorf("right click on B: selected %s, menu %q", a.selName, a.menu)
	}
	ui = a.projectScreen()
	if !strings.Contains(ui, `Row name="B" icon="screen.svg" iconColor="#5ea8ff" dot="#00000000" bg="#26262b"`) || !strings.Contains(ui, `MenuItem text="Move to G"`) {
		t.Errorf("B's menu, B not selected:\n%s", ui)
	}
	// Esc closes it
	var router input.Router
	frame := func() {
		ops := new(op.Ops)
		a.uiSess.Layout(layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(1200, 800))}, a.view)
		router.Frame(ops)
	}
	frame()
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	frame()
	if a.menu != "" {
		t.Error("Esc left the menu open")
	}
	check := a.ui.Validate(&dsl.File{Screens: []*dsl.Screen{a.view}})
	for _, p := range check {
		if !strings.Contains(p.Msg, "goto") {
			t.Errorf("app UI problem: %s", p)
		}
	}
}

func TestPopoverOpensBesideItsAnchor(t *testing.T) {
	a := newStudio(single(NewRegistry()), testDB(t), func() {})
	f, err := dsl.Parse(`screen "S" { Inset left=10 top=50 {
		Popover open=true dx=200 menu="ctx:screen:Z" {
			Sized width=100 height=20 { Spacer }
			Box goto="item" { Sized width=80 height=20 { Spacer } }
		}
	} }
	screen "Closed" { Inset left=10 top=50 {
		Popover dx=200 menu="ctx:screen:Z" { Sized width=100 height=20 { Spacer } }
	} }`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(a.ui)
	var got string
	s.Goto = func(target string) { got = target }
	sc := f.Screens[0]
	var router input.Router
	frame := func() {
		ops := new(op.Ops)
		s.Layout(layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(600, 400))}, sc)
		router.Frame(ops)
	}
	click := func(at f32.Point, b pointer.Buttons) {
		router.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: b, Position: at},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at},
		)
		frame()
		frame()
	}
	frame()
	// the menu sits dx beside the anchor, level with it
	click(f32.Pt(250, 60), pointer.ButtonPrimary)
	if got != "item" {
		t.Errorf("click on the menu's item: goto %q", got)
	}
	a.menu = "screen:Z"
	click(f32.Pt(500, 350), pointer.ButtonPrimary)
	if a.menu != "" {
		t.Error("a click outside left the menu open")
	}
	sc = f.Screens[1]
	frame()
	click(f32.Pt(30, 60), pointer.ButtonSecondary)
	if a.menu != "screen:Z" {
		t.Errorf("right click on the anchor: menu %q", a.menu)
	}
}

func TestRightClickMovesTheContextMenu(t *testing.T) {
	a := newStudio(single(NewRegistry()), testDB(t), func() {})
	f, err := dsl.Parse(`screen "S" { Inset left=10 top=50 { Flex axis=vertical {
		Popover open=true dx=200 menu="ctx:screen:A" {
			Box goto="sel:screen:A" { Sized width=100 height=20 { Spacer } }
			Box { Sized width=80 height=20 { Spacer } }
		}
		Popover dx=200 menu="ctx:screen:B" {
			Box goto="sel:screen:B" { Sized width=100 height=20 { Spacer } }
		}
	} } }`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(a.ui)
	var got []string
	s.Goto = func(target string) { got = append(got, target) }
	var router input.Router
	frame := func() {
		ops := new(op.Ops)
		s.Layout(layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(600, 400))}, f.Screens[0])
		router.Frame(ops)
	}
	click := func(at f32.Point, b pointer.Buttons) {
		router.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: b, Position: at},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at},
		)
		frame()
		frame()
	}
	frame()
	// a right click on a row, its own click (goto) there, opens its menu
	a.menu = ""
	click(f32.Pt(30, 60), pointer.ButtonSecondary)
	if a.menu != "screen:A" || len(got) != 0 {
		t.Errorf("right click on A: menu %q, gotos %v", a.menu, got)
	}
	// with A's menu open, a right click on B opens B's
	click(f32.Pt(30, 80), pointer.ButtonSecondary)
	if a.menu != "screen:B" {
		t.Errorf("right click on B with A's menu open: menu %q", a.menu)
	}
	// with A's menu open, a click on B closes it and selects B
	a.menu = "screen:A"
	click(f32.Pt(30, 80), pointer.ButtonPrimary)
	if a.menu != "" || !slices.Contains(got, "sel:screen:B") {
		t.Errorf("click on B with A's menu open: menu %q, gotos %v", a.menu, got)
	}
}

func TestRightClickDoesNotMoveTheBoard(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`, Group: "G1"},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`, Group: "G2"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("page:G1")
	a.board.focus, a.board.fit = "", false
	a.act("ctx:screen:B")
	if a.board.focus != "" || a.board.fit || a.page != "G1" {
		t.Errorf("right click on B: focus %q, fit %v, page %q; the board must stay put", a.board.focus, a.board.fit, a.page)
	}
	if a.selName != "A" || a.menu != "screen:B" {
		t.Errorf("right click on B: selected %s, menu %q; the selection stays on A", a.selName, a.menu)
	}
}

func TestAppRename(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.FragmentDecl, Name: "Back", Text: `fragment Back to="A" { Box goto=$to }`},
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Text text="A" }`, Group: "G"},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Back }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry()
	r.Register("Text", Component{Props: []Prop{{Name: "text", Type: String}}, Layout: func(c *Ctx) layout.Dimensions { return layout.Dimensions{} }})
	a := newStudio(single(r), db, func() {})
	a.act("open:P")
	a.act("sel:screen:A")
	a.act("menu:screen:A")
	if !strings.Contains(a.projectScreen(), `MenuItem text="Rename" icon="edit.svg" open="rename:screen:A"`) {
		t.Error("the menu offers no Rename")
	}
	a.act("rename:screen:A")
	if ui := a.projectScreen(); !strings.Contains(ui, `RenameRow name="A"`) || a.menu != "" {
		t.Errorf("renaming A, menu %q:\n%s", a.menu, ui)
	}
	a.act("rename-to:screen:A" + groupSep + "Start")
	d, _ := db.Decls("P")
	if d[0].Text != `fragment Back to="Start" { Box goto=$to }` || d[1].Name != "Start" || d[1].Text != `screen "Start" { Text text="A" }` || d[1].Group != "G" {
		t.Errorf("after rename: %v, status %q", d, a.status)
	}
	if a.selName != "Start" || a.renaming != "" {
		t.Errorf("selected %q, renaming %q", a.selName, a.renaming)
	}
	// a name the DSL cannot take leaves everything as it was
	a.act("rename:fragment:Back")
	a.act("rename-to:fragment:Back" + groupSep + "go back")
	if d2, _ := db.Decls("P"); d2[0].Name != "Back" || a.status == "" {
		t.Errorf("bad fragment name: %v, status %q", d2[0], a.status)
	}
	// a double click on a row's name renames it, a single click selects
	a.act("sel:screen:B")
	if a.renaming != "" {
		t.Error("a single click renames")
	}
	a.act("sel:screen:B")
	if a.renaming != "screen:B" {
		t.Error("a double click does not rename")
	}
	a.act("rename-cancel")
	if a.renaming != "" {
		t.Error("cancel left the field open")
	}
	// one Ctrl+Z takes the rename back
	a.act("undo")
	if d, _ := db.Decls("P"); d[1].Name != "A" || d[0].Text != `fragment Back to="A" { Box goto=$to }` {
		t.Errorf("after undo: %v", d)
	}
}

func TestRenameFieldTakesTheNewNameOnEnter(t *testing.T) {
	a := newStudio(single(NewRegistry()), testDB(t), func() {})
	root, err := dsl.Parse(appLibrary + "\n" + `screen "S" { RenameRow name="Login" key="screen:Login" submit="rename-to:screen:Login/" }`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(a.ui)
	s.SetAssets(appIcons())
	var got []string
	s.Goto = func(action string) { got = append(got, action) }
	var router input.Router
	frame := func() {
		ops := new(op.Ops)
		s.Layout(layout.Context{Ops: ops, Source: router.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(300, 60))}, root.Screens[len(root.Screens)-1])
		router.Frame(ops)
	}
	frame()
	frame()
	// the name starts selected; the window sends what is typed over the selection
	router.Queue(key.EditEvent{Range: key.Range{Start: 0, End: len("Login")}, Text: "Sign in"})
	frame()
	router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	frame()
	if !slices.Equal(got, []string{"rename-to:screen:Login/Sign in"}) {
		t.Errorf("Enter: actions %v", got)
	}
	got = nil
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	frame()
	if !slices.Equal(got, []string{"rename-cancel"}) {
		t.Errorf("Esc: actions %v", got)
	}
}

func TestAppRenameProject(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateProject("Taken", ""); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("title")
	if a.renaming != "" {
		t.Error("a single click on the title renames")
	}
	a.act("title")
	if ui := a.projectScreen(); a.renaming != "project:P" || !strings.Contains(ui, `RenameTitle name="P" key="project:P"`) {
		t.Errorf("double click on the title: renaming %q\n%s", a.renaming, ui)
	}
	a.act("rename-to:project:P" + groupSep + "Taken")
	if a.project != "P" || a.status == "" {
		t.Errorf("onto a taken name: project %q, status %q", a.project, a.status)
	}
	a.act("rename-to:project:P" + groupSep + "Shop")
	ps, _ := db.Projects()
	var names []string
	for _, p := range ps {
		names = append(names, p.Name)
	}
	if a.project != "Shop" || !slices.Contains(names, "Shop") || slices.Contains(names, "P") {
		t.Errorf("after rename: open %q, projects %v, status %q", a.project, names, a.status)
	}
}
