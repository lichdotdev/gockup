package gockup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/lichdotdev/gockup/dsl"
	"github.com/lichdotdev/gockup/store"
)

type counter struct{ n int }

func testRegistry(seen *[]*counter) *Registry {
	r := NewRegistry()
	r.Register("Counter", Component{
		Props: []Prop{
			{Name: "start", Type: Number, Default: 0},
			{Name: "label", Type: String},
			{Name: "on", Type: Bool},
			{Name: "kind", Type: Enum, Enum: []string{"a", "b"}},
			{Name: "tint", Type: Color},
			{Name: "icon", Type: String, Check: func(s string) string {
				if s != "star" {
					return "no icon " + s
				}
				return ""
			}},
		},
		Layout: func(c *Ctx) layout.Dimensions {
			st := State(c, func(s *counter) { s.n = int(c.Number("start")) })
			st.n++
			*seen = append(*seen, st)
			return layout.Dimensions{}
		},
	})
	return r
}

func layoutOnce(t *testing.T, s *Session, src, screen string) {
	t.Helper()
	f, err := dsl.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	s.Layout(layout.Context{Ops: new(op.Ops)}, f.Screen(screen))
}

func TestStateSurvivesReload(t *testing.T) {
	var seen []*counter
	s := NewSession(testRegistry(&seen))
	layoutOnce(t, s, `screen "A" { Flex { Counter start=10 Counter } }`, "A")
	// the parent and a new sibling change; the existing nodes and their props do not
	layoutOnce(t, s, `screen "A" { Flex spacing=4 { Counter start=10 Counter Counter label="x" } }`, "A")
	if len(seen) != 5 {
		t.Fatalf("layouts = %d", len(seen))
	}
	if seen[0] != seen[2] || seen[1] != seen[3] {
		t.Fatal("state was recreated on reload")
	}
	if seen[2].n != 12 {
		t.Errorf("first counter = %d, want 12 (seeded once from start=10)", seen[2].n)
	}
	if seen[4] == seen[0] || seen[4] == seen[1] || seen[4].n != 1 {
		t.Errorf("new node shares state: %+v", seen[4])
	}
}

func TestStateReseedsWhenPropsChange(t *testing.T) {
	var seen []*counter
	s := NewSession(testRegistry(&seen))
	layoutOnce(t, s, `screen "A" { Flex { Counter start=10 Counter } }`, "A")
	layoutOnce(t, s, `screen "A" { Flex { Counter start=99 Counter weight=1 } }`, "A")
	if seen[2] == seen[0] || seen[2].n != 100 {
		t.Errorf("edited node kept stale state: n=%d", seen[2].n)
	}
	if seen[3] != seen[1] {
		t.Error("sibling whose only change is weight lost its state")
	}
}

func TestStateDroppedWhenNodeRemoved(t *testing.T) {
	var seen []*counter
	s := NewSession(testRegistry(&seen))
	layoutOnce(t, s, `screen "A" { Flex { Counter Counter } }`, "A")
	layoutOnce(t, s, `screen "B" { Counter }`, "B")
	layoutOnce(t, s, `screen "A" { Flex { Counter } }`, "A")
	if n := len(s.state["A"]); n != 1 {
		t.Errorf("screen A holds %d states, want 1", n)
	}
	if n := len(s.state["B"]); n != 1 {
		t.Errorf("laying out A dropped screen B's state: %d", n)
	}
}

func TestClickTogglesPersistentState(t *testing.T) {
	r := NewRegistry()
	r.Register("Toggle", Component{
		Props: []Prop{{Name: "label", Type: String}},
		Layout: func(c *Ctx) layout.Dimensions {
			b := State[widget.Bool](c, nil)
			return b.Layout(c.Gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(100, 100)}
			})
		},
	})
	s := NewSession(r)
	var router input.Router
	frame := func(src string) {
		f, err := dsl.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		ops := new(op.Ops)
		s.Layout(layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(200, 200))}, f.Screens[0])
		router.Frame(ops)
	}
	click := func() {
		at := f32.Pt(50, 50)
		router.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at},
		)
	}
	value := func() bool {
		for _, e := range s.state["A"] {
			return e.v.(*widget.Bool).Value
		}
		t.Fatal("no state")
		return false
	}
	src := `screen "A" { Toggle label="x" }`
	frame(src)
	click()
	frame(src)
	if !value() {
		t.Fatal("click did not toggle")
	}
	frame(`screen "A" { Toggle label="x" }  // re-saved file, same node`)
	if !value() {
		t.Error("toggle lost on reload")
	}
	frame(`screen "A" { Toggle label="y" }`)
	if value() {
		t.Error("editing the node's props should re-seed its state")
	}
}

func TestStateResetsWhenNodeChangesType(t *testing.T) {
	var seen []*counter
	s := NewSession(testRegistry(&seen))
	layoutOnce(t, s, `screen "A" { Flex { Counter } }`, "A")
	layoutOnce(t, s, `screen "A" { Inset { Counter } }`, "A")
	layoutOnce(t, s, `screen "B" { Flex { Counter } }`, "B")
	if seen[0] == seen[1] || seen[0] == seen[2] {
		t.Fatal("state leaked across different parents or screens")
	}
}

