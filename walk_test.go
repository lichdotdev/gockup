package gockup

import (
	"image"
	"strings"
	"testing"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/lichdotdev/gockup/dsl"
)

// tried calls try_journey on the project decls make, and returns what it tells.
func tried(t *testing.T, decls []dsl.Decl, journey string, clicks ...map[string]any) string {
	t.Helper()
	text, isErr := toolText(t, tryCall(t, decls, journey, clicks...))
	if isErr {
		t.Fatalf("try_journey: %s", text)
	}
	return text
}

func tryCall(t *testing.T, decls []dsl.Decl, journey string, clicks ...map[string]any) map[string]any {
	t.Helper()
	reg := NewRegistry()
	box := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(gtx.Dp(360), gtx.Dp(100))}
	}
	reg.Register("Text", Component{
		Props:  []Prop{{Name: "text", Type: String}},
		Layout: func(c *Ctx) layout.Dimensions { return box(c.Gtx) },
	})
	reg.Register("Toggle", Component{
		Props:  []Prop{{Name: "label", Type: String}},
		Layout: func(c *Ctx) layout.Dimensions { return State[widget.Bool](c, nil).Layout(c.Gtx, box) },
	})
	db := testDB(t)
	if err := db.CreateProject("P", ""); err != nil {
		t.Fatal(err)
	}
	for _, d := range decls {
		if err := db.Put("P", "", d); err != nil {
			t.Fatal(err)
		}
	}
	return mcpCall(t, reg, db, call("try_journey", map[string]any{"project": "P", "journey": journey, "clicks": clicks}))[0]
}

func says(text string) map[string]any { return map[string]any{"text": text} }

func wantTold(t *testing.T, told string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(told, w) {
			t.Errorf("want %q in:\n%s", w, told)
		}
	}
}

func TestTheModelWalksAJourneyToItsEnd(t *testing.T) {
	told := tried(t, journeyDecls(), "Create account",
		says("forgot it"), says("Create an account"), says("Cancel"), map[string]any{"x": 20, "y": 20}, says("Create"))
	wantTold(t, told,
		`1. on Login, clicked "forgot it": nothing happened`,
		`2. on Login, clicked "Create an account": opened Register`,
		`3. on Register, clicked "Cancel": opened Login`,
		`4. on Login, clicked 20,20: opened Register`,
		`5. on Register, clicked "Create": opened Welcome`,
		"Clicks that did nothing: Forgot it on Login.",
		"Got to Welcome in 5 steps.",
		"Screens of its pages no click opens: Locked.",
	)
}

func TestTheModelSeesWhereItIs(t *testing.T) {
	resp := tryCall(t, journeyDecls(), "Create account")
	text, _ := toolText(t, resp)
	wantTold(t, text, `"Create account" starts at Login and is meant to get to Welcome`, "Not there yet: on Login.")
	content := resp["result"].(map[string]any)["content"].([]any)
	if len(content) != 2 || content[1].(map[string]any)["type"] != "image" {
		t.Errorf("want the screen's picture after the text, got %d parts", len(content))
	}
}

func TestAWalkStopsAtWhatIsNotThere(t *testing.T) {
	told := tried(t, journeyDecls(), "Create account", says("Sign in with a passkey"), says("Create an account"))
	wantTold(t, told, `nothing on Login says "Sign in with a passkey"`, "Stopped there, with 1 click not tried.", "Not there yet: on Login.")
	wantTold(t, tried(t, journeyDecls(), "Create account", map[string]any{"x": 400, "y": 20}), "400,20 is off the screen, 360×640 dp")
	wantTold(t, tried(t, journeyDecls(), "Create account", map[string]any{}), "a click needs the text of what is clicked, or x and y")
}

func TestAWalkTellsAJourneyWithNoWay(t *testing.T) {
	decls := journeyDecls()
	decls[4].Text = `journey "Create account" from="Login" to="Locked"`
	wantTold(t, tried(t, decls, "Create account"), "It cannot get there: no click leads to Locked.")
}

func TestAWalkOfAJourneyThatIsNot(t *testing.T) {
	text, isErr := toolText(t, tryCall(t, journeyDecls(), "Nope"))
	if !isErr {
		t.Errorf("no error: %s", text)
	}
	wantTold(t, text, `no journey "Nope" in P, which has "Create account"`)
}

func walkDecls(body string) []dsl.Decl {
	return []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "Form", Text: `screen "Form" width=360 height=300 { ` + body + ` }`},
		{Kind: dsl.ScreenDecl, Name: "Done", Text: `screen "Done" width=360 height=300 { Text text="Done" }`},
		{Kind: dsl.JourneyDecl, Name: "Fill", Text: `journey "Fill" from="Form" to="Done"`},
	}
}

func TestAWalkThroughAScreensStates(t *testing.T) {
	decls := walkDecls(`state error=no
		Flex axis=vertical {
			When error=no { Sized width=360 height=100 set="error=yes" { Text text="Send" } }
			When error=yes { Sized width=360 height=100 goto="Done" { Text text="Send again" } }
			Toggle label="Remember"
		}`)
	told := tried(t, decls, "Fill", says("Remember"), says("Send"), says("Send again"))
	wantTold(t, told,
		`1. on Form, clicked "Remember": it answered, on the same screen`,
		`2. on Form, clicked "Send": the screen changed, now with error=yes`,
		`3. on Form, clicked "Send again": opened Done`,
	)
	wantTold(t, tried(t, decls, "Fill", says("Send again")), `"Send again" is not in sight on Form`)
}

func TestAWalkScrollsToWhatIsFurtherDown(t *testing.T) {
	decls := walkDecls(`Scroll {
		Text text="One" Text text="Two" Text text="Three" Text text="Four"
		Sized width=360 height=100 goto="Done" { Text text="Go" }
	}`)
	wantTold(t, tried(t, decls, "Fill", says("Go")), `"Go" is not in sight on Form`)
	wantTold(t, tried(t, decls, "Fill", map[string]any{"scroll": 300}, says("Go")),
		"1. on Form, scrolled 300 at the middle", `2. on Form, clicked "Go": opened Done`)
}

func TestAWalkAsksWhichOfTwo(t *testing.T) {
	decls := walkDecls(`Flex axis=vertical { Text text="Open" Sized width=360 height=100 goto="Done" { Text text="Open" } }`)
	told := tried(t, decls, "Fill", says("Open"))
	wantTold(t, told, `2 things on Form say "Open", at 180,50 and 180,150: click one by its x and y`)
	wantTold(t, tried(t, decls, "Fill", map[string]any{"x": 180, "y": 150}), "opened Done")
}
