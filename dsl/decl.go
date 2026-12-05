package dsl

import (
	"fmt"
	"strconv"
	"strings"
)

// DeclKind tells a fragment declaration from a screen declaration.
type DeclKind string

const (
	FragmentDecl DeclKind = "fragment"
	ScreenDecl   DeclKind = "screen"
	NoteDecl     DeclKind = "note"
	JourneyDecl  DeclKind = "journey"
	MotionDecl   DeclKind = "motion"
)

// Decl is one top-level declaration kept on its own, as a project stores it.
type Decl struct {
	Kind DeclKind
	Name string
	Text string
	// Group is the folder the declaration sits in; "" for none.
	Group string
}

// Label names the declaration in error messages.
func (d Decl) Label() string {
	if d.Kind != FragmentDecl {
		return string(d.Kind) + " " + strconv.Quote(d.Name)
	}
	return string(d.Kind) + " " + d.Name
}

// ParseDecl reads text holding exactly one declaration and no import.
func ParseDecl(text string) (Decl, error) {
	f, err := parseOne(text)
	if err != nil {
		return Decl{}, err
	}
	if len(f.Fragments) == 1 {
		return Decl{Kind: FragmentDecl, Name: f.Fragments[0].Name, Text: f.Fragments[0].Source}, nil
	}
	if len(f.Notes) == 1 {
		return Decl{Kind: NoteDecl, Name: f.Notes[0].Name, Text: f.Notes[0].Source}, nil
	}
	if len(f.Journeys) == 1 {
		return Decl{Kind: JourneyDecl, Name: f.Journeys[0].Name, Text: f.Journeys[0].Source}, nil
	}
	if len(f.Motions) == 1 {
		return Decl{Kind: MotionDecl, Name: f.Motions[0].Name, Text: f.Motions[0].Source}, nil
	}
	return Decl{Kind: ScreenDecl, Name: f.Screens[0].Name, Text: f.Screens[0].Source}, nil
}

// ParseWritten reads a screen's declaration as written, its fragment calls
// left unexpanded: the layers the sidebar shows.
func ParseWritten(text string) (*Screen, error) {
	f, err := parseOne(text)
	if err != nil {
		return nil, err
	}
	if len(f.Screens) != 1 {
		return nil, fmt.Errorf("not a screen")
	}
	return f.Screens[0], nil
}

func parseOne(text string) (*File, error) {
	f, imports, err := parseRaw(text)
	if err != nil {
		return nil, err
	}
	if len(imports) > 0 {
		return nil, &Error{imports[0].line, "a stored declaration cannot import; its project's fragments are already in scope"}
	}
	if n := len(f.Fragments) + len(f.Screens) + len(f.Notes) + len(f.Journeys) + len(f.Motions); n != 1 {
		return nil, &Error{1, fmt.Sprintf("expected exactly one fragment, screen, note, journey or motion, got %d", n)}
	}
	return f, nil
}

// ParseDecls assembles declarations stored apart into one file: every screen
// sees every fragment. Errors and nodes are labeled with their declaration.
func ParseDecls(decls []Decl) (*File, error) {
	f := &File{}
	for _, d := range decls {
		sub, err := parseOne(d.Text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.Label(), err)
		}
		label := d.Label()
		for _, fr := range sub.Fragments {
			fr.File = label
			tagFile(fr.Root, label)
			for i := range fr.Params {
				fr.Params[i].File = label
			}
		}
		for _, s := range sub.Screens {
			if f.Screen(s.Name) != nil {
				return nil, fmt.Errorf("%s: duplicate screen", label)
			}
			tagFile(s.Root, label)
		}
		for _, n := range sub.Notes {
			if f.Note(n.Name) != nil {
				return nil, fmt.Errorf("%s: duplicate note", label)
			}
		}
		for _, j := range sub.Journeys {
			if f.Journey(j.Name) != nil {
				return nil, fmt.Errorf("%s: duplicate journey", label)
			}
		}
		f.Fragments = append(f.Fragments, sub.Fragments...)
		f.Screens = append(f.Screens, sub.Screens...)
		f.Notes = append(f.Notes, sub.Notes...)
		for _, m := range sub.Motions {
			if f.Motion(m.Name) != nil {
				return nil, fmt.Errorf("%s: duplicate motion", label)
			}
		}
		f.Journeys = append(f.Journeys, sub.Journeys...)
		f.Motions = append(f.Motions, sub.Motions...)
	}
	if err := expandFile(f); err != nil {
		return nil, err
	}
	return f, nil
}

// SplitFile cuts a file into its declarations, the fragments of its imports
// included and their screens left out, as a project stores them.
func SplitFile(path string) ([]Decl, error) {
	f, err := ParseFile(path)
	if err != nil {
		return nil, err
	}
	var decls []Decl
	for _, fr := range f.Fragments {
		decls = append(decls, Decl{FragmentDecl, fr.Name, fr.Source, fr.Group})
	}
	for _, s := range f.Screens {
		decls = append(decls, Decl{ScreenDecl, s.Name, s.Source, s.Group})
	}
	for _, n := range f.Notes {
		decls = append(decls, Decl{NoteDecl, n.Name, n.Source, ""})
	}
	for _, j := range f.Journeys {
		decls = append(decls, Decl{JourneyDecl, j.Name, j.Source, ""})
	}
	for _, m := range f.Motions {
		decls = append(decls, Decl{MotionDecl, m.Name, m.Source, ""})
	}
	return decls, nil
}

// JoinDecls writes declarations back as one file, the inverse of SplitFile;
// a run of declarations of one kind in one group goes into a group block.
func JoinDecls(decls []Decl) string {
	var b strings.Builder
	for i, d := range decls {
		prev := Decl{}
		if i > 0 {
			prev = decls[i-1]
			if prev.Group != "" && (prev.Group != d.Group || prev.Kind != d.Kind) {
				b.WriteString("}\n")
			}
			b.WriteString("\n")
		}
		if d.Group == "" {
			b.WriteString(d.Text + "\n")
			continue
		}
		if i == 0 || prev.Group != d.Group || prev.Kind != d.Kind {
			fmt.Fprintf(&b, "group %s {\n", strconv.Quote(d.Group))
		}
		b.WriteString("  " + strings.ReplaceAll(d.Text, "\n", "\n  ") + "\n")
	}
	if n := len(decls); n > 0 && decls[n-1].Group != "" {
		b.WriteString("}\n")
	}
	return b.String()
}
