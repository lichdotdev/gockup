package dsl

import (
	"fmt"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	src := `// comment
screen "Login" width=400 {
  Flex axis=vertical spacing=8 {
    H4 text="Sign \"in\""
    Editor hint="E-mail"
    Button text="Go" weight=1
  }
}
screen "Empty" { Spacer }`
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Screens) != 2 {
		t.Fatalf("screens = %d", len(f.Screens))
	}
	s := f.Screens[0]
	if s.Width != 400 || s.Height != defaultHeight {
		t.Errorf("size = %dx%d", s.Width, s.Height)
	}
	root := s.Root
	if root.Type != "Flex" || len(root.Children) != 3 {
		t.Fatalf("root = %s with %d children", root.Type, len(root.Children))
	}
	if v, _ := root.Prop("axis"); v.Kind != Ident || v.Str != "vertical" {
		t.Errorf("axis = %+v", v)
	}
	if v, _ := root.Children[0].Prop("text"); v.Str != `Sign "in"` {
		t.Errorf("text = %q", v.Str)
	}
	if v, _ := root.Children[2].Prop("weight"); v.Kind != Number || v.Num != 1 {
		t.Errorf("weight = %+v", v)
	}
	if root.Children[2].Line != 6 {
		t.Errorf("line = %d", root.Children[2].Line)
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		`screen "A" { }`:                       "line 1: screen \"A\" must have exactly one root node, got 0",
		`screen "A" { A B }`:                   "line 1: screen \"A\" must have exactly one root node, got 2",
		"screen \"A\" {\n  Button text=\"x\n}": "line 2: unterminated string",
		`screen "A" { Button text= }`:          `line 1: expected value for text, got "}"`,
		`screen "A" { Button a=1 a=2 }`:        `line 1: duplicate property "a"`,
		`screen "A" { X } screen "A" { X }`:    `line 1: duplicate screen "A"`,
		`page "A" { X }`:                       `line 1: expected "screen", got "page"`,
		`screen "A" color=1 { X }`:             `line 1: unknown screen property "color"`,
		`screen "A" { X `:                      `line 1: expected component name, got ""`,
	}
	for src, want := range cases {
		_, err := Parse(src)
		if err == nil || err.Error() != want {
			t.Errorf("Parse(%q) = %v, want %s", src, err, want)
		}
	}
}

// dump prints the expanded tree compactly so expectations read like the DSL.
func dump(n *Node) string {
	var b strings.Builder
	b.WriteString(n.Type)
	for _, p := range n.Props {
		fmt.Fprintf(&b, " %s=%s", p.Name, p.Value)
	}
	if len(n.Children) > 0 {
		b.WriteString(" {")
		for _, c := range n.Children {
			b.WriteString(" " + dump(c))
		}
		b.WriteString(" }")
	}
	return b.String()
}

func TestFragments(t *testing.T) {
	src := `
screen "A" {
  Shell title="Hi" {
    Tab label="one" weight=1
    Tab
  }
}
fragment Tab label="tab" color="#888888" {
  Flex spacing=8 { Label text=$label color=$color }
}
fragment Shell title="" {
  Inset all=24 {
    Flex { Title text=$title Tab label=$title Slot Spacer }
  }
}`
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	want := `Inset all=24 { Flex { Title text="Hi" Flex spacing=8 { Label text="Hi" color="#888888" }` +
		` Flex spacing=8 weight=1 { Label text="one" color="#888888" }` +
		` Flex spacing=8 { Label text="tab" color="#888888" } Spacer } }`
	if got := dump(f.Screens[0].Root); got != want {
		t.Errorf("expanded:\n%s\nwant:\n%s", got, want)
	}
	if len(f.Fragments) != 2 {
		t.Errorf("fragments = %d", len(f.Fragments))
	}
	// the value supplied at the call carries the call's line, so type errors point there
	label := f.Screens[0].Root.Children[0].Children[2].Children[0]
	if l := label.Props[0].Line; l != 4 {
		t.Errorf("substituted prop line = %d, want 4", l)
	}
}

func TestFragmentSlotMayBeEmptyOrRepeated(t *testing.T) {
	f, err := Parse(`
fragment Twice { Flex { Slot Divider Slot } }
screen "A" { Flex { Twice { A B } Twice } }`)
	if err != nil {
		t.Fatal(err)
	}
	want := "Flex { Flex { A B Divider A B } Flex { Divider } }"
	if got := dump(f.Screens[0].Root); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestFragmentErrors(t *testing.T) {
	cases := map[string]string{
		`fragment F { A } screen "S" { F x=1 }`:                      `line 1: fragment F has no parameter "x"`,
		`fragment F { A text=$nope }`:                                `line 1: fragment F has no parameter "nope"`,
		`fragment F { A } screen "S" { F { B } }`:                    "line 1: fragment F has no Slot, so it takes no children",
		"fragment F { G }\nfragment G { F }\nscreen \"S\" { F }":     "line 2: fragment F uses itself: F → G → F",
		`screen "S" { Slot }`:                                        "line 1: Slot can only be used inside a fragment",
		`screen "S" { A text=$x }`:                                   "line 1: $x can only be used inside a fragment",
		`fragment F { A } fragment F { B }`:                          `line 1: duplicate fragment "F"`,
		`fragment Slot { A }`:                                        `line 1: "Slot" is reserved and cannot name a fragment`,
		`fragment F a=$b { A }`:                                      "line 1: default of a cannot reference another parameter",
		`fragment F weight=1 { A }`:                                  "line 1: weight is reserved and cannot be a fragment parameter",
		`fragment F { A B }`:                                         "line 1: fragment F must have exactly one root node, got 2",
		`fragment F { Slot } screen "S" { F }`:                       `line 1: screen "S" must have exactly one root node, got 0`,
		`fragment F { Flex { Slot } } screen "S" { F { Slot x=1 } }`: "line 1: Slot can only be used inside a fragment",
		`screen "S" { A x=$ }`:                                       "line 1: expected a parameter name after $",
	}
	for src, want := range cases {
		_, err := Parse(src)
		if err == nil || err.Error() != want {
			t.Errorf("Parse(%q) = %v, want %s", src, err, want)
		}
	}
}
