package gockup

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"

	"github.com/lichdotdev/gockup/dsl"
)

func withComponent(name string) func(*Registry) {
	return func(r *Registry) {
		r.Register(name, Component{Layout: func(*Ctx) layout.Dimensions { return layout.Dimensions{} }})
	}
}

func TestProjectsDrawWithTheirDesignSystem(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	sys := newSystems([]System{{"a", withComponent("OnlyA")}, {"b", withComponent("OnlyB")}}, nil)
	var out bytes.Buffer
	reqs := []string{
		call("create_project", map[string]any{"project": "PA", "design_system": "a"}),
		call("create_project", map[string]any{"project": "PB", "design_system": "b"}),
		call("create_project", map[string]any{"project": "PX", "design_system": "x"}),
		call("write_item", map[string]any{"project": "PA", "source": `screen "S" { OnlyA }`}),
		call("write_item", map[string]any{"project": "PB", "source": `screen "S" { OnlyA }`}),
		call("write_item", map[string]any{"project": "PB", "source": `screen "S" { OnlyB }`}),
		call("list_projects", nil),
		call("list_components", map[string]any{"project": "PB"}),
		call("list_design_systems", nil),
	}
	if err := sys.serveMCP(testDB(t), strings.NewReader(strings.Join(reqs, "\n")), &out); err != nil {
		t.Fatal(err)
	}
	var resps []map[string]any
	for dec := json.NewDecoder(&out); dec.More(); {
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			t.Fatal(err)
		}
		resps = append(resps, m)
	}
	want := []struct {
		text  string
		isErr bool
	}{
		{"drawn with a", false},
		{"drawn with b", false},
		{`no design system "x"`, true},
		{"wrote", false},
		{`unknown component "OnlyA"`, true},
		{"wrote", false},
		{"PA (a; 1 screens", false},
		{"OnlyB", false},
		{"- a: ready; 1 components, 1 projects; built in, the default\n- b: ready; 1 components, 1 projects", false},
	}
	for i, w := range want {
		txt, isErr := toolText(t, resps[i])
		if isErr != w.isErr || !strings.Contains(txt, w.text) {
			t.Errorf("call %d = %q (error %v), want %q (error %v)", i, txt, isErr, w.text, w.isErr)
		}
	}
	if txt, _ := toolText(t, resps[7]); strings.Contains(txt, "OnlyA") {
		t.Error("list_components of a project on b lists a's components")
	}
}

func TestImportPicksTheDesignSystemThatDrawsTheFile(t *testing.T) {
	sys := newSystems([]System{{"a", withComponent("OnlyA")}, {"b", withComponent("OnlyB")}}, nil)
	db := testDB(t)
	path := filepath.Join(t.TempDir(), "p.gockup")
	if err := os.WriteFile(path, []byte(`screen "S" { OnlyB }`), 0o644); err != nil {
		t.Fatal(err)
	}
	ds, _, _, err := sys.importProject(db, path, "P", "", db.ReplaceUnchanged)
	if err != nil || ds != "b" {
		t.Fatalf("import = %q, %v; want b", ds, err)
	}
	if got, _ := db.DesignSystem("P"); got != "b" {
		t.Errorf("recorded %q, want b", got)
	}
	if _, _, _, err := sys.importProject(db, path, "Q", "a", db.ReplaceUnchanged); err == nil {
		t.Error("import with a, which lacks OnlyB, succeeded")
	}
}

func TestCutFlag(t *testing.T) {
	for _, c := range []struct {
		args       []string
		rest, flag string
	}{
		{[]string{"x.gockup", "-ds", "lich", "-o", "d"}, "x.gockup -o d", "lich"},
		{[]string{"-ds=lich", "x.gockup"}, "x.gockup", "lich"},
		{[]string{"x.gockup"}, "x.gockup", ""},
		{[]string{"x.gockup", "-ds"}, "x.gockup -ds", ""},
	} {
		rest, flag := cutFlag(c.args, "-ds")
		if strings.Join(rest, " ") != c.rest || flag != c.flag {
			t.Errorf("cutFlag(%q) = %q, %q; want %q, %q", c.args, rest, flag, c.rest, c.flag)
		}
	}
}