func TestValidate(t *testing.T) {
	r := testRegistry(new([]*counter))
	src := `screen "A" {
  Flex axis=diagonal {
    Counter start="1" label=2 on=yes kind=c tint="red" weight=-1
    Nope
    Spacer { Counter }
    Counter start=1 label="ok" on=true kind=b tint="#ff000080" weight=2 extra=1 icon="star"
    Counter icon="moon"
  }
}`
	_, probs, err := r.LoadSource(src, "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range probs {
		got = append(got, p.String())
	}
	want := []string{
		"line 2: Flex.axis: expected one of vertical, horizontal",
		"line 3: Counter.start: expected a number",
		"line 3: Counter.label: expected a string",
		"line 3: Counter.on: expected true or false",
		"line 3: Counter.kind: expected one of a, b",
		`line 3: Counter.tint: expected a color like "#rrggbb" or "#rrggbbaa"`,
		"line 3: weight must be a non-negative number",
		`line 4: unknown component "Nope"`,
		"line 5: Spacer does not accept children",
		`line 6: Counter has no property "extra"`,
		"line 7: Counter.icon: no icon moon",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestFragmentHidingComponent(t *testing.T) {
	_, probs, err := NewRegistry().LoadSource("fragment Spacer { Center }\nscreen \"A\" { Spacer }", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) != 1 || probs[0].String() != "line 1: fragment Spacer hides the component of the same name" {
		t.Errorf("problems = %v", probs)
	}
}

func TestProvideReachesOnlyTheSubtree(t *testing.T) {
	r := NewRegistry()
	var seen []any
	r.Register("Provide", Component{
		Children: true,
		Props:    []Prop{{Name: "v", Type: String}},
		Layout: func(c *Ctx) layout.Dimensions {
			c.Provide("k", c.String("v"))
			for _, ch := range c.Children() {
				ch.Widget(c.Gtx)
			}
			return layout.Dimensions{}
		},
	})
	r.Register("Read", Component{
		Layout: func(c *Ctx) layout.Dimensions {
			v, _ := c.Lookup("k")
			seen = append(seen, v)
			return layout.Dimensions{}
		},
	})
	layoutOnce(t, NewSession(r), `screen "A" { Flex { Read Provide v="outer" { Read Inset { Provide v="inner" { Read } Read } } Read } }`, "A")
	want := []any{nil, "outer", "inner", "outer", nil}
	if fmt.Sprint(seen) != fmt.Sprint(want) {
		t.Errorf("seen %v, want %v", seen, want)
	}
}

func TestSized(t *testing.T) {
	r := NewRegistry()
	var got image.Point
	r.Register("Probe", Component{Layout: func(c *Ctx) layout.Dimensions {
		got = c.Gtx.Constraints.Max
		return layout.Dimensions{Size: c.Gtx.Constraints.Min}
	}})
	f, err := dsl.Parse(`screen "A" { Sized width=120 { Probe } }`)
	if err != nil {
		t.Fatal(err)
	}
	dims := NewSession(r).Layout(layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 2}, Constraints: layout.Exact(image.Pt(1000, 500))}, f.Screens[0])
	if got != image.Pt(240, 500) || dims.Size != image.Pt(240, 500) {
		t.Errorf("child max %v, size %v; want 240x500 (120dp at 2px/dp, height kept)", got, dims.Size)
	}
}

func TestPropDefaultsAndColor(t *testing.T) {
	r := NewRegistry()
	var gotSpacing float32
	var gotColor [4]uint8
	r.Register("Probe", Component{
		Props: []Prop{{Name: "spacing", Type: Number, Default: 3}, {Name: "c", Type: Color}},
		Layout: func(c *Ctx) layout.Dimensions {
			gotSpacing = c.Number("spacing")
			col := c.Color("c")
			gotColor = [4]uint8{col.R, col.G, col.B, col.A}
			return layout.Dimensions{}
		},
	})
	layoutOnce(t, NewSession(r), `screen "A" { Probe c="#102030" }`, "A")
	if gotSpacing != 3 || gotColor != [4]uint8{0x10, 0x20, 0x30, 0xff} {
		t.Errorf("spacing=%v color=%v", gotSpacing, gotColor)
	}
}

func testDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "gockup.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func mcpCall(t *testing.T, r *Registry, db *store.DB, reqs ...string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := r.ServeMCP(db, strings.NewReader(strings.Join(reqs, "\n")), &out); err != nil {
		t.Fatal(err)
	}
	var res []map[string]any
	dec := json.NewDecoder(&out)
	for dec.More() {
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			t.Fatal(err)
		}
		res = append(res, m)
	}
	return res
}

func toolText(t *testing.T, resp map[string]any) (string, bool) {
	t.Helper()
	result := resp["result"].(map[string]any)
	isErr, _ := result["isError"].(bool)
	return result["content"].([]any)[0].(map[string]any)["text"].(string), isErr
}

func call(name string, args map[string]any) string {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args}})
	return string(b)
}

