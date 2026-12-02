package gockup

import (
	"regexp"
	"strings"
	"testing"

	"github.com/lichdotdev/gockup/dsl"
)

func TestThemePickedInTheSettings(t *testing.T) {
	t.Cleanup(func() { applyTheme(false) })
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`}}, nil); err != nil {
		t.Fatal(err)
	}
	a := newStudio(single(NewRegistry()), db, func() {})
	a.loadTheme(false)
	a.act("open:P")
	if !strings.Contains(a.projectScreen(), "ProjectSidebar") || !strings.Contains(appLibrary, `open="settings"`) {
		t.Fatal("no way to the settings from a project's sidebar")
	}
	a.act("settings")
	if !a.settings || !strings.Contains(a.settingsScreen(), `ThemeSegment name="System" bg="#26262b"`) {
		t.Fatalf("the settings open on System picked: open %v", a.settings)
	}
	a.act("theme:light")
	if picked, _ := db.Setting(themeSetting); !a.light || picked != "light" {
		t.Errorf("Light picked: light %v, kept %q", a.light, picked)
	}
	if a.loadTheme(false); !a.light {
		t.Error("the pick is forgotten at the next start")
	}
	// the dark preview keeps its colors in the light theme
	if src := lightSource(a.settingsScreen()); !strings.Contains(src, `ground="#0F0F12"`) {
		t.Error("the light theme repaints the dark theme's preview")
	}
	a.act("theme:system")
	if picked, _ := db.Setting(themeSetting); a.light || picked != "" {
		t.Errorf("System on a dark computer: light %v, kept %q", a.light, picked)
	}
	a.act("settings-close")
	if a.settings || a.project != "P" {
		t.Errorf("closing the settings: open %v, project %q", a.settings, a.project)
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
