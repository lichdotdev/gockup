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
	"#0f0f12": "#f4f4f6", // board ground
	"#0b0b0d": "#f7f7f9", // projects page ground
	"#141416": "#ffffff", // floating surface: cards, pills, panels
	"#1c1c20": "#ffffff", // toast, menus and notes
	"#26262b": "#e4e4e9", // borders and rules
	"#2e2e35": "#dcdce3", // toast and menu borders
	"#36363e": "#d4d4dc", // board dots
	"#ececf0": "#18181b", // text
	"#c9c9d1": "#3f3f46",
	"#a8a8b2": "#52525b", // secondary text
	"#8a8a93": "#71717a",
	"#6e6e78": "#8a8a93", // muted text
	"#5c5c66": "#a1a1aa",
	"#9b8cff": "#7c6cf0", // accent, deeper for contrast on white
	"#5ea8ff": "#2f80ed", // screens
	"#3ecf8e": "#16a36a", // valid, changed by the model, images
	"#f5b14c": "#d9890d", // warning
	"#ff5c5c": "#e5484d", // error
	"#2a1414": "#fde8e8", // error notice
	"#2a2410": "#fdf3dc", // warning notice
	"#f5d77a": "#8a6100",
	"#4cc9b0": "#0f9d84",
	"#ff7aa8": "#d6336c",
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
		&noteDelete, &todoColor, &doingColor, &decidedColor, &noteSelect,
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

// pickTheme shows a theme and keeps the pick; picking the system's own lets
// the theme follow the system again.
func (a *studio) pickTheme(light bool) error {
	a.setTheme(light)
	picked := map[bool]string{true: "light", false: "dark"}[light]
	if light == a.systemLight {
		picked = ""
	}
	return a.db.SetSetting(themeSetting, picked)
}

func (a *studio) setTheme(light bool) {
	a.light = light
	applyTheme(light)
	// the dots are drawn once into a texture, in the theme's color
	a.board.dotsKey = image.Point{}
}

// themeToggle writes the button to the other theme: a moon in the light, a
// sun in the dark.
func (a *studio) themeToggle(b *strings.Builder) {
	icon, tip := "sun.svg", "Light theme"
	if a.light {
		icon, tip = "moon.svg", "Dark theme"
	}
	fmt.Fprintf(b, "ThemeToggle icon=%q tip=%q\n", icon, tip)
}
