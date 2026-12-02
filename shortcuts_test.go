package gockup

import (
	"testing"

	"gioui.org/f32"

	"github.com/lichdotdev/gockup/dsl"
)

func TestAClickOnTheVeilOnlyClosesTheDialog(t *testing.T) {
	s := newNoteStudio(t,
		dsl.Decl{Kind: dsl.ScreenDecl, Name: "B", Text: `screen "B" { Spacer }`},
	)
	s.a.act("shortcuts")
	s.frame()
	// B's row, under the veil
	s.click(f32.Pt(60, 240))
	if s.a.dialog != "" || s.a.selName != "A" {
		t.Fatalf("dialog %q, selected %q: want the dialog closed and A still selected", s.a.dialog, s.a.selName)
	}
}
