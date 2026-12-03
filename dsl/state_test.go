package dsl

import (
	"strings"
	"testing"
)

func TestState(t *testing.T) {
	f, err := Parse(`screen "A" { state error=no step=1
state plan="Pro plan"
Flex { When error=yes step=2 { Box set="error=no" } } }`)
	if err != nil {
		t.Fatal(err)
	}
	sc := f.Screens[0]
	for name, want := range map[string]string{"error": "no", "step": "1", "plan": "Pro plan"} {
		if got, ok := sc.StateOf(name); !ok || got != want {
			t.Errorf("state %s = %q, %v; want %q", name, got, ok, want)
		}
	}
	if sc.Root.Type != "Flex" || sc.Root.Children[0].Type != WhenNode {
		t.Errorf("root = %+v", sc.Root)
	}
	for src, want := range map[string]string{
		`screen "A" { state Box }`:                     "state needs a name",
		`screen "A" { state a=1 a=2 Box }`:             `duplicate property "a"`,
		`screen "A" { state a=1 state a=2 Box }`:       `duplicate state "a"`,
		`screen "A" { state a=$b Box }`:                "must start with a value",
		`screen "A" { state a=1 }`:                     "exactly one root node",
		`fragment When { Box } screen "A" { Box }`:     "reserved",
		`fragment F set="" { Box } screen "A" { Box }`: "reserved",
	} {
		if _, err := Parse(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", src, err, want)
		}
	}
}