func TestMCP(t *testing.T) {
	r := NewRegistry()
	resps := mcpCall(t, r, testDB(t),
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"nope"}`,
		`not json`,
	)
	if len(resps) != 4 {
		t.Fatalf("responses = %d, want 4 (notification gets none)", len(resps))
	}
	if resps[0]["result"].(map[string]any)["protocolVersion"] != mcpProtocolVersion {
		t.Error("bad initialize")
	}
	listed := resps[1]["result"].(map[string]any)["tools"].([]any)
	if len(listed) != len(tools) {
		t.Errorf("tools = %d", len(listed))
	}
	for _, tool := range listed {
		tool := tool.(map[string]any)
		if _, ok := tool["inputSchema"].(map[string]any)["required"].([]any); !ok {
			t.Errorf("%s: inputSchema.required must be an array", tool["name"])
		}
		hints, _ := tool["annotations"].(map[string]any)
		for _, h := range []string{"readOnlyHint", "destructiveHint", "idempotentHint", "openWorldHint"} {
			if _, ok := hints[h].(bool); !ok {
				t.Errorf("%s: annotations.%s must be true or false", tool["name"], h)
			}
		}
		name := tool["name"].(string)
		deletes := strings.HasPrefix(name, "delete_") || strings.HasPrefix(name, "remove_")
		if deletes && hints["destructiveHint"] != true {
			t.Errorf("%s deletes, so it must be destructiveHint", name)
		}
		if hints["readOnlyHint"] == true && hints["destructiveHint"] == true {
			t.Errorf("%s: read-only and destructive at once", name)
		}
	}
	if resps[2]["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Error("unknown method should be -32601")
	}
	if resps[3]["error"].(map[string]any)["code"].(float64) != -32700 {
		t.Error("bad json should be -32700")
	}
}

func TestMCPWrite(t *testing.T) {
	db := testDB(t)
	r := NewRegistry()
	resps := mcpCall(t, r, db,
		call("write_item", map[string]any{"project": "P", "source": `screen "A" { Spacer }`}),
		call("create_project", map[string]any{"project": "P"}),
		call("write_item", map[string]any{"project": "P", "source": `screen "A" { Nope }`}),
		call("write_item", map[string]any{"project": "P", "source": `screen "A" { Spacer } screen "B" { Spacer }`}),
		call("write_item", map[string]any{"project": "P", "source": `screen "A" { Gap }`}),
		call("write_item", map[string]any{"project": "P", "source": `fragment Gap { Spacer height=4 }`}),
		call("write_item", map[string]any{"project": "P", "source": `screen "A" { Gap }`}),
		call("list_projects", nil),
		call("read_item", map[string]any{"project": "P", "kind": "screen", "name": "A"}),
		call("read_project", map[string]any{"project": "P"}),
		call("rename_project", map[string]any{"project": "P", "name": "Q"}),
		call("write_item", map[string]any{"project": "Q", "source": `screen "B" { Gap }`}),
		call("move_item", map[string]any{"project": "Q", "kind": "screen", "name": "B", "position": 0}),
		call("read_project", map[string]any{"project": "Q"}),
		call("delete_project", map[string]any{"project": "Q"}),
		call("move_item", map[string]any{"project": "Q", "kind": "screen", "name": "B", "position": 0}),
	)
	wantErr := []string{"not found", "", `unknown component "Nope"`, "exactly one", `unknown component "Gap"`, "", "", "", "", "", "", "", "", "", "", "not found"}
	for i, want := range wantErr {
		txt, isErr := toolText(t, resps[i])
		if isErr != (want != "") || !strings.Contains(txt, want) {
			t.Errorf("call %d: isError=%v %q, want error containing %q", i, isErr, txt, want)
		}
	}
	if txt, _ := toolText(t, resps[7]); txt != "P (1 screens, 1 fragments)" {
		t.Errorf("list = %q", txt)
	}
	if txt, _ := toolText(t, resps[8]); txt != `screen "A" { Gap }` {
		t.Errorf("read = %q", txt)
	}
	if txt, _ := toolText(t, resps[9]); txt != "fragment Gap { Spacer height=4 }\n\nscreen \"A\" { Gap }\n" {
		t.Errorf("read_project = %q", txt)
	}
	if txt, _ := toolText(t, resps[13]); !strings.HasSuffix(txt, "screen \"B\" { Gap }\n\nscreen \"A\" { Gap }\n") {
		t.Errorf("after rename and move = %q", txt)
	}
	if ps, _ := db.Projects(); len(ps) != 0 {
		t.Errorf("projects after delete = %v", ps)
	}
}

func TestMCPEditDeleteAndValidate(t *testing.T) {
	db := testDB(t)
	if err := db.Replace("P", []dsl.Decl{
		{Kind: dsl.FragmentDecl, Name: "Gap", Text: `fragment Gap { Spacer }`},
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Flex { Gap Gap } }`},
		{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Box goto="A" }`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry()
	edit := func(name, old, repl string, all bool) string {
		return call("edit_item", map[string]any{"project": "P", "kind": "screen", "name": name, "old": old, "new": repl, "all": all})
	}
	resps := mcpCall(t, r, db,
		edit("A", "Gap", "Center", false),
		edit("A", "Nope", "Center", false),
		edit("A", "Gap", "Bogus", true),
		edit("A", "Gap", "Center", true),
		edit("A", `screen "A"`, `fragment A`, false),
		call("validate_item", map[string]any{"project": "P", "source": `screen "C" { Bogus }`}),
		call("validate_item", map[string]any{"project": "P", "source": `screen "C" { Gap }`}),
		call("delete_item", map[string]any{"project": "P", "kind": "screen", "name": "A"}),
		edit("A", `"A"`, `"A2"`, false),
		call("delete_item", map[string]any{"project": "P", "kind": "screen", "name": "B"}),
		call("delete_item", map[string]any{"project": "P", "kind": "fragment", "name": "Gap"}),
	)
	wantErr := []string{"occurs 2 times", "was not found", `unknown component "Bogus"`, "", "turns the screen into a fragment",
		`unknown component "Bogus"`, "", "goto must name a screen", "goto must name a screen", "", ""}
	for i, want := range wantErr {
		txt, isErr := toolText(t, resps[i])
		if isErr != (want != "") || !strings.Contains(txt, want) {
			t.Errorf("call %d: isError=%v %q, want error containing %q", i, isErr, txt, want)
		}
	}
	decls, err := db.Decls("P")
	if err != nil {
		t.Fatal(err)
	}
	if len(decls) != 1 || decls[0].Text != `screen "A" { Flex { Center Center } }` {
		t.Errorf("project = %#v", decls)
	}
}

func TestOverlayAlignsOverTheBase(t *testing.T) {
	r := NewRegistry()
	var offsets []image.Point
	r.Register("Probe", Component{
		Props: []Prop{{Name: "w", Type: Number}, {Name: "h", Type: Number}},
		Layout: func(c *Ctx) layout.Dimensions {
			offsets = append(offsets, image.Pt(int(c.Number("w")), int(c.Number("h"))))
			return layout.Dimensions{Size: image.Pt(int(c.Number("w")), int(c.Number("h")))}
		},
	})
	f, err := dsl.Parse(`screen "A" { Overlay align=se { Probe w=100 h=80 Probe w=10 h=10 } }`)
	if err != nil {
		t.Fatal(err)
	}
	dims := NewSession(r).Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(500, 500))}, f.Screens[0])
	if dims.Size != image.Pt(100, 80) || len(offsets) != 2 {
		t.Errorf("overlay size %v after %d layouts; want the base's 100x80", dims.Size, len(offsets))
	}
}

func TestCenterInsideAFlexIsAsTallAsItsChild(t *testing.T) {
	r := NewRegistry()
	r.Register("Dot", Component{Layout: func(c *Ctx) layout.Dimensions { return layout.Dimensions{Size: image.Pt(10, 10)} }})
	// examples/login.gockup's tab bar: a Center in a column took all its height
	f, err := dsl.Parse(`screen "A" { Flex axis=vertical align=stretch { Center { Dot } Dot } }`)
	if err != nil {
		t.Fatal(err)
	}
	dims := NewSession(r).Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Constraints{Max: image.Pt(200, 100)}}, f.Screens[0])
	if dims.Size != image.Pt(200, 20) {
		t.Errorf("size = %v, want 200x20: the Center stretched across, as tall as its dot", dims.Size)
	}
}

func TestCenterFillsTheSpaceInsideAStack(t *testing.T) {
	r := NewRegistry()
	r.Register("Dot", Component{Layout: func(c *Ctx) layout.Dimensions { return layout.Dimensions{Size: image.Pt(10, 10)} }})
	// a Flex child gets no minimum: weight and stretch are what make Center fill it
	f, err := dsl.Parse(`screen "A" { Flex align=stretch { Center weight=1 { Dot } } }`)
	if err != nil {
		t.Fatal(err)
	}
	dims := NewSession(r).Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Constraints{Max: image.Pt(200, 100)}}, f.Screens[0])
	if dims.Size != image.Pt(200, 100) {
		t.Errorf("size = %v, want the screen's 200x100", dims.Size)
	}
}

func TestGotoNavigates(t *testing.T) {
	r := NewRegistry()
	r.Register("Btn", Component{Layout: func(c *Ctx) layout.Dimensions {
		// the node's own handler must still see the click under the goto area
		b := State[widget.Bool](c, nil)
		return b.Layout(c.Gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(100, 100)}
		})
	}})
	r.Register("Wrap", Component{Children: true, Props: []Prop{{Name: "label", Type: String}}, Layout: func(c *Ctx) layout.Dimensions {
		return c.Children()[0].Widget(c.Gtx)
	}})
	f, err := dsl.Parse(`
