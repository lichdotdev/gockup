package gockup

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/store"
)

// askForDesignSystem is what the user tells their model, for it to write the
// adapter and import it.
const askForDesignSystem = "Add my design system at ~/code/my-app/ui to gockup"

// homeHead writes the home's head: its two tabs, the open one bright, over
// what the tab holds.
func (a *studio) homeHead(b *strings.Builder) {
	tab := func(text, open string, on bool) {
		color, line := mutedColor, "#00000000"
		if on {
			color, line = "#fbf3ee", "#ff5f3d"
		}
		fmt.Fprintf(b, "HomeTab text=%q color=%q line=%q open=%q\n", text, color, line, open)
	}
	about := "Mockups drawn with your real design system."
	if a.systemsTab {
		about = "The components your mockups are drawn with. A project picks one when it is created."
	}
	logo := "logo-dark.svg"
	if a.light {
		logo = "logo-light.svg"
	}
	fmt.Fprintf(b, "Flex axis=horizontal align=center {\nInset right=18 { Image src=%q width=52 }\n", logo)
	b.WriteString("Flex axis=vertical spacing=8 weight=1 {\nFlex axis=horizontal spacing=24 {\n")
	tab("Projects", "home-tab:projects", !a.systemsTab)
	tab("Design systems", "home-tab:systems", a.systemsTab)
	fmt.Fprintf(b, "}\nText text=%q color=\"#9c8d84\"\n}\n", about)
	if !a.systemsTab {
		b.WriteString(`Inset right=12 { Text text="Import" size=13 color="#9c8d84" goto="import" }` + "\n")
		b.WriteString(`PillButton text="New project" goto="ask-project"` + "\n")
	}
	b.WriteString("SettingsButton\n}\n")
	a.notices(b)
}

// systemsScreen is the home's Design systems tab: a card each, then how to
// add one.
func (a *studio) systemsScreen() string {
	var b strings.Builder
	b.WriteString(`screen "design systems" { Page {` + "\n")
	a.homeHead(&b)
	ps, err := a.db.Projects()
	if err != nil {
		fmt.Fprintf(&b, "Notice text=%q color=%q textColor=%q\n", err.Error(), "#2e131b", errColor)
	}
	i := 0
	for row := range slices.Chunk(a.sys.states(), homeColumns) {
		b.WriteString("Flex axis=horizontal spacing=16 {\n")
		for _, st := range row {
			a.systemCard(&b, st, a.sys.projectsOn(ps, st.Name), tileColors[i%len(tileColors)])
			i++
		}
		// keeps the cards of a short last row as wide as the others
		b.WriteString(strings.Repeat("Spacer weight=1\n", homeColumns-len(row)) + "}\n")
	}
	copyText := "Copy"
	if a.copied == askForDesignSystem {
		copyText = "Copied"
	}
	fmt.Fprintf(&b, "AddSystemCard ask=%q copyText=%q copy=%q\n} }\n", askForDesignSystem, copyText, "copy:"+askForDesignSystem)
	return b.String()
}

func (a *studio) systemCard(b *strings.Builder, st dsState, projects int, tile string) {
	state, color := "Ready", okColor
	problemColor, problemLine := "#ff8fab", errColor
	switch st.State {
	case dsLastGood:
		state, color, problemColor, problemLine = "Ready, last good build", warnColor, warnColor, warnColor
	case dsBroken:
		state, color, tile = "Did not build", errColor, errColor
	case dsRestarting:
		state, color = "Restarting into it…", warnColor
	case dsRemoving:
		state, color = "Removing…", warnColor
	}
	detail := plural(projects, "project")
	if st.Components > 0 {
		detail = plural(st.Components, "component") + " · " + detail
	}
	fmt.Fprintf(b, "SystemCard weight=1 name=%q detail=%q source=%q state=%q stateColor=%q color=%q tint=%q",
		systemName(st), detail, systemSource(st), state, color, tile, tile+"26")
	if !st.BuiltIn && st.State != dsRemoving {
		del, delText := "del-system:"+st.Name, "Remove"
		if a.confirm == del {
			delText = "Click again to remove"
		}
		fmt.Fprintf(b, " rebuildText=\"Rebuild\" rebuild=%q removeText=%q remove=%q", "rebuild-system:"+st.Name, delText, del)
	}
	if st.BuiltIn {
		b.WriteString(" tag=\"Built in\" tagBg=\"#302824\"")
	}
	b.WriteString(" {\n")
	if st.Problem != "" {
		fmt.Fprintf(b, "SystemProblem text=%q color=%q line=%q\n", st.Problem, problemColor, problemLine)
	}
	b.WriteString("}\n")
}

