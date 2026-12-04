package gockup

import (
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

// typeKeys types in an empty field as the window's drivers do: the key, then
// its text.
func (s *noteStudio) typeKeys(text string) {
	for i, r := range text {
		name := key.Name(strings.ToUpper(string(r)))
		if r == ' ' {
			name = key.NameSpace
		}
		s.send(
			key.Event{Name: name, State: key.Press},
			key.EditEvent{Range: key.Range{Start: i, End: i}, Text: string(r)},
			key.SelectionEvent{Start: i + 1, End: i + 1},
			key.Event{Name: name, State: key.Release},
		)
	}
}

// P last: the board is not there to take the others once it presents
const everyLetterKey = "jvhnp"

// untouched fails if one of the letters or space did what it does on the board.
func (s *noteStudio) untouched() {
	s.t.Helper()
	if s.a.presenting != "" {
		s.t.Error("P opened Present")
	}
	if s.a.journeysOpen {
		s.t.Error("J opened the journeys")
	}
	if s.a.board.tool != toolMove {
		s.t.Errorf("the tool is %v, want Move", s.a.board.tool)
	}
}

// holdSpace presses space and fails if it is the hand.
func (s *noteStudio) holdSpace() {
	s.t.Helper()
	s.send(key.Event{Name: key.NameSpace, State: key.Press})
	if s.a.board.hand() {
		s.t.Error("space took the hand")
	}
	s.send(key.Event{Name: key.NameSpace, State: key.Release})
}

func TestWritingANoteIsNotAShortcut(t *testing.T) {
	s := newNoteStudio(t)
	s.a.act("tool:note")
	s.click(f32.Pt(1150, 700))
	s.typeKeys(everyLetterKey + " ")
	s.untouched()
	s.holdSpace()
	if s.a.board.edit == nil {
		t.Fatal("the note being written is gone")
	}
	if got := s.a.board.edit.editor.Text(); got != everyLetterKey+" " {
		t.Errorf("the note says %q", got)
	}
}

func TestWritingInTheWindowsFieldsIsNotAShortcut(t *testing.T) {
	for _, open := range []string{"rename:screen:A", "search"} {
		t.Run(open, func(t *testing.T) {
			s := newNoteStudio(t)
			s.a.act(open)
			s.frame()
			s.frame()
			s.typeKeys(everyLetterKey)
			s.untouched()
			s.holdSpace()
			if open == "search" && s.a.searchQuery != everyLetterKey {
				t.Errorf("searched %q", s.a.searchQuery)
			}
		})
	}
}

// fieldRegistry draws Input, an editor inside a state of its own, and Radio.
func fieldRegistry(ed **widget.Editor) *Registry {
	type input struct{ ed widget.Editor }
	th := material.NewTheme()
	reg := NewRegistry()
	reg.Register("Input", Component{Layout: func(c *Ctx) layout.Dimensions {
		st := State[input](c, nil)
		*ed = &st.ed
		return material.Editor(th, &st.ed, "").Layout(c.Gtx)
	}})
	reg.Register("Radio", Component{Layout: func(c *Ctx) layout.Dimensions {
		return State[widget.Enum](c, nil).Layout(c.Gtx, "on", func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: gtx.Constraints.Max}
		})
	}})
	return reg
}

// onLive opens screen S, of one component, live on the board, and clicks it.
func onLive(t *testing.T, reg *Registry, component string) *noteStudio {
	s := newStudioDrawing(t, reg, dsl.Decl{Kind: dsl.ScreenDecl, Name: "S", Text: `screen "S" width=360 height=640 { ` + component + ` }`})
	s.a.act("sel:screen:S")
	s.a.board.zoom = 1
	s.frame()
	s.frame()
	for _, f := range s.a.board.frames {
		if f.name == "S" {
			s.click(layout.FPt(f.rect.Max).Sub(f32.Pt(180, 635)))
		}
	}
	return s
}

