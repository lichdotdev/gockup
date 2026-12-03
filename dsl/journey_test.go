package dsl

import (
	"strings"
	"testing"
)

func TestJourney(t *testing.T) {
	f, err := Parse(`screen "A" { Box }
// the main one
journey "Sign up" from="A" to="B"
journey "Look around" from="A" via="C"`)
	if err != nil {
		t.Fatal(err)
	}
	j := f.Journey("Sign up")
	if j == nil || j.From != "A" || j.To != "B" || !strings.HasPrefix(j.Source, "// the main one\njourney") {
		t.Errorf("Sign up = %+v", j)
	}
	if j := f.Journey("Look around"); j == nil || j.To != "" || j.Via != "C" {
		t.Errorf("Look around = %+v", j)
	}
	for src, want := range map[string]string{
		`journey "X"`:                 "needs a name and the screen it starts from",
		`journey "X" from=A`:          "from must be a screen's name",
		`journey "X" from="A" by="B"`: `unknown journey property "by"`,
		`journey "X" from="A"` + "\n" + `journey "X" from="B"`: `duplicate journey "X"`,
	} {
		if _, err := Parse(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", src, err, want)
		}
	}
}

func TestRenameReachesJourneys(t *testing.T) {
	decls := []Decl{
		{Kind: ScreenDecl, Name: "A", Text: `screen "A" { Box goto=back }`},
		{Kind: JourneyDecl, Name: "A", Text: `journey "A" from="A" via="A" to="A"`},
	}
	got, err := RenameScreen(decls, "A", "Login")
	if err != nil {
		t.Fatal(err)
	}
	if want := `journey "A" from="Login" via="Login" to="Login"`; got[1].Text != want || got[1].Name != "A" {
		t.Errorf("after the screen's rename: %+v, want %s", got[1], want)
	}
	got, err = RenameJourney(decls, "A", "Sign up")
	if err != nil {
		t.Fatal(err)
	}
	if want := `journey "Sign up" from="A" via="A" to="A"`; got[1].Text != want || got[1].Name != "Sign up" || got[0].Text != decls[0].Text {
		t.Errorf("after its own rename: %+v", got)
	}
}