fragment Link to="" { Wrap { Btn } }
screen "A" { Link goto="B" }
screen "B" { Btn }`)
	if err != nil {
		t.Fatal(err)
	}
	if probs := r.Validate(f); len(probs) > 0 {
		t.Fatal(probs)
	}
	s := NewSession(r)
	var went []string
	s.Goto = func(screen string) { went = append(went, screen) }
	var router input.Router
	frame := func() {
		ops := new(op.Ops)
		s.Layout(layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(200, 200))}, f.Screens[0])
		router.Frame(ops)
	}
	frame()
	at := f32.Pt(50, 50)
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at},
	)
	frame()
	if fmt.Sprint(went) != "[B]" {
		t.Fatalf("went = %v", went)
	}
	for _, e := range s.state["A"] {
		if b, ok := e.v.(*widget.Bool); ok && !b.Value {
			t.Error("the goto area swallowed the node's own click")
		}
	}
}

func TestGotoValidation(t *testing.T) {
	_, probs, err := NewRegistry().LoadSource(`screen "A" { Flex { Spacer goto="Nope" Spacer goto=1 Spacer goto="A" } }`, "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range probs {
		got = append(got, p.String())
	}
	want := `[line 1: goto must name a screen of this file, got "Nope" line 1: goto must name a screen of this file, got 1]`
	if fmt.Sprint(got) != want {
		t.Errorf("problems = %v", got)
	}
}

func TestScreenTheme(t *testing.T) {
	r := NewRegistry()
	r.Themes = map[string]Theme{"night": {Value: "night-theme"}}
	var seen []any
	r.Register("Probe", Component{Layout: func(c *Ctx) layout.Dimensions {
		v, _ := c.Lookup(ThemeKey{})
		seen = append(seen, v)
		return layout.Dimensions{}
	}})
	f, probs, err := r.LoadSource(`screen "A" theme=night { Probe } screen "B" { Probe } screen "C" theme=noon { Probe }`, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) != 1 || probs[0].String() != `line 1: screen "C" asks for theme "noon"; there are: night` {
		t.Errorf("problems = %v", probs)
	}
	s := NewSession(r)
	for _, sc := range f.Screens[:2] {
		s.Layout(layout.Context{Ops: new(op.Ops)}, sc)
	}
	if fmt.Sprint(seen) != "[night-theme <nil>]" {
		t.Errorf("seen = %v", seen)
	}
}

func TestCenterAxis(t *testing.T) {
	for src, want := range map[string]image.Point{
		`screen "A" { Center { Dot } }`:                 image.Pt(95, 45),
		`screen "A" { Center axis=horizontal { Dot } }`: image.Pt(95, 0),
		`screen "A" { Center axis=vertical { Dot } }`:   image.Pt(0, 45),
	} {
		r := NewRegistry()
		var clk widget.Clickable
		r.Register("Dot", Component{Layout: func(c *Ctx) layout.Dimensions {
			return clk.Layout(c.Gtx, func(layout.Context) layout.Dimensions { return layout.Dimensions{Size: image.Pt(10, 10)} })
		}})
		f, err := dsl.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		s := NewSession(r)
		var router input.Router
		frame := func() bool {
			ops := new(op.Ops)
			gtx := layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(200, 100))}
			clicked := clk.Clicked(gtx)
			s.Layout(gtx, f.Screens[0])
			router.Frame(ops)
			return clicked
		}
		frame()
		at := f32.Pt(float32(want.X+5), float32(want.Y+5))
		router.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at},
		)
		if !frame() {
			t.Errorf("%s: the dot is not at %v", src, want)
		}
	}
}

func TestFlexAlignWithAStretchedParent(t *testing.T) {
	r := NewRegistry()
	var clk widget.Clickable
	r.Register("Dot", Component{Layout: func(c *Ctx) layout.Dimensions {
		// like a label, it is at least as big as the minimum it is handed
		return clk.Layout(c.Gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(max(10, gtx.Constraints.Min.X), max(10, gtx.Constraints.Min.Y))}
		})
	}})
	// the outer stretch hands the inner Flex a full-width minimum, which it once passed on to the Dot
	f, err := dsl.Parse(`screen "A" { Flex align=stretch { Flex align=end { Dot } } }`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(r)
	var router input.Router
	frame := func() bool {
		ops := new(op.Ops)
		gtx := layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(200, 100))}
		clicked := clk.Clicked(gtx)
		s.Layout(gtx, f.Screens[0])
		router.Frame(ops)
		return clicked
	}
	frame()
	at := f32.Pt(5, 5)
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at},
	)
	if frame() {
		t.Error("align=end stretched the dot across from the left edge")
	}
}

func TestRulesWarnWithoutBlocking(t *testing.T) {
	r := NewRegistry()
	r.Rules = append(r.Rules, func(n *dsl.Node) []string {
		if n.Type == "Spacer" && len(n.Props) == 0 {
			return []string{"a Spacer with no size does nothing"}
		}
		return nil
	})
	src := "screen \"A\" {\n  Flex { Spacer Spacer height=4 }\n}"
	resps := mcpCall(t, r, testDB(t),
		call("create_project", map[string]any{"project": "P"}),
		call("write_item", map[string]any{"project": "P", "source": src}),
		call("validate_item", map[string]any{"project": "P", "source": src}),
		call("write_item", map[string]any{"project": "P", "source": `screen "B" { Flex { Spacer Nope } }`}),
	)[1:]
	txt, isErr := toolText(t, resps[0])
	if isErr || !strings.Contains(txt, `wrote screen "A", with design warnings`) || !strings.Contains(txt, `screen "A": line 2: warning: a Spacer with no size does nothing`) {
		t.Errorf("write: isError=%v %q", isErr, txt)
	}
	if txt, isErr := toolText(t, resps[1]); isErr || !strings.Contains(txt, "valid, with design warnings") {
		t.Errorf("validate: isError=%v %q", isErr, txt)
	}
	if txt, isErr := toolText(t, resps[2]); !isErr || !strings.Contains(txt, "not written") {
		t.Errorf("an error beside a warning must still block: %q", txt)
	}
}

func TestOverviewPlaces(t *testing.T) {
	// 1000 + gap + 1000 fits in 2400; the third wraps under the taller of the first row
	places, size := overviewPlaces([]image.Point{{1000, 500}, {1000, 700}, {3000, 100}})
	want := []image.Point{{0, 0}, {1000 + overviewGap, 0}, {0, 700 + overviewGap}}
	if fmt.Sprint(places) != fmt.Sprint(want) || size != image.Pt(3000, 700+overviewGap+100) {
		t.Errorf("places %v size %v", places, size)
	}
}

func TestMCPAssets(t *testing.T) {
	db := testDB(t)
	r := NewRegistry()
	icon := filepath.Join(t.TempDir(), "dot.svg")
	if err := os.WriteFile(icon, []byte(halfSVG), 0o644); err != nil {
		t.Fatal(err)
	}
	resps := mcpCall(t, r, db,
		call("create_project", map[string]any{"project": "P"}),
		call("add_asset", map[string]any{"project": "P", "path": icon}),
		call("add_asset", map[string]any{"project": "P", "name": "half.svg", "svg": halfSVG}),
		call("add_asset", map[string]any{"project": "P", "name": "bad.svg", "svg": "not svg"}),
		call("add_asset", map[string]any{"project": "P", "name": "../x.svg", "svg": halfSVG}),
		call("write_item", map[string]any{"project": "P", "source": `screen "A" { Image src="dot.svg" }`}),
		call("write_item", map[string]any{"project": "P", "source": `screen "B" { Image src="gone.svg" }`}),
		call("delete_asset", map[string]any{"project": "P", "name": "dot.svg"}),
		call("delete_asset", map[string]any{"project": "P", "name": "half.svg"}),
		call("list_assets", map[string]any{"project": "P"}),
	)
	wantErr := []string{"", "", "", `asset "bad.svg"`, "plain file name", "", `no asset "gone.svg"`, "still draws it", "", ""}
	for i, want := range wantErr {
		txt, isErr := toolText(t, resps[i])
		if isErr != (want != "") || !strings.Contains(txt, want) {
			t.Errorf("call %d: isError=%v %q, want error containing %q", i, isErr, txt, want)
		}
	}
	if txt, _ := toolText(t, resps[9]); !strings.HasPrefix(txt, "dot.svg (") || strings.Contains(txt, "half") {
		t.Errorf("assets = %q", txt)
	}
}

func TestOverlayPlacesItsChildrenByAlign(t *testing.T) {
	r := NewRegistry()
	var clk widget.Clickable
	r.Register("Base", Component{Layout: func(c *Ctx) layout.Dimensions { return layout.Dimensions{Size: image.Pt(100, 80)} }})
	r.Register("Dot", Component{Layout: func(c *Ctx) layout.Dimensions {
		return clk.Layout(c.Gtx, func(layout.Context) layout.Dimensions { return layout.Dimensions{Size: image.Pt(10, 10)} })
	}})
	f, err := dsl.Parse(`screen "A" { Overlay align=se { Base Dot } }`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(r)
	var router input.Router
	frame := func() bool {
		ops := new(op.Ops)
		gtx := layout.Context{Ops: ops, Source: router.Source(), Constraints: layout.Constraints{Max: image.Pt(500, 500)}}
		clicked := clk.Clicked(gtx)
		s.Layout(gtx, f.Screens[0])
		router.Frame(ops)
		return clicked
	}
	frame()
	at := f32.Pt(95, 75) // the base's bottom right corner
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at},
	)
	if !frame() {
		t.Error("align=se did not put the dot in the base's bottom right corner")
	}
}

func TestEmptyGotoIsNoLink(t *testing.T) {
	// a fragment's optional link defaults to "", and must not break its screens
	_, probs, err := NewRegistry().LoadSource(`fragment Row open="" { Box goto=$open }`+"\n"+`screen "A" { Row }`, "")
	if err != nil || len(probs) != 0 {
		t.Errorf("problems = %v, %v", probs, err)
	}
}

func TestMCPGroups(t *testing.T) {
	db := testDB(t)
	resps := mcpCall(t, NewRegistry(), db,
		call("create_project", map[string]any{"project": "P"}),
		call("write_item", map[string]any{"project": "P", "source": `fragment Gap { Spacer }`, "group": "Layout"}),
		call("write_item", map[string]any{"project": "P", "source": `fragment Gap { Spacer height=2 }`}),
		call("write_item", map[string]any{"project": "P", "source": `screen "A" { Gap }`}),
		call("group_item", map[string]any{"project": "P", "kind": "screen", "name": "A", "group": "Flow"}),
		call("group_item", map[string]any{"project": "P", "kind": "screen", "name": "A"}),
		call("read_project", map[string]any{"project": "P"}),
	)
	if txt, isErr := toolText(t, resps[5]); !isErr || !strings.Contains(txt, "group is required") {
		t.Errorf("group_item without group: %q", txt)
	}
	want := "group \"Layout\" {\n  fragment Gap { Spacer height=2 }\n}\n\ngroup \"Flow\" {\n  screen \"A\" { Gap }\n}\n"
	if txt, _ := toolText(t, resps[6]); txt != want {
		t.Errorf("read_project = %q, want %q", txt, want)
	}
}

func TestMCPFromAppPrompt(t *testing.T) {
	r := NewRegistry()
	r.Register("PrimaryButton", Component{Props: []Prop{{Name: "text", Type: String}}, Layout: func(c *Ctx) layout.Dimensions { return layout.Dimensions{} }})
	resps := mcpCall(t, r, testDB(t),
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"prompts/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"prompts/get","params":{"name":"from_app","arguments":{"project":"Shop","path":"internal/ui"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"prompts/get","params":{"name":"from_app"}}`,
		`{"jsonrpc":"2.0","id":5,"method":"prompts/get","params":{"name":"nope"}}`,
	)
	caps := resps[0]["result"].(map[string]any)["capabilities"].(map[string]any)
	if _, ok := caps["prompts"]; !ok {
		t.Error("initialize does not declare prompts")
	}
	listed := resps[1]["result"].(map[string]any)["prompts"].([]any)
	if len(listed) != 1 || listed[0].(map[string]any)["name"] != "from_app" {
		t.Fatalf("prompts = %v", listed)
	}
	text := func(resp map[string]any) string {
		msgs := resp["result"].(map[string]any)["messages"].([]any)
		return msgs[0].(map[string]any)["content"].(map[string]any)["text"].(string)
	}
	got := text(resps[2])
	for _, want := range []string{`"Shop"`, "internal/ui", "PrimaryButton", "write_item", "render_screen"} {
		if !strings.Contains(got, want) {
			t.Errorf("from_app text has no %q:\n%s", want, got)
		}
	}
	if got := text(resps[3]); !strings.Contains(got, "named after the app") {
		t.Errorf("from_app with no arguments:\n%s", got)
	}
	if resps[4]["error"].(map[string]any)["code"].(float64) != -32602 {
		t.Error("an unknown prompt should be -32602")
	}
}