func TestWindowDrawsTheOpenProjectWithItsDesignSystem(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	db := testDB(t)
	for _, p := range []struct{ name, ds, comp string }{{"PA", "a", "OnlyA"}, {"PB", "b", "OnlyB"}, {"PX", "x", "OnlyA"}} {
		if err := db.CreateProject(p.name, p.ds); err != nil {
			t.Fatal(err)
		}
		if err := db.Put(p.name, "", dsl.Decl{Kind: dsl.ScreenDecl, Name: "S", Text: `screen "S" { ` + p.comp + ` }`}); err != nil {
			t.Fatal(err)
		}
	}
	a := newStudio(newSystems([]System{{"a", withComponent("OnlyA")}, {"b", withComponent("OnlyB")}}, nil), db, func() {})
	a.act("open:PB")
	if a.loadErr != nil || len(Errors(a.probs)) > 0 || a.reg != a.sys.regs["b"] {
		t.Errorf("PB: load %v, problems %v; want it drawn with b", a.loadErr, a.probs)
	}
	a.act("open:PA")
	if a.loadErr != nil || a.reg != a.sys.regs["a"] {
		t.Errorf("PA: load %v; want it drawn with a", a.loadErr)
	}
	a.act("open:PX")
	if a.loadErr == nil || !strings.Contains(a.loadErr.Error(), `no design system "x"`) {
		t.Errorf("PX: load %v, want the missing design system told", a.loadErr)
	}
}