func TestWritingInALiveMockupIsNotAShortcut(t *testing.T) {
	var ed *widget.Editor
	s := onLive(t, fieldRegistry(&ed), "Input")
	s.typeKeys(everyLetterKey)
	s.untouched()
	s.holdSpace()
	if ed.Text() != everyLetterKey {
		t.Errorf("the field says %q", ed.Text())
	}
}

// The project keeps its history and its selection while a field undoes, redoes
// and selects its own text.
func TestUndoAndSelectAllInAFieldAreItsText(t *testing.T) {
	s := newNoteStudio(t)
	s.a.act("dup:screen:A")
	s.a.act("tool:note")
	s.frame()
	s.click(f32.Pt(1150, 700))
	ed := &s.a.board.edit.editor
	screens := len(s.a.decls)
	s.typeKeys("ab")
	if ed.Text() != "ab" {
		t.Fatalf("the field says %q", ed.Text())
	}

	s.send(key.Event{Name: "A", Modifiers: key.ModShortcut, State: key.Press})
	if from, to := ed.Selection(); min(from, to) != 0 || max(from, to) != 2 {
		t.Errorf("Ctrl+A selected %d to %d of the field, want 0 to 2", from, to)
	}
	if len(s.a.picked) != 0 {
		t.Errorf("Ctrl+A picked the screens %v", s.a.picked)
	}
	s.send(key.Event{Name: "Z", Modifiers: key.ModShortcut, State: key.Press})
	undone := ed.Text()
	if undone == "ab" {
		t.Error("Ctrl+Z left the field as it was")
	}
	s.send(key.Event{Name: "Z", Modifiers: key.ModShortcut | key.ModShift, State: key.Press})
	if ed.Text() == undone {
		t.Error("Ctrl+Shift+Z left the field as it was")
	}
	if got := len(s.a.decls); got != screens {
		t.Errorf("the project has %d items, want the %d it had", got, screens)
	}
}

func TestTheArrowsOfAFieldDoNotTurnThePresentedScreen(t *testing.T) {
	var ed *widget.Editor
	s := onLive(t, fieldRegistry(&ed), "Input")
	s.a.act("present")
	s.frame()
	s.frame()
	s.click(f32.Pt(600, 85))
	s.typeKeys("ab")
	s.send(key.Event{Name: key.NameLeftArrow, State: key.Press})
	if at, _ := ed.Selection(); s.a.presenting != "S" || ed.Text() != "ab" || at != 1 {
		t.Errorf("presenting %q, the field says %q with the cursor at %d; want S, ab, 1", s.a.presenting, ed.Text(), at)
	}
}

func TestTheShortcutsWorkWithNoOneWriting(t *testing.T) {
	var ed *widget.Editor
	for name, s := range map[string]*noteStudio{
		"nothing focused": newNoteStudio(t),
		"a radio focused": onLive(t, fieldRegistry(&ed), "Radio"),
	} {
		t.Run(name, func(t *testing.T) {
			press := func(k key.Name) { s.send(key.Event{Name: k, State: key.Press}) }
			if press("H"); s.a.board.tool != toolHand {
				t.Error("H did not take the hand")
			}
			if press("N"); s.a.board.tool != toolNote {
				t.Error("N did not take the note")
			}
			if press("V"); s.a.board.tool != toolMove {
				t.Error("V did not take Move")
			}
			if press("J"); !s.a.journeysOpen {
				t.Error("J did not open the journeys")
			}
			if press(key.NameSpace); !s.a.board.hand() {
				t.Error("space did not take the hand")
			}
			if press("P"); s.a.presenting == "" {
				t.Error("P did not open Present")
			}
		})
	}
}

// Space let go in a field still gives back the hand it took on the board.
func TestSpaceLetGoInAFieldGivesTheHandBack(t *testing.T) {
	s := newNoteStudio(t)
	s.send(key.Event{Name: key.NameSpace, State: key.Press})
	s.a.act("search")
	s.frame()
	s.frame()
	s.send(key.Event{Name: key.NameSpace, State: key.Release})
	if s.a.board.hand() {
		t.Error("the hand stays with space let go")
	}
}