func TestMCPPlaces(t *testing.T) {
	db := testDB(t)
	resps := mcpCall(t, NewRegistry(), db,
		call("create_project", map[string]any{"project": "P"}),
		call("write_item", map[string]any{"project": "P", "source": `screen "A" width=360 height=640 { Spacer }`}),
		call("write_item", map[string]any{"project": "P", "source": `screen "B" width=360 height=640 { Spacer }`}),
		call("list_places", map[string]any{"project": "P"}),
		call("place_screens", map[string]any{"project": "P", "places": map[string]any{"B": map[string]any{"x": 500, "y": -20}}}),
		call("list_places", map[string]any{"project": "P"}),
		call("place_screens", map[string]any{"project": "P", "places": map[string]any{"nope": map[string]any{"x": 1, "y": 1}}}),
		call("place_screens", map[string]any{"project": "P"}),
	)
	if txt, _ := toolText(t, resps[3]); !strings.Contains(txt, `"A" x=0 y=0 width=360 height=640 (automatic)`) {
		t.Errorf("list_places before: %q", txt)
	}
	if txt, isErr := toolText(t, resps[4]); isErr {
		t.Errorf("place_screens: %q", txt)
	}
	if txt, _ := toolText(t, resps[5]); !strings.Contains(txt, `"B" x=500 y=-20 width=360 height=640 (placed)`) {
		t.Errorf("list_places after: %q", txt)
	}
	if txt, isErr := toolText(t, resps[6]); !isErr || !strings.Contains(txt, "nope") {
		t.Errorf("placing a missing screen: %q", txt)
	}
	if txt, isErr := toolText(t, resps[7]); !isErr || !strings.Contains(txt, "places is required") {
		t.Errorf("place_screens without places: %q", txt)
	}
	if p, _ := db.Places("P"); p["B"] != [2]float32{500, -20} {
		t.Errorf("stored = %v", p)
	}
}