func TestTheMaterialBinarysDatabaseIsAdopted(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := filepath.Dir(defaultDB())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal"} {
		if err := os.WriteFile(filepath.Join(dir, "gockup-material.db"+suffix), []byte("x"+suffix), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := adoptLegacyDB(defaultDB()); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(defaultDB() + "-wal"); err != nil || string(data) != "x-wal" {
		t.Errorf("gockup.db-wal = %q, %v; want the material binary's", data, err)
	}
	if isFile(filepath.Join(dir, "gockup-material.db")) {
		t.Error("the material binary's database is still there")
	}
	if err := os.WriteFile(filepath.Join(dir, "gockup-material.db"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := adoptLegacyDB(defaultDB()); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(defaultDB()); string(data) != "x" {
		t.Error("an existing gockup.db was replaced")
	}
}

func TestNewProjectAsksWhichDesignSystemDrawsIt(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := writeInstalled([]installed{{Name: "b", Source: "/src/b"}}); err != nil {
		t.Fatal(err)
	}
	s := newHomeStudio(t, newSystems([]System{{"a", withComponent("OnlyA")}, {"b", withComponent("OnlyB")}}, nil))
	a := s.a
	if home := a.homeScreen(); !strings.Contains(home, `goto="ask-project"`) {
		t.Errorf("New project does not open the dialog:\n%s", home)
	}
	a.act("ask-project")
	s.frame()
	s.frame()
	if a.newSystem != "b" {
		t.Errorf("picked %q at first, want the user's own over the built-in", a.newSystem)
	}
	s.send(key.EditEvent{Text: "Checkout"})
	a.act("pick-system:a")
	s.frame()
	a.act("pick-system:b")
	s.frame()
	a.act("new-project")
	if ds, err := a.db.DesignSystem("Checkout"); err != nil || ds != "b" || a.project != "Checkout" || a.dialog != "" {
		t.Errorf("created on %q (%v), open %q, dialog %q; want Checkout on b, open, dialog closed", ds, err, a.project, a.dialog)
	}
	a.act("home")
	if home := a.homeScreen(); !strings.Contains(home, `detail="0 screens · 0 components · b"`) {
		t.Errorf("the card does not tell its design system:\n%s", home)
	}

	a.act("ask-project")
	s.frame()
	s.frame()
	s.send(key.EditEvent{Text: "Checkout"}, key.Event{Name: key.NameReturn, State: key.Press})
	var b strings.Builder
	a.newProjectDialog(&b)
	if a.dialog != "new-project" || !strings.Contains(b.String(), "already exists") {
		t.Errorf("a taken name: dialog %q, want it open and telling why:\n%s", a.dialog, b.String())
	}
	s.frame()
	s.send(key.Event{Name: key.NameEscape, State: key.Press})
	if a.dialog != "" {
		t.Error("Esc in the name leaves the dialog open")
	}

	one := newHomeStudio(t, single(NewRegistry()))
	one.a.act("ask-project")
	one.frame()
	one.frame()
	one.send(key.Event{Name: key.NameReturn, State: key.Press})
	if one.a.project != "Untitled" {
		t.Errorf("Enter with no name opened %q, want Untitled", one.a.project)
	}
}

func newHomeStudio(t *testing.T, sys *systems) *noteStudio {
	return &noteStudio{t: t, a: newStudio(sys, testDB(t), func() {})}
}

func TestDesignSystemsPage(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := writeInstalled([]installed{{Name: "b", Source: "/src/b"}, {Name: "c", Source: "/src/c"}}); err != nil {
		t.Fatal(err)
	}
	sys := newSystems([]System{{"a", withComponent("OnlyA")}, {"b", withComponent("OnlyB")}}, nil)
	sys.added = map[string]string{"b": "/src/b", "c": "/src/c"}
	sys.broken["c"] = "button.go:14: undefined: ds.Button"
	s := newHomeStudio(t, sys)
	a := s.a
	if err := a.db.CreateProject("P", ""); err != nil {
		t.Fatal(err)
	}
	a.act("home-tab:systems")
	s.frame()
	page := a.systemsScreen()
	for _, want := range []string{
		`name="a" detail="1 component · 1 project"`, `tag="Built in"`,
		`name="b" detail="1 component · 0 projects" source="/src/b" state="Ready"`, `rebuild="rebuild-system:b"`,
		`name="c" detail="0 projects" source="/src/c" state="Did not build"`, `SystemProblem text="button.go:14: undefined: ds.Button"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s:\n%s", want, page)
		}
	}
	if strings.Contains(page, `"del-system:a"`) || strings.Contains(page, `"rebuild-system:a"`) {
		t.Error("the built-in design system can be removed or rebuilt")
	}

	a.act("copy:" + askForDesignSystem)
	s.frame()
	if _, text, ok := s.router.WriteClipboard(); !ok || string(text) != askForDesignSystem {
		t.Errorf("clipboard = %q, %v", text, ok)
	}

	a.act("del-system:b")
	if list, _ := readInstalled(); len(list) != 2 {
		t.Fatal("the first click removed it")
	}
	a.act("del-system:b")
	if list, _ := readInstalled(); len(list) != 1 || list[0].Name != "c" {
		t.Errorf("installed after removing b = %+v", list)
	}
	if page := a.systemsScreen(); !strings.Contains(page, `source="/src/b" state="Removing…"`) || strings.Contains(page, `"del-system:b"`) {
		t.Errorf("b until the restart:\n%s", page)
	}
}

// Rebuild builds again what is current too: an @latest adapter has no source
// here whose change would call for it.
func TestRebuildMakesTheBuildOutOfDate(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	list := []installed{{Name: "b", Source: "example.com/b"}}
	if err := writeInstalled(list); err != nil {
		t.Fatal(err)
	}
	b, err := newDSBuild(list)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(b.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for p, text := range map[string]string{b.bin(): "", filepath.Join(b.dir, "fingerprint"): b.fingerprint()} {
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, _ := installListPath()
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	w := &sourceWatch{extra: []string{p}, since: time.Now().Add(-time.Minute)}
	if !b.current() || w.changed() {
		t.Fatal("out of date before the rebuild was asked for")
	}
	if err := rebuildInstalled(); err != nil {
		t.Fatal(err)
	}
	if b.current() || !w.changed() {
		t.Errorf("after Rebuild: current %v, the watch sees it %v", b.current(), w.changed())
	}
}

// TestMCPRendersWaitForTheWindowsLayout: the window and an MCP render share
// the design system's text shaper, which is not safe for two layouts at once
// (a harfbuzz panic took the window down); a render lays out on the window's turn.
func TestMCPRendersWaitForTheWindowsLayout(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{{Kind: dsl.ScreenDecl, Name: "S", Text: `screen "S" width=20 height=20 { Spacer }`}}, nil); err != nil {
		t.Fatal(err)
	}
	sys := single(NewRegistry())
	var window sync.Mutex
	sys.layoutMu = &window
	s := &mcpServer{sys: sys, db: db}
	window.Lock()
	done := make(chan error)
	go func() { _, err := s.renderScreen("P", "S", 1, nil, []time.Duration{settleTime}); done <- err }()
	select {
	case <-done:
		t.Fatal("the render laid out while the window was laying out")
	case <-time.After(300 * time.Millisecond):
	}
	window.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestCreateProjectNamesItsDesignSystemWhenThereIsAChoice(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	sys := newSystems([]System{{"a", withComponent("OnlyA")}, {"b", withComponent("OnlyB")}}, nil)
	s := &mcpServer{sys: sys, db: testDB(t)}
	if _, err := s.call("create_project", json.RawMessage(`{"project":"P"}`)); err == nil || !strings.Contains(err.Error(), "a, b") {
		t.Errorf("create_project without design_system = %v, want the choice listed", err)
	}
	one := &mcpServer{sys: single(NewRegistry()), db: testDB(t)}
	if _, err := one.call("create_project", json.RawMessage(`{"project":"P"}`)); err != nil {
		t.Errorf("with one design system there is nothing to name: %v", err)
	}
}

func TestDesignSystemStates(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := writeInstalled([]installed{{Name: "b", Source: "/src/b"}, {Name: "c", Source: "/src/c"}}); err != nil {
		t.Fatal(err)
	}
	sys := newSystems([]System{{"a", withComponent("OnlyA")}, {"b", withComponent("OnlyB")}}, nil)
	sys.broken["c"] = "go build failed:\n# example.com/c\nbutton.go:14: undefined: ds.Button\nmore.go:2: x"
	got := sys.states()
	want := []dsState{
		{Name: "a", Components: 1, BuiltIn: true, State: "ready"},
		{Name: "b", Source: "/src/b", Components: 1, State: "ready"},
		{Name: "c", Source: "/src/c", State: "did not build", Problem: "button.go:14: undefined: ds.Button"},
	}
	if len(got) != len(want) {
		t.Fatalf("states = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("state %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestTheLastGoodBuildOnThePage(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	list := []installed{{Name: "b", Source: "/src/b"}, {Name: "c", Source: "/src/c"}}
	if err := writeInstalled(list); err != nil {
		t.Fatal(err)
	}
	sys := newSystems([]System{{"a", withComponent("OnlyA")}, {"b", withComponent("OnlyB")}}, nil)
	if !sys.didNotBuild(list, errors.New("go build failed:\nb.go:1: x")) {
		t.Error("b is in this build, and not told as from the last good one")
	}
	a := newStudio(sys, testDB(t), func() {})
	page := a.systemsScreen()
	for _, want := range []string{
		`source="Compiled into this gockup" state="Ready" `,
		`source="/src/b" state="Ready, last good build" stateColor="#ffcf4a"`, `SystemProblem text="b.go:1: x" color="#ffcf4a"`,
		`source="/src/c" state="Did not build"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s:\n%s", want, page)
		}
	}
	if d := sys.drawable(); len(d) != 2 || d[0].Name != "b" {
		t.Errorf("a new project can be drawn with %+v, want b and a", d)
	}
}

func TestRemoveDesignSystem(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := writeInstalled([]installed{{Name: "b", Source: "/src/b"}}); err != nil {
		t.Fatal(err)
	}
	if err := uninstall("material"); err == nil {
		t.Error("removed the built-in design system")
	}
	if err := uninstall("x"); err == nil {
		t.Error("removed a design system that is not installed")
	}
	if err := uninstall("b"); err != nil {
		t.Fatal(err)
	}
	if list, _ := readInstalled(); len(list) != 0 {
		t.Errorf("installed after removing b = %+v", list)
	}
}
