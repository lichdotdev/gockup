package dsl

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestAMotionIsParsed(t *testing.T) {
	f, err := Parse(`
motion "Grow in" dur=300 ease=linear {
  at 0% height=0 opacity=0
  at 50% opacity=1
}
screen "A" { Flex { Spacer enter="Grow in" } }`)
	if err != nil {
		t.Fatal(err)
	}
	m := f.Motion("Grow in")
	if m == nil || m.Dur != 300*time.Millisecond || m.Ease != "linear" || len(m.Keys) != 2 || m.Keys[1].At != 0.5 {
		t.Fatalf("motion %+v", m)
	}
	if f.Screens[0].Motions["Grow in"] != m {
		t.Error("the screen does not see the file's motion")
	}
	if !strings.HasPrefix(m.Source, `motion "Grow in"`) {
		t.Errorf("source %q", m.Source)
	}
}

func TestAMotionsValuesBetweenKeyframes(t *testing.T) {
	f, err := Parse(`motion "M" ease=linear { at 0% opacity=0 height=0 at 50% opacity=1 at 100% y=10 }`)
	if err != nil {
		t.Fatal(err)
	}
	m := f.Motion("M")
	for _, c := range []struct {
		t    float64
		name string
		want float64
	}{
		{0, "opacity", 0}, {0.25, "opacity", 0.5}, {0.75, "opacity", 1},
		// height has no keyframe at 100%: it ends as it is untouched
		{0.5, "height", 0.5}, {1, "height", 1},
		// y has none at 0%: it starts untouched
		{0, "y", 0}, {0.5, "y", 5}, {1, "y", 10},
		{0.5, "scale", 1},
		// out of range is held at the ends
		{-1, "opacity", 0}, {2, "y", 10},
	} {
		if got := m.At(c.t)[c.name]; math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s at %v: %v, want %v", c.name, c.t, got, c.want)
		}
	}
	out, _ := Parse(`motion "M" ease=out { at 0% opacity=0 }`)
	if got := out.Motion("M").At(0.5)["opacity"]; got <= 0.5 {
		t.Errorf("ease out halfway at %v, want past the middle", got)
	}
}

func TestAMotionWrittenWrong(t *testing.T) {
	for src, want := range map[string]string{
		`motion "M" { }`:                                         "needs a keyframe",
		`motion "M" { at 0% }`:                                   "needs a value",
		`motion "M" { at 0% color="#fff" }`:                      "not \"color\"",
		`motion "M" { at 0% opacity=2 }`:                         "from 0 to 1",
		`motion "M" { at 0% scale=-1 }`:                          "negative",
		`motion "M" { at 50% x=1 at 10% x=2 }`:                   "in order",
		`motion "M" { at 120% x=1 }`:                             "0% to 100%",
		`motion "M" { at 40 x=1 }`:                               "0% to 100%",
		`motion "M" dur=0 { at 0% x=1 }`:                         "dur is in ms",
		`motion "M" dur=20000 { at 0% x=1 }`:                     "dur is in ms",
		`motion "M" ease=bounce { at 0% x=1 }`:                   "ease is one of",
		`motion "M" loop=yes { at 0% x=1 }`:                      "unknown motion property",
		`motion "" { at 0% x=1 }`:                                "needs a name",
		"motion \"M\" { at 0% x=1 }\nmotion \"M\" { at 0% x=1 }": "duplicate motion",
		`screen "A" { Spacer width=50% }`:                        "invalid number",
	} {
		if _, err := Parse(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", src, err, want)
		}
	}
}

func TestAMotionIsADeclaration(t *testing.T) {
	d, err := ParseDecl(`motion "Fade" { at 0% opacity=0 }`)
	if err != nil || d.Kind != MotionDecl || d.Name != "Fade" {
		t.Fatalf("%+v %v", d, err)
	}
	f, err := ParseDecls([]Decl{d, {Kind: ScreenDecl, Name: "A", Text: `screen "A" { Spacer enter="Fade" }`}})
	if err != nil || f.Screens[0].Motions["Fade"] == nil {
		t.Fatalf("%v", err)
	}
	if _, err := ParseDecls([]Decl{d, d}); err == nil || !strings.Contains(err.Error(), "duplicate motion") {
		t.Errorf("two of a name: %v", err)
	}
}

func TestRenamingAMotionTakesItsEntersAlong(t *testing.T) {
	decls := []Decl{
		{Kind: MotionDecl, Name: "Fade", Text: `motion "Fade" { at 0% opacity=0 }`},
		{Kind: FragmentDecl, Name: "Row", Text: `fragment Row anim="Fade" { Spacer enter=$anim }`},
		{Kind: ScreenDecl, Name: "A", Text: `screen "A" { Flex { Spacer enter="Fade" exit="Fade" Row anim="Fade" Label text="Fade" } }`},
	}
	out, err := RenameMotion(decls, "Fade", "Fade in")
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Name != "Fade in" || out[0].Text != `motion "Fade in" { at 0% opacity=0 }` {
		t.Errorf("motion %+v", out[0])
	}
	if want := `fragment Row anim="Fade in" { Spacer enter=$anim }`; out[1].Text != want {
		t.Errorf("fragment %q", out[1].Text)
	}
	if want := `screen "A" { Flex { Spacer enter="Fade in" exit="Fade in" Row anim="Fade in" Label text="Fade" } }`; out[2].Text != want {
		t.Errorf("screen %q", out[2].Text)
	}
}
