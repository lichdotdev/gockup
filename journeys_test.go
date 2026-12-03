package gockup

import (
	"image"
	"slices"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/layout"

	"github.com/lichdotdev/gockup/dsl"
)

func screensOf(w way) string {
	var out []string
	for _, s := range w.steps {
		out = append(out, s.screen)
	}
	return strings.Join(out, " ")
}

func TestWayOf(t *testing.T) {
	f, err := dsl.Parse(`
screen "A" { Flex { Box goto="Long" Box goto=back Box goto="B" } }
screen "Long" { Box goto="Longer" }
screen "Longer" { Box goto="End" }
screen "B" { Flex { Box goto="A" Box goto="End" } }
screen "End" { Box }
screen "Alone" { Box }`)
	if err != nil {
		t.Fatal(err)
	}
	w := wayOf(f, &dsl.Journey{From: "A", To: "End"})
	if screensOf(w) != "A B End" || !w.ordered || w.steps[1].link != 1 || w.steps[2].link != 1 || w.steps[2].prev != 1 {
		t.Errorf("the shortest way: %+v", w)
	}
	if w := wayOf(f, &dsl.Journey{From: "A", To: ""}); screensOf(w) != "A Long B Longer End" || w.ordered {
		t.Errorf("no end: %+v", w)
	}
	if w := wayOf(f, &dsl.Journey{From: "A", To: "Alone"}); screensOf(w) != "A" || w.lost != "Alone" {
		t.Errorf("an end no click leads to: %+v", w)
	}
	w = wayOf(f, &dsl.Journey{From: "A", Via: "Longer", To: "End"})
	if screensOf(w) != "A Long Longer End" || w.steps[3].prev != 2 || w.steps[1].link != 0 {
		t.Errorf("via Longer: %+v", w)
	}
	if w := wayOf(f, &dsl.Journey{From: "A", Via: "B"}); screensOf(w) != "A B" || !w.ordered {
		t.Errorf("via B with no end: %+v", w)
	}
	if w := wayOf(f, &dsl.Journey{From: "A", Via: "Alone", To: "End"}); w.lost != "Alone" {
		t.Errorf("via a screen no click leads to: %+v", w)
	}
	if w := wayOf(f, &dsl.Journey{From: "A", To: "A"}); screensOf(w) != "A" || w.lost != "" {
		t.Errorf("to where it starts: %+v", w)
	}
}

func TestGotoAreas(t *testing.T) {
	r := NewRegistry()
	r.Register("Cell", Component{Layout: func(c *Ctx) layout.Dimensions { return layout.Dimensions{Size: image.Pt(40, 20)} }})
	f, _, err := r.LoadSource(`screen "A" width=200 height=100 { Inset left=10 top=30 { Flex axis=horizontal spacing=6 { Cell goto="A" Cell Cell goto="A" } } }`, "")
	if err != nil {
		t.Fatal(err)
	}
	got := NewSession(r).gotoAreas(f.Screens[0], 1)
	if want := []image.Rectangle{image.Rect(10, 30, 50, 50), image.Rect(102, 30, 142, 50)}; !slices.Equal(got, want) {
		t.Errorf("areas = %v, want %v", got, want)
	}
}

// hit is the middle of what does action on the board.
func (s *noteStudio) hit(action string) f32.Point {
	s.t.Helper()
	for _, h := range s.a.board.hits {
		if h.action == action {
			return layout.FPt(h.rect.Min.Add(h.rect.Max)).Mul(0.5)
		}
	}
	s.t.Fatalf("nothing on the board does %q: %v", action, s.a.board.hits)
	return f32.Point{}
}

func TestJourneyOnTheBoard(t *testing.T) {
	s := newJourneyStudio(t)
	s.act("sel:screen:Register")
	s.act("zoom-fit")
	if s.a.journeysOpen || strings.Contains(s.a.projectScreen(), "JourneysSection") {
		t.Error("the journeys are listed before they are asked for")
	}
	selected, offset := s.a.selName, s.a.board.offset
	s.click(s.hit("light:Create account"))
	if s.a.lit != "Create account" || s.a.journeysOpen || s.a.selName != selected || s.a.board.offset != offset {
		t.Fatalf("the flag: lit %q, list open %v, selected %q, board moved %v", s.a.lit, s.a.journeysOpen, s.a.selName, s.a.board.offset != offset)
	}
	for range 4 {
		s.frame()
	}
	if len(s.a.board.areas) != 2 {
		t.Errorf("%d screens measured, want Login and Register", len(s.a.board.areas))
	}
	s.a.escape()
	if s.a.lit != "" {
		t.Error("Esc left the journey lit")
	}
	s.frame()
	s.click(s.hit("journeys-on:Register"))
	if !s.a.journeysOpen || s.a.lit != "Create account" {
		t.Errorf("the route mark: list open %v, lit %q", s.a.journeysOpen, s.a.lit)
	}
	s.frame()
	s.click(s.hit("try:Create account"))
	if !s.a.trial.on() {
		t.Error("the flag's play does not try the journey")
	}
	s.frame()
}

func TestJourneysList(t *testing.T) {
	s := newJourneyStudio(t)
	s.act("sel:screen:Register")
	s.act("journeys")
	s.act("light:Create account")
	src := s.a.projectScreen()
	for _, want := range []string{`JourneyStep n="1" name="Login" did="Create an account"`, `JourneyStep n="3" name="Welcome" did=""`} {
		if !strings.Contains(src, want) {
			t.Errorf("no %s in the list", want)
		}
	}
	s.act("journey-new")
	if s.a.renaming != "journey:Journey 1" || s.a.file.Journey("Journey 1") == nil || s.a.file.Journey("Journey 1").From != "Register" {
		t.Fatalf("new: renaming %q, status %q", s.a.renaming, s.a.status)
	}
	s.act("rename-to:journey:Journey 1" + groupSep + "Sign up")
	if s.a.file.Journey("Sign up") == nil || s.a.lit != "Sign up" {
		t.Fatalf("rename: status %q, lit %q", s.a.status, s.a.lit)
	}
	s.act("del:journey:Sign up")
	if s.a.file.Journey("Sign up") == nil {
		t.Fatal("deleted at the first click")
	}
	s.act("del:journey:Sign up")
	if s.a.file.Journey("Sign up") != nil || s.a.lit != "" {
		t.Errorf("deleted: status %q, lit %q", s.a.status, s.a.lit)
	}
	s.act("journeys")
	if strings.Contains(s.a.projectScreen(), "JourneysSection") {
		t.Error("the icon does not close the list")
	}
}

func TestLightingAJourneyOfAnotherPageOpensIt(t *testing.T) {
	decls := journeyDecls()
	for i := range decls[:4] {
		decls[i].Group = "Account"
	}
	s := newNoteStudio(t, decls...)
	s.act("page-all")
	s.act("light:Create account")
	if !s.a.paged || s.a.page != "Account" || s.a.selName != "Login" {
		t.Errorf("paged %v, page %q, selected %q", s.a.paged, s.a.page, s.a.selName)
	}
}
