package gockup

import (
	"image"
	"reflect"
	"strings"
	"testing"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/lichdotdev/gockup/dsl"
)

func TestStateValidation(t *testing.T) {
	for src, want := range map[string]string{
		`screen "A" { state error=no Flex { When error=yes { Box set="error=no" } } }`: "",
		`screen "A" { Flex { When error=yes { Box } } }`:                               `has no state "error"`,
		`screen "A" { state a=1 Flex { Box set="b=1" } }`:                              `has no state "b"`,
		`screen "A" { state a=1 Flex { Box set="a" } }`:                                `set must be a state and its value`,
		`screen "A" { state a=1 Flex { Box set=a } }`:                                  `set must be a state and its value`,
		`screen "A" { state a=1 Flex { When { Box } } }`:                               "When needs a state",
		`screen "A" { state a=1 Flex { When a=1 weight=1 { Box } } }`:                  "weight goes on what is inside",
		`screen "A" { state a=1 When a=1 { Box } }`:                                    "cannot be a When",
		`screen "A" { state a=1 Flex { When a=1 { Nope } } }`:                          `unknown component "Nope"`,
		`fragment F then="" { Box set=$then } screen "A" { Flex { F } }`:               "",
	} {
		_, probs, err := NewRegistry().LoadSource(src, "")
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		got := joinProblems(probs)
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s:\n%q, want %q", src, got, want)
		}
	}
}

// stateDecls is a register screen that turns to its error in place.
func stateDecls() []dsl.Decl {
	return []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "Login", Text: `screen "Login" width=360 height=640 { Text text="Sign up" goto="Register" }`},
		{Kind: dsl.ScreenDecl, Name: "Register", Text: `screen "Register" width=360 height=640 { state error=no
			Flex axis=vertical {
				When error=yes { Text text="Not an e-mail" }
				When error=no { Text text="Create" set="error=yes" }
				When error=yes { Text text="Create again" goto="Welcome" }
				When error=no { Toggle }
				Text text="Fix it" set="error=no"
				Text text="Cancel" goto=back
			} }`},
		{Kind: dsl.ScreenDecl, Name: "Welcome", Text: `screen "Welcome" width=360 height=640 { Text text="Hello" }`},
		{Kind: dsl.JourneyDecl, Name: "Create account", Text: `journey "Create account" from="Login" to="Welcome"`},
	}
}

func TestWhenTakesNoRoomOfItsOwn(t *testing.T) {
	r := NewRegistry()
	r.Register("Cell", Component{Layout: func(c *Ctx) layout.Dimensions { return layout.Dimensions{Size: image.Pt(40, 20)} }})
	f, probs, err := r.LoadSource(`screen "A" width=200 height=100 { state on=no Flex axis=horizontal spacing=6 {
		Cell When on=yes { Cell } When on=no { Cell goto="A" Cell goto="A" } } }`, "")
	if err != nil || len(probs) > 0 {
		t.Fatal(err, probs)
	}
	got := NewSession(r).gotoAreas(f.Screens[0], 1)
	if got[0] != image.Rect(46, 0, 86, 20) || got[1] != image.Rect(92, 0, 132, 20) {
		t.Errorf("areas = %v", got)
	}
}

func TestTryingChangesAScreensState(t *testing.T) {
	s := newJourneyStudioOf(t, stateDecls())
	s.act("try:Create account")
	toggle := func() *widget.Bool {
		for _, e := range s.a.trial.sess.state["Register"] {
			if b, ok := e.v.(*widget.Bool); ok {
				return b
			}
		}
		return nil
	}
	s.clickApp(20, 20)
	s.clickApp(20, 120) // the toggle
	s.clickApp(20, 20)  // Create, which turns to the error
	last := s.a.trial.steps[len(s.a.trial.steps)-1]
	if got := s.walked(); got != "Login/Sign up Register/Create Register/" || last.state != "error=yes" {
		t.Fatalf("walked %q, state %q", got, last.state)
	}
	if b := toggle(); b == nil || !b.Value {
		t.Error("what was done in a When is lost while it is hidden")
	}
	if src := s.a.trialScreen(); !strings.Contains(src, `did="With error=yes: you are here"`) || !strings.Contains(src, `TrialBar name="Register" state="error=yes"`) {
		t.Error("the path does not tell the state")
	}
	s.act("try-back")
	if s.a.stateText("Register") != "" {
		t.Error("a step back leaves the state")
	}
	s.clickApp(20, 20)
	s.clickApp(20, 320) // Cancel, back to Login and not to Register before the error
	if s.a.trial.screen() != "Login" {
		t.Errorf("back from the error: %q", s.a.trial.screen())
	}
	s.clickApp(20, 20)
	if s.a.trial.steps[len(s.a.trial.steps)-1].state != "error=yes" {
		t.Error("the screen's state is lost on the way back to it")
	}
	s.clickApp(20, 120)
	if !s.a.arrived() || len(s.a.trial.idle) != 0 {
		t.Errorf("at the end: on %q, idle %v", s.a.trial.screen(), s.a.trial.idle)
	}
	s.act("try-restart")
	if s.a.stateText("Register") != "" {
		t.Error("starting over leaves the state")
	}
}

func TestASetThatChangesNothingIsNoStepNorIdle(t *testing.T) {
	s := newJourneyStudioOf(t, stateDecls())
	s.act("try:Create account")
	s.clickApp(20, 20)
	s.clickApp(20, 220) // Fix it, with nothing to fix
	if got := s.walked(); got != "Login/Sign up Register/" || len(s.a.trial.idle) != 0 {
		t.Errorf("walked %q, idle %v", got, s.a.trial.idle)
	}
}

func TestMCPRendersAState(t *testing.T) {
	src := `screen "A" width=40 height=40 { state on=no Overlay { When on=yes { Box color="#ff0000" fill=true { Spacer } } } }`
	args := func(more map[string]any) map[string]any {
		more["project"] = "P"
		return more
	}
	resps := mcpCall(t, NewRegistry(), testDB(t),
		call("create_project", args(map[string]any{})),
		call("write_item", args(map[string]any{"source": src})),
		call("render_screen", args(map[string]any{"screen": "A"})),
		call("render_screen", args(map[string]any{"screen": "A", "state": map[string]any{"on": "yes"}})),
		call("render_screen", args(map[string]any{"screen": "A", "state": map[string]any{"off": "yes"}})),
		call("render_screen", args(map[string]any{"state": map[string]any{"on": "yes"}})),
	)
	for i, want := range map[int]string{4: `has no state "off"`, 5: "name the screen too"} {
		if txt, isErr := toolText(t, resps[i]); !isErr || !strings.Contains(txt, want) {
			t.Errorf("call %d: %q, want %q", i, txt, want)
		}
	}
	for _, i := range []int{1, 2, 3} {
		if txt, isErr := toolText(t, resps[i]); isErr {
			t.Fatalf("call %d: %s", i, txt)
		}
	}
	if reflect.DeepEqual(resps[2]["result"], resps[3]["result"]) {
		t.Error("the state draws the same as the screen's start")
	}
}
