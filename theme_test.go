package gockup

import (
	"regexp"
	"strings"
	"testing"

	"github.com/lichdotdev/gockup/dsl"
)

func TestThemeFollowsTheSystemTillPicked(t *testing.T) {
	t.Cleanup(func() { applyTheme(false) })
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`}}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(NewRegistry(), db, func() {})
	a.loadTheme(false)
	if a.light {
		t.Fatal("light on a dark system with nothing picked")
	}
	a.act("theme")
	if picked, _ := db.Setting(themeSetting); !a.light || picked != "light" {
		t.Errorf("after the toggle: light %v, kept %q", a.light, picked)
	}
	if a.loadTheme(false); !a.light {
		t.Error("the pick is forgotten at the next start")
	}
	a.act("open:P")
	if src := a.projectScreen(); !strings.Contains(src, `ThemeToggle icon="moon.svg"`) {
		t.Error("the light theme offers no way back to the dark")
	}
	a.act("theme")
	if picked, _ := db.Setting(themeSetting); a.light || picked != "" {
		t.Errorf("back to the system's dark: light %v, kept %q, want it forgotten", a.light, picked)
	}
}

// Every color the app's UI is written with has its light one: a color left
// out would stay dark on the light theme.
func TestEveryAppColorHasALightOne(t *testing.T) {
	for _, c := range regexp.MustCompile(`#[0-9a-fA-F]{6}`).FindAllString(appLibrary, -1) {
		if _, ok := lightColors[strings.ToLower(c)]; !ok && c != "#000000" && c != "#ffffff" {
			t.Errorf("app.gockup's %s has no light color", c)
		}
	}
}

func TestTheDarkThemeComesBackAsItWas(t *testing.T) {
	before := textColor
	applyTheme(true)
	if textColor == before || frameEdge.A == 0 {
		t.Errorf("light: text %v, frame edge %v", textColor, frameEdge)
	}
	applyTheme(false)
	if textColor != before || frameEdge.A != 0 {
		t.Errorf("dark again: text %v, frame edge %v", textColor, frameEdge)
	}
}