func TestANoteOnNoScreenIsAProblem(t *testing.T) {
	decls := []dsl.Decl{
		{Kind: dsl.ScreenDecl, Name: "A", Text: `screen "A" { Spacer }`},
		{Kind: dsl.NoteDecl, Name: "N", Text: `note "N" on="B" text="why"`},
	}
	_, probs, err := NewRegistry().LoadDecls(decls, nil)
	if err != nil || len(Errors(probs)) != 1 || !strings.Contains(probs[0].String(), `note "N"`) || !strings.Contains(probs[0].Msg, `"B"`) {
		t.Errorf("problems = %v, %v", probs, err)
	}
	decls[1].Text = `note "N" on="A" text="why"`
	if _, probs, _ := NewRegistry().LoadDecls(decls, nil); len(probs) != 0 {
		t.Errorf("a note on A: %v", probs)
	}
}

func TestMCPNotes(t *testing.T) {
	db := testDB(t)
	resps := mcpCall(t, NewRegistry(), db,
		call("create_project", map[string]any{"project": "P"}),
		call("write_item", map[string]any{"project": "P", "source": `screen "A" { Spacer }`}),
		call("write_item", map[string]any{"project": "P", "source": `note "Why" on="A" status=decided text="the user asked"`}),
		call("write_item", map[string]any{"project": "P", "source": `note "Lost" on="Nope" text="x"`}),
		call("read_item", map[string]any{"project": "P", "kind": "screen", "name": "A"}),
		call("delete_item", map[string]any{"project": "P", "kind": "screen", "name": "A"}),
		call("read_project", map[string]any{"project": "P"}),
	)
	today := time.Now().Format(time.DateOnly)
	note := `note "Why" on="A" status=decided text="the user asked" by="model" date="` + today + `"`
	if txt, isErr := toolText(t, resps[2]); isErr {
		t.Fatalf("write note: %s", txt)
	}
	if txt, isErr := toolText(t, resps[3]); !isErr || !strings.Contains(txt, `"Nope"`) {
		t.Errorf("a note on no screen: %q", txt)
	}
	if txt, _ := toolText(t, resps[4]); !strings.Contains(txt, `screen "A" { Spacer }`) || !strings.Contains(txt, note) {
		t.Errorf("read_item of the screen leaves its notes out:\n%s", txt)
	}
	if txt, isErr := toolText(t, resps[5]); isErr || !strings.Contains(txt, "deleted too: 1") {
		t.Errorf("delete the screen: %q", txt)
	}
	if txt, _ := toolText(t, resps[6]); txt != "the project is empty" {
		t.Errorf("the screen's note stayed: %q", txt)
	}
}

