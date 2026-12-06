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
// An alpha written after a color (#ff5f3d26) stays.
var lightColors = map[string]string{
	"#00000066": "#241a1526", // the dialogs' veil
	"#13100e":   "#f7f1eb",   // board ground
	"#0e0b0a":   "#fbf7f3",   // projects page ground
	"#1a1614":   "#ffffff",   // floating surface: cards, pills, panels
	"#231d1a":   "#ffffff",   // toast, menus and notes
	"#302824":   "#ebe0d7",   // borders and rules
	"#3a302b":   "#e3d6cb",   // toast and menu borders
	"#463a34":   "#dbccbf",   // board dots
	"#fbf3ee":   "#241a15",   // text
	"#dccfc7":   "#4a3a32",
	"#bbaca3":   "#5e4c43", // secondary text
	"#9c8d84":   "#7d6a5f",
	"#80726a":   "#948177", // muted text
	"#6f625b":   "#ab988d",
	"#ff5f3d":   "#d93d1f", // accent, deeper for contrast on white
	"#ffab5e":   "#bd6500", // components
	"#3a2019":   "#ffe4db", // what is selected: fill, fainter fill, text
	"#2a1a15":   "#fff1eb",
	"#ff9a80":   "#c23413",
	"#4db5ff":   "#1583d8", // screens
	"#34e08f":   "#0d9a58", // valid, changed by the model, images
	"#c8f7e1":   "#7fe0b3", // the light round the frame the model is at work on
	"#ffcf4a":   "#9a7400", // warning
	"#ff4d7d":   "#d11f57", // error
	"#ff8fab":   "#b3194a", // a compiler's error
	"#2e131b":   "#fde8ee", // error notice
	"#2a2410":   "#fdf3dc", // warning notice
	"#f5d77a":   "#8a6100",
	"#23d9b7":   "#0a8f7a",
	"#c58bff":   "#8a4fd6",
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
		&flagBg, &flagBorder, &flagLitBg, &layerThumb,
	}
	darks = func() []color.NRGBA {
		out := make([]color.NRGBA, len(themed))
		for i, c := range themed {
			out[i] = *c
		}
		return out
	}()
)

// frameEdge outlines the board's frames that have no other outline and the
// screen presented or tried: none in the dark, where white frames stand out; a
// hairline in the light.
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
		frameEdge = color.NRGBA{R: 0xeb, G: 0xe0, B: 0xd7, A: 0xff}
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
	lightPreview = `ground="#F7F1EB" surface="#FFFFFF" line="#EBE0D7" accent="#D93D1F"`
	darkPreview  = `ground="#13100E" surface="#1A1614" line="#3A302B" accent="#FF5F3D"`
)

// mcpSettings is the settings section of the agents; the theme's is "".
const mcpSettings = "mcp"

// settingsScreen is the settings page, laid out as a project: its sections
// in the floating sidebar, the open one beside it filling the window.
func (a *studio) settingsScreen() string {
	var b strings.Builder
	b.WriteString("screen \"settings\" { Overlay align=nw {\nBox color=\"#0e0b0a\" fill=true { Spacer }\n")
	fmt.Fprintf(&b, "Sidebar width=%d {\nSettingsHead\n", a.sideWidth)
	title := "Appearance"
	row := func(name, icon, section string) {
		iconColor, bg, color, dot := "#9c8d84", "#00000000", "#bbaca3", "#00000000"
		if section == updateSettings && a.updateOut() {
			dot = "#ff5f3d"
		}
		if a.section == section {
			title, iconColor, bg, color = name, "#ff5f3d", pickedFill, pickedText
		}
		fmt.Fprintf(&b, "Row name=%q icon=%q iconColor=%q bg=%q color=%q dot=%q open=%q\n", name, icon, iconColor, bg, color, dot, "settings-section:"+section)
	}
	row("Appearance", "sun.svg", "")
	row("MCP", "code.svg", mcpSettings)
	row("Updates", "restart.svg", updateSettings)
	row("Changelog", "note.svg", changelogSettings)
	b.WriteString("}\n")
	fmt.Fprintf(&b, "Inset left=%d top=10 right=10 bottom=10 { Surface { Box color=\"#1a1614\" radius=16 border=1 borderColor=\"#302824\" fill=true {\n", a.sidebarSpan())
	b.WriteString("Inset top=14 left=24 right=24 bottom=24 { Flex axis=vertical spacing=20 align=stretch {\n")
	fmt.Fprintf(&b, "Flex axis=vertical spacing=14 align=stretch {\nText text=%q size=20 bold=true\nHLine\n}\n", title)
	switch a.section {
	case mcpSettings:
		b.WriteString("Scroll axis=vertical spacing=20 weight=1 {\n")
		a.mcpSection(&b)
		b.WriteString("}\n")
	case updateSettings:
		b.WriteString("Scroll axis=vertical spacing=20 weight=1 {\n")
		a.updateSection(&b)
		b.WriteString("}\n")
	case changelogSettings:
		b.WriteString("Scroll axis=vertical spacing=24 weight=1 {\n")
		a.changelogSection(&b)
		b.WriteString("}\n")
	default:
		a.appearanceSection(&b)
	}
	b.WriteString("} } } } }\n} }\n")
	return b.String()
}

func (a *studio) appearanceSection(b *strings.Builder) {
	picked, _ := a.db.Setting(themeSetting)
	if picked == "" {
		picked = "system"
	}
	now := "dark"
	if a.systemLight {
		now = "light"
	}
	b.WriteString("Flex axis=vertical spacing=10 {\n")
	fmt.Fprintf(b, "SettingsTitle title=\"Theme\" text=%q\n", "System follows your computer's, "+now+" now.")
	b.WriteString("Box color=\"#13100e\" radius=12 border=1 borderColor=\"#302824\" { Inset all=4 { Flex axis=horizontal spacing=4 {\n")
	segment := func(name, choice, preview string) {
		bg, color := "#00000000", "#9c8d84"
		if picked == choice {
			bg, color = "#302824", "#fbf3ee"
		}
		fmt.Fprintf(b, "ThemeSegment name=%q bg=%q color=%q open=%q { %s }\n", name, bg, color, "theme:"+choice, preview)
	}
	segment("Light", "light", "ThemePreview "+lightPreview)
	segment("Dark", "dark", "ThemePreview "+darkPreview)
	segment("System", "system", "Overlay align=se { Inset right=12 bottom=10 { ThemePreview "+lightPreview+" } ThemePreview "+darkPreview+" }")
	b.WriteString("} } }\n}\n")
}
