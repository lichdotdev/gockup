package gockup

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
		call("create_project", map[string]any{"project": "PA"}),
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
		{"a (default)\nb\n", false},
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
	db := testDB(t)
	a := newStudio(newSystems([]System{{"a", withComponent("OnlyA")}, {"b", withComponent("OnlyB")}}, nil), db, func() {})
	if home := a.homeScreen(); !strings.Contains(home, `goto="menu:new-project"`) || !strings.Contains(home, "Popover open=false") {
		t.Errorf("closed: New project should open the menu:\n%s", home)
	}
	a.act("menu:new-project")
	home := a.homeScreen()
	for _, want := range []string{"Popover open=true", "Draw with", `text="a" icon="screen.svg" key="default" open="new-project:a"`, `open="new-project:b"`} {
		if !strings.Contains(home, want) {
			t.Errorf("open menu lacks %s:\n%s", want, home)
		}
	}
	a.act("new-project:b")
	if ds, err := db.DesignSystem("Untitled"); err != nil || ds != "b" || a.project != "Untitled" || a.menu != "" {
		t.Errorf("created on %q (%v), open %q, menu %q; want Untitled on b, open, menu closed", ds, err, a.project, a.menu)
	}
	a.act("home")
	if home := a.homeScreen(); !strings.Contains(home, `detail="0 screens · 0 components · b"`) {
		t.Errorf("the card does not tell its design system:\n%s", home)
	}
	one := newStudio(single(NewRegistry()), testDB(t), func() {})
	if home := one.homeScreen(); !strings.Contains(home, `goto="new-project"`) || strings.Contains(home, " · \"") {
		t.Errorf("one design system: New project should create at once:\n%s", home)
	}
}
