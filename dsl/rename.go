package dsl

import (
	"fmt"
	"slices"
	"strconv"
)

// RenameScreen renames a screen, every goto leading to it, the ones written
// as a fragment's argument that reaches a goto inside it too, the notes
// pinned to it and the journeys from it, through it and to it.
func RenameScreen(decls []Decl, old, name string) ([]Decl, error) {
	if name == "" {
		return nil, fmt.Errorf("a screen needs a name")
	}
	return renameStrings(decls, ScreenDecl, old, name, func(comp, prop string) bool {
		return prop == GotoProp || comp == "note" && prop == "on" || comp == "journey" && (prop == "from" || prop == "via" || prop == "to")
	})
}

func RenameJourney(decls []Decl, old, name string) ([]Decl, error) {
	if name == "" {
		return nil, fmt.Errorf("a journey needs a name")
	}
	return renameStrings(decls, JourneyDecl, old, name, func(string, string) bool { return false })
}

// RenameMotion renames a motion and every prop playing it (enter, loop…), the
// ones written as a fragment's argument that reaches one too.
func RenameMotion(decls []Decl, old, name string) ([]Decl, error) {
	if name == "" {
		return nil, fmt.Errorf("a motion needs a name")
	}
	return renameStrings(decls, MotionDecl, old, name, func(_, prop string) bool { return slices.Contains(MotionProps, prop) })
}

// RenameAsset renames an asset in every Image src drawing it, the ones written
// as a fragment's argument that reaches an Image's src too.
func RenameAsset(decls []Decl, old, name string) ([]Decl, error) {
	return renameStrings(decls, "", old, name, func(comp, prop string) bool { return comp == "Image" && prop == "src" })
}

// RenameFragment renames a fragment and every call of it.
func RenameFragment(decls []Decl, old, name string) ([]Decl, error) {
	if name == "" || !isIdentStart(name[0]) || slices.ContainsFunc([]byte(name), func(c byte) bool { return !isIdentStart(c) && !isDigit(c) && c != '-' }) {
		return nil, fmt.Errorf("%q is no fragment name: a letter, then letters, digits and -", name)
	}
	out := slices.Clone(decls)
	for i, d := range out {
		toks, err := lex(d.Text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.Label(), err)
		}
		var at []token
		for j, tk := range toks {
			if tk.kind == tIdent && tk.text == old && !isProp(toks, j) {
				at = append(at, tk)
			}
		}
		out[i].Text = splice(d.Text, at, name)
		if d.Kind == FragmentDecl && d.Name == old {
			out[i].Name = name
		}
	}
	return out, nil
}

// isProp reports whether toks[j] is a prop's name or its value, not a component.
func isProp(toks []token, j int) bool {
	return toks[j+1].kind == tEq || j > 0 && toks[j-1].kind == tEq
}

// written is a prop as written: the component it is on and its name, with the
// index of its value token.
type written struct {
	comp, prop string
	val        int
}

// props lists a declaration's props; a fragment's header params are on the
// fragment itself.
func props(toks []token) []written {
	var out []written
	comp := ""
	for j := 0; j < len(toks)-1; j++ {
		tk := toks[j]
		switch {
		case tk.kind == tIdent && toks[j+1].kind == tEq:
			out = append(out, written{comp, tk.text, j + 2})
			j += 2
		case tk.kind == tIdent && tk.text == "fragment" && toks[j+1].kind == tIdent:
			comp = toks[j+1].text
			j++
		case tk.kind == tIdent:
			comp = tk.text
		}
	}
	return out
}

// renameStrings rewrites every string value old to name where the prop is a
// target, or a fragment's param that reaches one; kind's declaration named old
// takes the name too.
func renameStrings(decls []Decl, kind DeclKind, old, name string, target func(comp, prop string) bool) ([]Decl, error) {
	all := make([][]token, len(decls))
	for i, d := range decls {
		toks, err := lex(d.Text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.Label(), err)
		}
		all[i] = toks
	}
	// feeds[fragment][param]: the param ends up in a target, maybe through other fragments
	feeds := map[string]map[string]bool{}
	reaches := func(comp, prop string) bool { return target(comp, prop) || feeds[comp][prop] }
	for changed := true; changed; {
		changed = false
		for i, d := range decls {
			if d.Kind != FragmentDecl {
				continue
			}
			for _, p := range props(all[i]) {
				v := all[i][p.val]
				if v.kind == tParam && p.comp != d.Name && reaches(p.comp, p.prop) && !feeds[d.Name][v.text] {
					if feeds[d.Name] == nil {
						feeds[d.Name] = map[string]bool{}
					}
					feeds[d.Name][v.text], changed = true, true
				}
			}
		}
	}
	out := slices.Clone(decls)
	for i, d := range decls {
		toks := all[i]
		var at []token
		for _, p := range props(toks) {
			if v := toks[p.val]; v.kind == tString && v.text == old && reaches(p.comp, p.prop) {
				at = append(at, v)
			}
		}
		if kind != "" && d.Kind == kind && d.Name == old {
			// the header: screen "old"
			for j, tk := range toks {
				if tk.kind == tIdent && tk.text == string(kind) && toks[j+1].kind == tString {
					at = append(at, toks[j+1])
					break
				}
			}
			out[i].Name = name
		}
		slices.SortFunc(at, func(a, b token) int { return a.off - b.off })
		out[i].Text = splice(d.Text, at, strconv.Quote(name))
	}
	return out, nil
}

// splice writes with over every token at, in source order.
func splice(src string, at []token, with string) string {
	if len(at) == 0 {
		return src
	}
	var b []byte
	last := 0
	for _, tk := range at {
		b = append(b, src[last:tk.off]...)
		b = append(b, with...)
		last = tk.end
	}
	return string(append(b, src[last:]...))
}