func TestMCPJourneys(t *testing.T) {
	resps := mcpCall(t, NewRegistry(), testDB(t),
		call("create_project", map[string]any{"project": "P"}),
		call("write_item", map[string]any{"project": "P", "source": `screen "A" { Spacer goto=back }`}),
		call("write_item", map[string]any{"project": "P", "source": `journey "J" from="A"`}),
		call("rename_item", map[string]any{"project": "P", "kind": "screen", "name": "A", "new": "Login"}),
		call("rename_item", map[string]any{"project": "P", "kind": "journey", "name": "J", "new": "Sign up"}),
		call("read_project", map[string]any{"project": "P"}),
		call("write_item", map[string]any{"project": "P", "source": `journey "Lost" from="Nope"`}),
		call("delete_item", map[string]any{"project": "P", "kind": "screen", "name": "Login"}),
		call("delete_item", map[string]any{"project": "P", "kind": "journey", "name": "Sign up"}),
	)
	for _, i := range []int{1, 2, 3, 4, 8} {
		if txt, isErr := toolText(t, resps[i]); isErr {
			t.Errorf("call %d: %s", i, txt)
		}
	}
	if txt, _ := toolText(t, resps[5]); !strings.Contains(txt, `journey "Sign up" from="Login"`) {
		t.Errorf("after the renames:\n%s", txt)
	}
	for _, i := range []int{6, 7} {
		if txt, isErr := toolText(t, resps[i]); !isErr || !strings.Contains(txt, "from must name a screen") {
			t.Errorf("call %d went through: %q", i, txt)
		}
	}
}

