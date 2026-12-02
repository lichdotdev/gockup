package gockup

import (
	"strings"
	"testing"

	"github.com/lichdotdev/gockup/dsl"
)

func TestPresenting(t *testing.T) {
	s := newNoteStudio(t,
		dsl.Decl{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" width=360 height=640 { Box goto="A" { Spacer } }`},
		dsl.Decl{Kind: dsl.ScreenDecl, Name: "C", Text: `screen "C" width=360 height=640 { Spacer }`},
	)
	s.a.act("sel:screen:A")
	s.a.act("present")
	if s.a.presenting != "A" || !strings.Contains(s.a.presentScreen(), `Text text="1 / 3"`) {
		t.Fatalf("present: presenting %q", s.a.presenting)
	}
	s.a.act("present-prev")
	if s.a.presenting != "A" {
		t.Errorf("before the first: presenting %q", s.a.presenting)
	}
	s.a.act("present-next")
	s.a.act("present-next")
	s.a.act("present-next")
	if s.a.presenting != "C" {
		t.Errorf("past the last: presenting %q, want C", s.a.presenting)
	}
	// a goto in the presented screen presents its target
	s.a.act("present-prev")
	s.a.sess.Goto("A")
	if s.a.presenting != "A" {
		t.Errorf("goto from B: presenting %q, want A", s.a.presenting)
	}
	s.a.act("present-next")
	s.a.escape()
	if s.a.presenting != "" || s.a.selName != "B" {
		t.Errorf("Esc: presenting %q, selected %q; want the board, B selected", s.a.presenting, s.a.selName)
	}
	s.frame()
}
