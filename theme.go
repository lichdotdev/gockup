package gockup

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/lichdotdev/gockup/dsl"
)

// lightColors is the light theme: each color of the dark UI, as app.gockup
// and the Go code write it, and the one that takes its role in the light.
// An alpha written after a color (#9b8cff26) stays.
var lightColors = map[string]string{
	"#00000066": "#18181b26", // the dialogs' veil
	"#0f0f12":   "#f4f4f6",   // board ground
	"#0b0b0d":   "#f7f7f9",   // projects page ground
	"#141416":   "#ffffff",   // floating surface: cards, pills, panels
	"#1c1c20":   "#ffffff",   // toast, menus and notes
	"#26262b":   "#e4e4e9",   // borders and rules
	"#2e2e35":   "#dcdce3",   // toast and menu borders
	"#36363e":   "#d4d4dc",   // board dots
	"#ececf0":   "#18181b",   // text
	"#c9c9d1":   "#3f3f46",
	"#a8a8b2":   "#52525b", // secondary text
	"#8a8a93":   "#71717a",
	"#6e6e78":   "#8a8a93", // muted text
	"#5c5c66":   "#a1a1aa",
	"#9b8cff":   "#7c6cf0", // accent, deeper for contrast on white
	"#5ea8ff":   "#2f80ed", // screens
	"#3ecf8e":   "#16a36a", // valid, changed by the model, images
	"#c8f7e1":   "#7fe0b3", // the light round the frame the model is at work on
	"#f5b14c":   "#d9890d", // warning
	"#ff5c5c":   "#e5484d", // error
	"#ff8a8a":   "#c2343a", // a compiler's error
	"#2a1414":   "#fde8e8", // error notice
	"#2a2410":   "#fdf3dc", // warning notice
	"#f5d77a":   "#8a6100",
	"#4cc9b0":   "#0f9d84",
	"#ff7aa8":   "#d6336c",
}

var lightReplacer = func() *strings.Replacer {
	var pairs []string
	for dark, light := range lightColors {
		pairs = append(pairs, dark, light)
	}
	return strings.NewReplacer(pairs...)
}()

// lightSource is the app's UI source with the light theme's colors.
func lightSource(src string) string { return lightReplacer.Replace(src) }

// themed are the colors the Go code paints, declared dark; darks keeps them.
var (
	themed = []*color.NRGBA{
		&appCanvasBg, &textColor, &tipBg, &tipKey, &dotColor, &dotLit, &frameTitleColor, &accent,
		&changedColor, &highlightColor, &noteBg, &noteBorder, &noteTextColor, &noteMuted, &noteAccent,
		&noteDelete, &todoColor, &doingColor, &decidedColor, &noteSelect, &lapColor, &flowColor,
	}
	darks = func() []color.NRGBA {
		out := make([]color.NRGBA, len(themed))
		for i, c := range themed {
			out[i] = *c
		}
		return out
	}()
)

// frameEdge outlines the frames that have no other outline: none in the dark,
// where white frames stand out; a hairline in the light.
var frameEdge color.NRGBA

// applyTheme sets the Go code's colors for the light theme or the dark one.
func applyTheme(light bool) {
	for i, c := range themed {
		*c = darks[i]
		if light {
			*c = lightOf(darks[i])
		}
	}
	frameEdge = color.NRGBA{}
	if light {
		frameEdge = color.NRGBA{R: 0xe4, G: 0xe4, B: 0xe9, A: 0xff}
	}
}

func lightOf(c color.NRGBA) color.NRGBA {
	l, ok := lightColors[fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)]
	if !ok {
		return c
	}
	out, _ := parseColor(dsl.Value{Kind: dsl.String, Str: l})
	out.A = c.A
	return out
}

// systemLight reports whether the system asks apps for a light look; false
// when it cannot tell, the dark being gockup's own.
func systemLight() bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out := func(name string, args ...string) string {
		b, _ := exec.CommandContext(ctx, name, args...).Output()
		return string(b)
	}
	switch runtime.GOOS {
	case "darwin":
		// AppleInterfaceStyle is set only in the dark
		return !strings.Contains(out("defaults", "read", "-g", "AppleInterfaceStyle"), "Dark")
	case "windows":
		return strings.Contains(out("reg", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "/v", "AppsUseLightTheme"), "0x1")
	}
	// the freedesktop portal answers 1 for dark, 2 for light, 0 for no preference
	portal := out("gdbus", "call", "--session", "--dest", "org.freedesktop.portal.Desktop",
		"--object-path", "/org/freedesktop/portal/desktop", "--method", "org.freedesktop.portal.Settings.ReadOne",
		"org.freedesktop.appearance", "color-scheme")
	switch {
	case strings.Contains(portal, "uint32 2"):
		return true
	case strings.Contains(portal, "uint32 1"):
		return false
	}
	return strings.Contains(out("gsettings", "get", "org.gnome.desktop.interface", "color-scheme"), "light")
}

