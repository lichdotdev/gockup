package gockup

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"strings"

	"github.com/lichdotdev/gockup/dsl"
)

// callsKept bounds the texts whose calls are remembered.
const callsKept = 10_000

// seenState is what the user has seen of the open project. What differs from
// it was changed from outside the window, with the project open or not, and
// is marked until it is seen.
type seenState struct {
	project string
	// now are the prints of the project's items, by label, and seen the ones
	// they had when the user last saw them, kept in the database.
	now, seen map[string]uint64
	// calls are the components a text calls, by the text: parsing every item
	// at every refresh would be felt.
	calls map[string][]string
}

// prints fingerprints each item, by label: what it is written with, the
// components it draws included, and the group it is in. They are kept in the
// database, so they must not change from a run to the next.
func (s *seenState) prints(decls []dsl.Decl) map[string]uint64 {
	if len(s.calls) > callsKept {
		s.calls = nil
	}
	if s.calls == nil {
		s.calls = map[string][]string{}
	}
	frags, texts := map[string]string{}, map[string]uint64{}
	for _, d := range decls {
		if d.Kind == dsl.FragmentDecl {
			frags[d.Name] = d.Text
			h := fnv.New64a()
			h.Write([]byte(d.Text))
			texts[d.Name] = h.Sum64()
		}
	}
	out := make(map[string]uint64, len(decls))
	for _, d := range decls {
		drawn := map[string]bool{}
		var draw func(text string)
		draw = func(text string) {
			for _, name := range s.callsOf(text) {
				if t, ok := frags[name]; ok && !drawn[name] {
					drawn[name] = true
					draw(t)
				}
			}
		}
		draw(d.Text)
		h := fnv.New64a()
		fmt.Fprintf(h, "%q%q", d.Text, d.Group)
		for _, name := range slices.Sorted(maps.Keys(drawn)) {
			h.Write(binary.LittleEndian.AppendUint64(nil, texts[name]))
		}
		out[d.Label()] = h.Sum64()
	}
	return out
}

// callsOf names the nodes an item is written with; none for one that does
// not parse.
func (s *seenState) callsOf(text string) []string {
	if calls, ok := s.calls[text]; ok {
		return calls
	}
	var calls []string
	var walk func(n *dsl.Node)
	walk = func(n *dsl.Node) {
		if n == nil {
			return
		}
		if !slices.Contains(calls, n.Type) {
			calls = append(calls, n.Type)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	if d, err := dsl.ParseDecl(text); err == nil {
		if f, err := dsl.ParseDecls([]dsl.Decl{d}); err == nil {
			for _, sc := range f.Screens {
				walk(sc.Root)
			}
			for _, fr := range f.Fragments {
				walk(fr.Root)
			}
		}
	}
	s.calls[text] = calls
	return calls
}

// loadSeen marks what the open project, just loaded, has that the user has
// not seen.
func (a *studio) loadSeen() {
	now := a.seen.prints(a.decls)
	seen, err := a.db.Seen(a.project)
	if err != nil {
		a.status = err.Error()
		return
	}
	a.seen.project, a.seen.now, a.seen.seen = a.project, now, seen
	if seen == nil {
		a.sawAll()
		return
	}
	a.markUnseen()
}

// sawOwnChanges takes as seen what differs from before, the prints at the
// last load: what the user just changed here.
func (a *studio) sawOwnChanges(before map[string]uint64) {
	changed := false
	for label, print := range a.seen.now {
		if before[label] != print {
			a.seen.seen[label] = print
			changed = true
		}
	}
	if changed {
		a.keepSeen()
	}
}

// sawItem takes an item as seen, as it is now.
func (a *studio) sawItem(kind dsl.DeclKind, name string) {
	label := dsl.Decl{Kind: kind, Name: name}.Label()
	if a.marked[label] {
		a.seen.seen[label] = a.seen.now[label]
		a.keepSeen()
	}
}

func (a *studio) sawAll() {
	a.seen.seen = maps.Clone(a.seen.now)
	a.keepSeen()
}

func (a *studio) keepSeen() {
	if err := a.db.SetSeen(a.seen.project, a.seen.seen); err != nil {
		a.status = err.Error()
	}
	a.markUnseen()
}

func (a *studio) markUnseen() {
	a.marked, a.outlined = map[string]bool{}, map[string]bool{}
	for _, d := range a.decls {
		if label := d.Label(); a.seen.seen[label] != a.seen.now[label] {
			a.marked[label] = true
			if d.Kind == dsl.ScreenDecl {
				a.outlined[d.Name] = true
			}
		}
	}
}

// unseenScreens counts the screens of any project the user has not seen as
// they are. A project from before this was kept starts as seen.
func (a *studio) unseenScreens(project string) (int, error) {
	decls, err := a.db.Decls(project)
	if err != nil {
		return 0, err
	}
	seen, err := a.db.Seen(project)
	if err != nil {
		return 0, err
	}
	now := a.seen.prints(decls)
	if seen == nil {
		return 0, a.db.SetSeen(project, now)
	}
	n := 0
	for _, d := range decls {
		if label := d.Label(); d.Kind == dsl.ScreenDecl && seen[label] != now[label] {
			n++
		}
	}
	return n, nil
}

// catchUp takes what was written from outside since the last look, before
// the window writes: it would pass for the user's. It reports whether there was any.
func (a *studio) catchUp() bool {
	v, err := a.db.Version()
	if err != nil || v == a.version {
		return false
	}
	a.version = v
	a.refreshFromOutside()
	return true
}

// changedPages are the pages with screens the user has not seen, and how many.
func (a *studio) changedPages() (pages []string, screens map[string]int) {
	screens = map[string]int{}
	for _, d := range a.decls {
		if d.Kind == dsl.ScreenDecl && a.outlined[d.Name] {
			screens[d.Group]++
		}
	}
	return slices.DeleteFunc(a.pages(), func(g string) bool { return screens[g] == 0 }), screens
}

// changedPagesShown is how many pages the overview's strip names.
const changedPagesShown = 4

// changedStrip writes, over the overview's cards, the pages the model changed.
func (a *studio) changedStrip(b *strings.Builder) {
	pages, screens := a.changedPages()
	if len(pages) == 0 {
		return
	}
	more := ""
	if n := len(pages) - changedPagesShown; n > 0 {
		pages, more = pages[:changedPagesShown], fmt.Sprintf("and %d more", n)
	}
	fmt.Fprintf(b, "ChangedStrip more=%q {\n", more)
	for _, g := range pages {
		fmt.Fprintf(b, "ChangedPage name=%q count=\"%d\" open=%q\n", groupTitle(g), screens[g], "page:"+g)
	}
	b.WriteString("}\n")
}
