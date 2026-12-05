package gockup

import (
	"fmt"
	"io"
	"strings"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

// shortcut is one line of the shortcuts dialog: what it does and its keys,
// each a keycap.
type shortcut struct {
	does string
	keys []string
}

// shortcuts is every shortcut of the window by what it acts on, the list
// Ctrl+/ shows: a key handled anywhere in the code is added here too.
var shortcuts = []struct {
	title string
	lines []shortcut
}{
	{"TOOLS", []shortcut{{"Move", []string{"V"}}, {"Hand", []string{"H", "Space"}}, {"Note", []string{"N"}}}},
	{"BOARD", []shortcut{{"Pick more", []string{"Shift", "Click"}}, {"Pick all", []string{"Ctrl A"}}, {"Zoom", []string{"Ctrl", "Scroll"}}, {"Pan", []string{"Scroll"}}, {"Tidy up", []string{"Ctrl Alt T"}}}},
	{"EDIT", []shortcut{
		{"Undo", []string{"Ctrl Z"}}, {"Redo", []string{"Ctrl Shift Z"}}, {"Duplicate", []string{"Ctrl D"}}, {"Export PNG", []string{"Ctrl Shift E"}},
		{"Delete note", []string{"Del"}}, {"Rename", []string{"Double click"}},
	}},
	{"GO", []shortcut{{"Journeys", []string{"J"}}, {"Present", []string{"P"}}, {"Present: next, previous", []string{"→", "←"}}, {"Search", []string{"Ctrl K"}}, {"Shortcuts", []string{"Ctrl /"}}, {"Close, deselect", []string{"Esc"}}}},
}

// shortcutsDialog writes the shortcuts list, its groups in two columns.
func (a *studio) shortcutsDialog(b *strings.Builder) {
	b.WriteString("Flex axis=horizontal justify=center { Inset top=110 { Surface { ShortcutsBox {\n")
	half := (len(shortcuts) + 1) / 2
	for _, col := range [][]int{{0, half}, {half, len(shortcuts)}} {
		b.WriteString("Flex axis=vertical align=stretch spacing=18 weight=1 {\n")
		for _, g := range shortcuts[col[0]:col[1]] {
			fmt.Fprintf(b, "ShortcutGroup title=%q {\n", g.title)
			for _, s := range g.lines {
				fmt.Fprintf(b, "ShortcutRow text=%q {", s.does)
				for _, k := range s.keys {
					fmt.Fprintf(b, " Keycap text=%q", k)
				}
				b.WriteString(" }\n")
			}
			b.WriteString("}\n")
		}
		b.WriteString("}\n")
	}
	b.WriteString("} } } }\n")
}

// writing reports whether the focus is in a text field, the window's, a note's
// or a mockup's: a key with no Ctrl, Ctrl+Z and Ctrl+A are then the field's, not
// shortcuts. Gio hands a key to a filter with no Focus before the field.
func (a *studio) writing(gtx layout.Context) bool {
	if gtx.Focused(nil) || gtx.Focused(&a.board) {
		return false
	}
	return a.board.edit != nil && gtx.Focused(&a.board.edit.editor) || a.uiSess.writing(gtx) || a.sess.writing(gtx)
}

// windowKeys are the keys the whole window answers, whatever page it shows:
// the dialogs' and Esc, which closes what is open, innermost first.
func (a *studio) windowKeys(gtx layout.Context) {
	if a.clip != "" {
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(a.clip))})
		a.clip = ""
	}
	for {
		ev, ok := gtx.Event(
			key.Filter{Name: "K", Required: key.ModShortcut},
			key.Filter{Name: "/", Required: key.ModShortcut, Optional: key.ModShift},
			key.Filter{Name: key.NameEscape},
		)
		if !ok {
			return
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		switch {
		case e.Name == "K" && a.project != "" && !a.settings:
			a.act("search")
		case e.Name == "/":
			a.act("shortcuts")
		case e.Name == key.NameEscape:
			a.escape()
		}
	}
}

// escape closes what is open, the innermost first: a dialog, the note being
// written, a rename, a menu, the settings.
func (a *studio) escape() {
	switch {
	case a.dialog != "":
		a.act("dialog-close")
	case a.trial.on():
		a.act("try-exit")
	case a.presenting != "":
		a.act("present-exit")
	case a.board.cancelNote():
		a.regen()
		a.invalidate()
	case a.renaming != "":
		a.act("rename-cancel")
	case a.menu != "":
		a.act("menu-close")
	case len(a.picked) > 1:
		a.picked = nil
		a.regen()
		a.invalidate()
	case a.settings:
		a.act("settings-close")
	case a.lit != "":
		a.act("light:" + a.lit)
	case a.journeysOpen:
		a.act("journeys")
	}
}

// overPage lays over the page src is what every page has: the window's keys,
// and the open dialog, if any, behind a veil a click on closes it.
func (a *studio) overPage(src string) string {
	open, end := strings.Index(src, "{"), strings.LastIndex(src, "}")
	if open < 0 || end < open {
		return src
	}
	var b strings.Builder
	b.WriteString(src[:open+1] + " Overlay align=n {\n" + src[open+1:end] + "\nWindowKeys\n")
	if a.dialog != "" {
		b.WriteString("Veil color=\"#00000066\"\n")
	}
	switch a.dialog {
	case "search":
		a.searchDialog(&b)
	case "shortcuts":
		a.shortcutsDialog(&b)
	case "new-project":
		a.newProjectDialog(&b)
	case "agents":
		a.agentsDialog(&b)
	case "changelog":
		a.changelogDialog(&b)
	}
	b.WriteString("} }\n")
	return b.String()
}

// layoutVeil dims the window behind a dialog and takes its clicks, unlike a
// goto, which passes them on: a click on it closes the dialog and nothing else.
func (a *studio) layoutVeil(c *Ctx) layout.Dimensions {
	gtx := c.Gtx
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &a.dialog, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := ev.(pointer.Event); ok {
			a.act("dialog-close")
		}
	}
	size := gtx.Constraints.Max
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	paint.ColorOp{Color: c.Color("color")}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	event.Op(gtx.Ops, &a.dialog)
	return layout.Dimensions{Size: size}
}