func TestMCPRenameItemTakesWhatPointsAtIt(t *testing.T) {
	db := testDB(t)
	resps := mcpCall(t, NewRegistry(), db,
		call("create_project", map[string]any{"project": "P"}),
		call("write_item", map[string]any{"project": "P", "source": `fragment Card { Box { Slot } }`}),
		call("write_item", map[string]any{"project": "P", "source": `screen "A" { Box goto="A" }`}),
		call("write_item", map[string]any{"project": "P", "source": `screen "C" { Card { Box goto="A" } }`}),
		call("write_item", map[string]any{"project": "P", "source": `note "N" on="A" text="why"`}),
		call("rename_item", map[string]any{"project": "P", "kind": "screen", "name": "A", "new": "Login"}),
		call("rename_item", map[string]any{"project": "P", "kind": "fragment", "name": "Card", "new": "Panel"}),
		call("read_project", map[string]any{"project": "P"}),
	)
	for _, i := range []int{5, 6} {
		if txt, isErr := toolText(t, resps[i]); isErr {
			t.Fatalf("rename %d: %s", i, txt)
		}
	}
	txt, _ := toolText(t, resps[7])
	for _, want := range []string{`screen "Login" { Box goto="Login" }`, `screen "C" { Panel { Box goto="Login" } }`, `note "N" on="Login"`, `fragment Panel`} {
		if !strings.Contains(txt, want) {
			t.Errorf("no %s in\n%s", want, txt)
		}
	}
}
