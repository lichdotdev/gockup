package gockup

import (
	"slices"
	"strings"
	"testing"

	"github.com/lichdotdev/gockup/dsl"
)

func TestDeclChanges(t *testing.T) {
	a := dsl.Decl{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`}
	b := dsl.Decl{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`}
	c := dsl.Decl{Kind: dsl.FragmentDecl, Name: "C", Text: `fragment C { Spacer }`}
	a2, c2 := a, c
	a2.Text = `screen "A" { Box }`
	c2.Group = "G"
	var got []string
	for _, ch := range declChanges([]dsl.Decl{a, b, c}, []dsl.Decl{c2, a2, {Kind: dsl.ScreenDecl, Name: "D"}}) {
		got = append(got, ch.verb+" "+ch.decl.Name)
	}
	if want := []string{"edited C", "edited A", "added D", "deleted B"}; !slices.Equal(got, want) {
		t.Errorf("changes = %v, want %v", got, want)
	}
	if cs := declChanges([]dsl.Decl{a, b}, []dsl.Decl{a, b}); len(cs) != 0 {
		t.Errorf("no change: %v", cs)
	}
}

func TestModelChangesShowAToastAndOutlines(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.FragmentDecl, Name: "Gap", Text: `fragment Gap { Spacer }`},
		{Kind: dsl.FragmentDecl, Name: "Wrap", Text: `fragment Wrap { Box { Gap } }`},
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Wrap }`},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`},
		{Kind: dsl.ScreenDecl, Name: "C", Text: `screen "C" { Spacer }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.act("open:P")
	a.act("sel:screen:C")

	// the model edits Gap, which A uses through Wrap
	if err := db.Put("P", "", dsl.Decl{Kind: dsl.FragmentDecl, Name: "Gap", Text: `fragment Gap { Box }`}); err != nil {
		t.Fatal(err)
	}
	a.refreshFromOutside()
	ui := a.projectScreen()
	if !strings.Contains(ui, `ToastPill text="The model edited" name="Gap" more=""`) {
		t.Errorf("no toast for the edit:\n%s", ui)
	}
	if !a.outlined["A"] || a.outlined["B"] || !a.marked[`fragment Gap`] {
		t.Errorf("outlined %v, marked %v", a.outlined, a.marked)
	}

	// a second change joins the toast
	if err := db.Put("P", "", dsl.Decl{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Box }`}); err != nil {
		t.Fatal(err)
	}
	a.refreshFromOutside()
	if ui := a.projectScreen(); !strings.Contains(ui, `name="Gap" more=" and 1 more"`) || !a.outlined["B"] {
		t.Errorf("second change: outlined %v\n%s", a.outlined, ui)
	}
	a.act("tab:asset")
	if !strings.Contains(a.projectScreen(), `Row name="Gap" icon="component.svg" iconColor="#ffab5e" dot="#34e08f"`) {
		t.Errorf("Gap's row has no dot:\n%s", a.projectScreen())
	}
	a.act("sel:screen:B")
	if a.outlined["B"] || a.marked[`screen "B"`] {
		t.Error("selecting B left it marked")
	}

	// the toast's Undo takes the whole batch back, and the toast with it
	a.act("toast-undo")
	d, _ := db.Decls("P")
	if d[0].Text != `fragment Gap { Spacer }` || d[3].Text != `screen "B" { Spacer }` || len(a.toast) != 0 {
		t.Errorf("after the toast's undo: %v, toast %v", d, a.toast)
	}
	check := a.ui.Validate(&dsl.File{Screens: []*dsl.Screen{a.view}})
	for _, p := range check {
		if !strings.Contains(p.Msg, "goto") {
			t.Errorf("app UI problem: %s", p)
		}
	}
}