// systemName names the one design system of a program that embeds gockup,
// which has none.
func systemName(st dsState) string { return cmp.Or(st.Name, "This app's") }

func systemSource(st dsState) string {
	if st.Name == "material" {
		return "Gio's widget/material"
	}
	if st.BuiltIn {
		return "Compiled into this gockup"
	}
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(st.Source, home+string(os.PathSeparator)); ok {
			return "~/" + rest
		}
	}
	return st.Source
}

// projectsOn counts the projects of ps drawn with the design system name.
func (s *systems) projectsOn(ps []store.Project, name string) int {
	n := 0
	for _, p := range ps {
		if cmp.Or(p.DesignSystem, s.names[0]) == name {
			n++
		}
	}
	return n
}

// drawable are the design systems a new project can be drawn with, the
// user's own before the built-in.
func (s *systems) drawable() []dsState {
	ready := slices.DeleteFunc(s.states(), func(st dsState) bool { return st.State != dsReady && st.State != dsLastGood })
	slices.SortStableFunc(ready, func(x, y dsState) int {
		switch {
		case x.BuiltIn == y.BuiltIn:
			return 0
		case y.BuiltIn:
			return -1
		}
		return 1
	})
	return ready
}

// askProject opens the New project dialog.
func (a *studio) askProject() {
	a.dialog, a.menu, a.newName, a.newSystem = "new-project", "", "", a.sys.drawable()[0].Name
	a.dialogOpened++
}

// newProjectDialog writes the New project dialog: its name, the design
// systems, the picked one outlined, and its buttons.
func (a *studio) newProjectDialog(b *strings.Builder) {
	b.WriteString("Flex axis=horizontal justify=center { Inset top=110 { Surface { NewProjectBox {\n")
	for _, st := range a.sys.drawable() {
		bg, border, dot := "#00000000", "#3a302b", "#00000000"
		if st.Name == a.newSystem {
			bg, border, dot = pickedFill, "#ff5f3d", "#ff5f3d"
		}
		detail := systemSource(st) + " · " + plural(st.Components, "component")
		if st.BuiltIn {
			detail = "Built in · " + detail
		}
		fmt.Fprintf(b, "SystemOption name=%q detail=%q bg=%q border=%q dot=%q open=%q\n", systemName(st), detail, bg, border, dot, "pick-system:"+st.Name)
	}
	if a.status != "" {
		fmt.Fprintf(b, "Notice text=%q color=%q textColor=%q\n", a.status, "#2e131b", errColor)
	}
	b.WriteString("} } } }\n")
}

type nameInputState struct {
	ed     widget.Editor
	opened int // the opening it was set up for
}

// layoutNameInput is the New project dialog's name: it takes the focus when
// the dialog opens, Enter creates and Esc closes.
func (a *studio) layoutNameInput(c *Ctx, th *material.Theme) layout.Dimensions {
	gtx, st := c.Gtx, State[nameInputState](c, nil)
	if st.opened != a.dialogOpened {
		st.opened = a.dialogOpened
		st.ed.SingleLine, st.ed.Submit = true, true
		st.ed.SetText(a.newName)
		gtx.Execute(key.FocusCmd{Tag: &st.ed})
	}
	for {
		ev, ok := st.ed.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent:
			a.newName = st.ed.Text()
		case widget.SubmitEvent:
			a.act("new-project")
			return layout.Dimensions{}
		}
	}
	e := material.Editor(th, &st.ed, untitled)
	e.TextSize, e.Color, e.HintColor, e.SelectionColor = unit.Sp(14), textColor, noteMuted, noteSelect
	e.Font.Typeface = "sans-serif"
	return e.Layout(gtx)
}
