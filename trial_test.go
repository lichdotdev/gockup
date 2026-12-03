package gockup

import (
	"image"
	"slices"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/lichdotdev/gockup/dsl"
)

func journeyDecls() []dsl.Decl {
	screen := func(name, body string) dsl.Decl {
		return dsl.Decl{Kind: dsl.ScreenDecl, Name: name, Text: `screen "` + name + `" width=360 height=640 { ` + body + ` }`}
	}
	return []dsl.Decl{
		screen("Login", `Flex axis=vertical {
			Sized width=360 height=100 goto="Register" { Text text="Create an account" }
			Sized width=360 height=100 { Text text="Forgot it" }
			Toggle
		}`),
		screen("Register", `Flex axis=vertical {
			Sized width=360 height=100 goto="Welcome" { Text text="Create" }
			Sized width=360 height=100 goto=back { Text text="Cancel" }
		}`),
		screen("Welcome", `Text text="Hello"`),
		screen("Locked", `Text text="Too many tries"`),
		{Kind: dsl.JourneyDecl, Name: "Create account", Text: `journey "Create account" from="Login" to="Welcome"`},
	}
}

// newJourneyStudio is the app on the journey's project, its Text a box of its
// own size and its Toggle a switch.
func newJourneyStudio(t *testing.T) *noteStudio {
	reg := NewRegistry()
	box := func(layout.Context) layout.Dimensions { return layout.Dimensions{Size: image.Pt(360, 100)} }
	reg.Register("Text", Component{
		Props:  []Prop{{Name: "text", Type: String}},
		Layout: func(c *Ctx) layout.Dimensions { return box(c.Gtx) },
	})
	reg.Register("Toggle", Component{Layout: func(c *Ctx) layout.Dimensions {
		return State[widget.Bool](c, nil).Layout(c.Gtx, box)
	}})
	return newStudioDrawing(t, reg, journeyDecls()...)
}

// newTrial tries the journey, its screen drawn at 1:1 right of the path.
func newTrial(t *testing.T) *noteStudio {
	s := newJourneyStudio(t)
	s.act("try:Create account")
	return s
}

// act does an action and draws what it opened, for the clicks after it.
func (s *noteStudio) act(action string) {
	s.a.act(action)
	s.frame()
	s.frame()
}

// clickApp clicks at a point of the screen being tried.
func (s *noteStudio) clickApp(x, y float32) {
	left := float32(s.a.sidebarSpan())
	if s.a.pathHidden {
		left = 0
	}
	s.click(f32.Pt(left+(1200-left-360)/2+x, (800-640)/2+y))
	s.frame()
}

func (s *noteStudio) walked() string {
	var out []string
	for _, st := range s.a.trial.steps {
		out = append(out, st.screen+"/"+st.did)
	}
	return strings.Join(out, " ")
}

func TestTryingAJourney(t *testing.T) {
	s := newTrial(t)
	if got := s.walked(); got != "Login/" {
		t.Fatalf("start: %q", got)
	}
	s.clickApp(20, 20)
	s.clickApp(20, 120) // goto=back
	if got, want := s.walked(), "Login/Create an account Register/Cancel Login/"; got != want {
		t.Fatalf("there and back: %q, want %q", got, want)
	}
	s.act("try-back")
	if got, want := s.walked(), "Login/Create an account Register/"; got != want {
		t.Fatalf("a step back: %q, want %q", got, want)
	}
	if s.a.arrived() {
		t.Error("arrived before the journey's end")
	}
	s.clickApp(20, 20)
	if !s.a.arrived() || !strings.Contains(s.a.trialScreen(), "Got to Welcome in 3 steps") {
		t.Errorf("end: %q", s.walked())
	}
	if got := s.a.unopened(); !slices.Equal(got, []string{"A", "Locked"}) {
		t.Errorf("screens no click opens = %v", got)
	}
	s.act("try-restart")
	if got := s.walked(); got != "Login/" {
		t.Errorf("restart: %q", got)
	}
	s.clickApp(20, 20)
	s.a.escape()
	if s.a.trial.on() || s.a.selName != "Register" {
		t.Errorf("Esc: trying %v, selected %q; want the board, Register selected", s.a.trial.on(), s.a.selName)
	}
}

