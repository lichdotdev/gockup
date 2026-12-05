package gockup

import "github.com/lichdotdev/gockup/dsl"

// change is one item the model added, edited or deleted from outside the window.
type change struct {
	verb string // "added", "edited" or "deleted"
	decl dsl.Decl
}

// toastOpen is the action of a click on the toast: selecting the item it
// names, a note's screen for a note and a journey's first; none for one deleted, a free note or a motion.
func (a *studio) toastOpen() string {
	c := a.toast[0]
	kind, name := c.decl.Kind, c.decl.Name
	if kind == dsl.MotionDecl {
		return ""
	}
	if kind == dsl.JourneyDecl && a.file != nil {
		kind, name = dsl.ScreenDecl, ""
		if j := a.file.Journey(c.decl.Name); j != nil {
			name = j.From
		}
	}
	if kind == dsl.NoteDecl && a.file != nil {
		kind, name = dsl.ScreenDecl, ""
		if n := a.file.Note(c.decl.Name); n != nil {
			name = n.On
		}
	}
	if findDecl(a.decls, kind, name) < 0 {
		return ""
	}
	return "toast-go:sel:" + string(kind) + ":" + name
}

// declChanges lists what differs from old to new: new's items added or
// edited, in its order, then old's items gone.
func declChanges(old, new []dsl.Decl) []change {
	prev := map[string]dsl.Decl{}
	for _, d := range old {
		prev[d.Label()] = d
	}
	var out []change
	kept := map[string]bool{}
	for _, d := range new {
		kept[d.Label()] = true
		p, ok := prev[d.Label()]
		switch {
		case !ok:
			out = append(out, change{"added", d})
		case p.Text != d.Text || p.Group != d.Group:
			out = append(out, change{"edited", d})
		}
	}
	for _, d := range old {
		if !kept[d.Label()] {
			out = append(out, change{"deleted", d})
		}
	}
	return out
}

// screensUsing names the screens that draw a node written in one of the
// fragments, labelled as dsl.Decl.Label, through other fragments too: an
// expanded node keeps the label of the fragment it came from.
func screensUsing(f *dsl.File, frags map[string]bool) []string {
	var out []string
	var uses func(n *dsl.Node) bool
	uses = func(n *dsl.Node) bool {
		if frags[n.File] {
			return true
		}
		for _, c := range n.Children {
			if uses(c) {
				return true
			}
		}
		return false
	}
	for _, sc := range f.Screens {
		if sc.Root != nil && uses(sc.Root) {
			out = append(out, sc.Name)
		}
	}
	return out
}