// themeSetting is the settings key of the theme the user picked: "light" or
// "dark", none while the theme follows the system.
const themeSetting = "theme"

// loadTheme shows the theme the user picked, or the system's.
func (a *studio) loadTheme(systemLight bool) {
	a.systemLight = systemLight
	picked, _ := a.db.Setting(themeSetting)
	a.setTheme(picked == "light" || picked == "" && systemLight)
	a.regen()
}

// pickTheme shows and keeps a theme: "light", "dark", or "system" to follow
// the system's.
func (a *studio) pickTheme(choice string) error {
	if choice == "system" {
		choice = ""
	}
	a.setTheme(choice == "light" || choice == "" && a.systemLight)
	return a.db.SetSetting(themeSetting, choice)
}

func (a *studio) setTheme(light bool) {
	a.light = light
	applyTheme(light)
	// the dots are drawn once into a texture, in the theme's color
	a.board.dotsKey = image.Point{}
}

// The previews show each theme in its own colors whatever theme shows them:
// written in capitals, which the light theme's replacer, working on the
// lowercase colors of the UI, leaves as they are.
const (
	lightPreview = `ground="#F4F4F6" surface="#FFFFFF" line="#E4E4E9" accent="#7C6CF0"`
	darkPreview  = `ground="#0F0F12" surface="#141416" line="#2E2E35" accent="#9B8CFF"`
)

// settingsScreen is the settings page, laid out as a project: its sections
// in the floating sidebar, the open one beside it filling the window.
func (a *studio) settingsScreen() string {
	picked, _ := a.db.Setting(themeSetting)
	if picked == "" {
		picked = "system"
	}
	now := "dark"
	if a.systemLight {
		now = "light"
	}
	var b strings.Builder
	b.WriteString("screen \"settings\" { Overlay align=nw {\nBox color=\"#0b0b0d\" fill=true { Spacer }\n")
	fmt.Fprintf(&b, "Sidebar width=%d {\nSettingsHead\n", a.sideWidth)
	b.WriteString("Row name=\"Appearance\" icon=\"sun.svg\" iconColor=\"#9b8cff\" bg=\"#9b8cff26\" color=\"#ececf0\"\n}\n")
	fmt.Fprintf(&b, "Inset left=%d top=10 right=10 bottom=10 { Surface { Box color=\"#141416\" radius=16 border=1 borderColor=\"#26262b\" fill=true {\n", a.sidebarSpan())
	b.WriteString("Inset top=14 left=24 right=24 bottom=24 { Flex axis=vertical spacing=20 align=stretch {\n")
	b.WriteString("Flex axis=vertical spacing=14 align=stretch {\nText text=\"Appearance\" size=20 bold=true\nHLine\n}\n")
	b.WriteString("Flex axis=vertical spacing=10 {\nFlex axis=vertical spacing=2 {\nText text=\"Theme\" size=15\n")
	fmt.Fprintf(&b, "Text text=%q size=12 color=\"#8a8a93\"\n}\n", "System follows your computer's, "+now+" now.")
	b.WriteString("Box color=\"#0f0f12\" radius=12 border=1 borderColor=\"#26262b\" { Inset all=4 { Flex axis=horizontal spacing=4 {\n")
	segment := func(name, choice, preview string) {
		bg, color := "#00000000", "#8a8a93"
		if picked == choice {
			bg, color = "#26262b", "#ececf0"
		}
		fmt.Fprintf(&b, "ThemeSegment name=%q bg=%q color=%q open=%q { %s }\n", name, bg, color, "theme:"+choice, preview)
	}
	segment("Light", "light", "ThemePreview "+lightPreview)
	segment("Dark", "dark", "ThemePreview "+darkPreview)
	segment("System", "system", "Overlay align=se { Inset right=12 bottom=10 { ThemePreview "+lightPreview+" } ThemePreview "+darkPreview+" }")
	b.WriteString("} } }\n}\n} }\n} } }\n} }\n")
	return b.String()
}