func TestTryingTellsTheClicksThatDidNothing(t *testing.T) {
	s := newTrial(t)
	s.clickApp(20, 130)
	s.clickApp(20, 130)
	s.clickApp(20, 250) // the toggle answers
	s.clickApp(20, 500) // nothing there
	if want := []idleClick{{"Forgot it", "Login"}}; !slices.Equal(s.a.trial.idle, want) {
		t.Errorf("idle = %v, want %v", s.a.trial.idle, want)
	}
	s.clickApp(20, 20)
	if len(s.a.trial.idle) != 1 {
		t.Errorf("a goto counted as idle: %v", s.a.trial.idle)
	}
}

func TestTryingTakesOneStepForNestedGotos(t *testing.T) {
	s := newJourneyStudio(t)
	if err := s.a.db.Put("P", "", dsl.Decl{Kind: dsl.ScreenDecl, Name: "Login", Text: `screen "Login" width=360 height=640 { Box goto="Locked" { Text text="In" goto="Register" } }`}); err != nil {
		t.Fatal(err)
	}
	s.act("try:Create account")
	s.clickApp(20, 20)
	if got, want := s.walked(), "Login/In Register/"; got != want {
		t.Errorf("walked %q, want %q", got, want)
	}
}

func TestTryingKeepsWhatWasDoneOnAScreen(t *testing.T) {
	s := newTrial(t)
	on := func() bool {
		for _, e := range s.a.trial.sess.state["Login"] {
			if b, ok := e.v.(*widget.Bool); ok {
				return b.Value
			}
		}
		return false
	}
	s.clickApp(20, 250)
	s.clickApp(20, 20)
	s.clickApp(20, 120)
	if !on() {
		t.Error("the toggle was lost on the way back")
	}
	s.act("try-restart")
	s.frame()
	if on() {
		t.Error("the toggle survived the restart")
	}
}

func TestTryingEndsWithItsScreens(t *testing.T) {
	s := newTrial(t)
	decls := journeyDecls()
	if err := s.a.db.Put("P", "", dsl.Decl{Kind: dsl.ScreenDecl, Name: "Login", Text: strings.Replace(decls[0].Text, "Forgot it", "Lost it", 1)}); err != nil {
		t.Fatal(err)
	}
	s.a.refresh()
	if !s.a.trial.on() {
		t.Fatal("an edit ended the trial")
	}
	if err := s.a.db.Replace("P", decls[2:4], nil); err != nil {
		t.Fatal(err)
	}
	s.a.refresh()
	s.frame()
	if s.a.trial.on() {
		t.Error("still trying a screen that is gone")
	}
}

func TestJourneysMenu(t *testing.T) {
	s := newJourneyStudio(t)
	s.a.act("sel:screen:Register")
	s.a.act("journeys")
	s.frame()
	s.a.act("journey-new")
	s.frame()
	if s.a.renaming != "journey:Journey 1" || s.a.file.Journey("Journey 1") == nil || s.a.file.Journey("Journey 1").From != "Register" {
		t.Fatalf("new: renaming %q, status %q", s.a.renaming, s.a.status)
	}
	s.a.act("rename-to:journey:Journey 1" + groupSep + "Sign up")
	if s.a.file.Journey("Sign up") == nil || s.a.dialog != "journeys" {
		t.Fatalf("rename: status %q, dialog %q", s.a.status, s.a.dialog)
	}
	s.a.act("del:journey:Sign up")
	if s.a.file.Journey("Sign up") == nil {
		t.Fatal("deleted at the first click")
	}
	s.a.act("del:journey:Sign up")
	if s.a.file.Journey("Sign up") != nil {
		t.Errorf("not deleted: %q", s.a.status)
	}
	s.a.act("try:Create account")
	if s.a.dialog != "" || !s.a.trial.on() {
		t.Error("the menu stayed over the journey")
	}
	s.frame()
}

func TestJourneyValidation(t *testing.T) {
	_, probs, err := NewRegistry().LoadSource(`screen "A" { Spacer goto=back }
journey "J" from="Gone" to="Nowhere"`, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) != 2 || !strings.Contains(probs[0].Msg, `from must name a screen of this project, got "Gone"`) || !strings.Contains(probs[1].Msg, `to must name`) {
		t.Errorf("problems = %v", probs)
	}
}
