package gockup

import (
	"fmt"
	"regexp"
	"strconv"

	"github.com/lichdotdev/gockup/dsl"
)

// copyName is the first free name for a copy of name: "Login copy", then
// "Login copy 2"; a fragment's, an identifier, "CardCopy", "CardCopy2".
func copyName(decls []dsl.Decl, kind dsl.DeclKind, name string) string {
	base := name + " copy"
	sep := " "
	if kind == dsl.FragmentDecl {
		base, sep = name+"Copy", ""
	}
	for n := 1; ; n++ {
		c := base
		if n > 1 {
			c += sep + strconv.Itoa(n)
		}
		if findDecl(decls, kind, c) < 0 {
			return c
		}
	}
}

// renamedHeader is a declaration's source under another name, the rest as it is.
func renamedHeader(d dsl.Decl, to string) string {
	if d.Kind == dsl.FragmentDecl {
		re := regexp.MustCompile(`(?m)^fragment\s+` + regexp.QuoteMeta(d.Name) + `\b`)
		return re.ReplaceAllLiteralString(d.Text, "fragment "+to)
	}
	re := regexp.MustCompile(`(?m)^screen\s+` + regexp.QuoteMeta(strconv.Quote(d.Name)))
	return re.ReplaceAllLiteralString(d.Text, "screen "+strconv.Quote(to))
}

// duplicate copies a screen or fragment right after it, the screen's frame
// beside its own when that one was placed, and selects the copy.
func (a *studio) duplicate(kind dsl.DeclKind, name string) error {
	i := findDecl(a.decls, kind, name)
	if i < 0 || kind != dsl.ScreenDecl && kind != dsl.FragmentDecl {
		return fmt.Errorf("nothing to duplicate: %s %s", kind, name)
	}
	to := copyName(a.decls, kind, name)
	dc := dsl.Decl{Kind: kind, Name: to, Text: renamedHeader(a.decls[i], to)}
	var place *[2]float32
	if p, ok := a.places[name]; ok && a.file != nil {
		if sc := a.file.Screen(name); sc != nil {
			w := float32(sc.Width)
			// a tenth of the width apart, as the board's tidy up leaves them
			place = &[2]float32{p[0] + w + w/10, p[1]}
		}
	}
	if err := a.db.Duplicate(a.project, name, dc, place); err != nil {
		return err
	}
	a.selKind, a.selName = kind, to
	return nil
}
