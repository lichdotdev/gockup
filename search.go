package gockup

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

// searchPerKind bounds each kind's results, so one kind does not push the
// others out of the box.
const searchPerKind = 6

// searchHit is one result of the quick search: what it goes to, its name cut
// around the typed part, and where it lives.
type searchHit struct {
	kind             dsl.DeclKind
	name             string
	pre, match, post string
	where            string
	screen           string // a note's screen, the one it goes to
}

// searchHits finds query in the names of the screens and components and in
// the notes, names starting with it first; an empty query lists the screens.
func searchHits(decls []dsl.Decl, notes []*dsl.Note, query string) []searchHit {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []searchHit
	add := func(kind dsl.DeclKind, items []searchHit, texts []string) {
		type ranked struct {
			hit  searchHit
			rank int
		}
		var found []ranked
		for i, h := range items {
			at := strings.Index(strings.ToLower(texts[i]), q)
			if at < 0 {
				continue
			}
			t := texts[i]
			h.pre, h.match, h.post = t[:at], t[at:at+len(q)], t[at+len(q):]
			h.kind = kind
			found = append(found, ranked{h, min(at, 1)})
		}
		slices.SortStableFunc(found, func(a, b ranked) int { return a.rank - b.rank })
		for _, f := range found[:min(len(found), searchPerKind)] {
			out = append(out, f.hit)
		}
	}
	for _, kind := range []dsl.DeclKind{dsl.ScreenDecl, dsl.FragmentDecl} {
		var items []searchHit
		var texts []string
		for _, d := range decls {
			if d.Kind == kind {
				items = append(items, searchHit{name: d.Name, where: d.Group})
				texts = append(texts, d.Name)
			}
		}
		if q == "" && kind != dsl.ScreenDecl {
			continue
		}
		add(kind, items, texts)
	}
	if q != "" {
		var items []searchHit
		var texts []string
		for _, n := range notes {
			where := "on the board"
			if n.On != "" {
				where = "on " + n.On
			}
			// a note is found by its text, which is what it says
			text := strings.ReplaceAll(n.Text, "\n", " ")
			if !strings.Contains(strings.ToLower(text), q) {
				text = n.Name
			}
			items = append(items, searchHit{name: n.Name, where: where, screen: n.On})
			texts = append(texts, text)
		}
		add(dsl.NoteDecl, items, texts)
	}
	return out
}

// searchSections are the result list's headings, by kind.
var searchSections = map[dsl.DeclKind]string{dsl.ScreenDecl: "SCREENS", dsl.FragmentDecl: "COMPONENTS", dsl.NoteDecl: "NOTES"}

// searchIcons are the results' icons, by kind; a note's is the board's note tool's.
var searchIcons = map[dsl.DeclKind][2]string{
	dsl.ScreenDecl:   kindIcon[dsl.ScreenDecl],
	dsl.FragmentDecl: kindIcon[dsl.FragmentDecl],
	dsl.NoteDecl:     {"note.svg", warnColor},
}

func (a *studio) notes() []*dsl.Note {
	if a.file == nil {
		return nil
	}
	return a.file.Notes
}

// searchDialog writes the quick search over the board: the field, then the
// results by kind, the picked one filled.
func (a *studio) searchDialog(b *strings.Builder) {
	hits := searchHits(a.decls, a.notes(), a.searchQuery)
	a.searchPick = min(max(a.searchPick, 0), max(len(hits)-1, 0))
	b.WriteString("Flex axis=horizontal justify=center { Inset top=120 { Surface { SearchPalette {\n")
	if len(hits) == 0 {
		fmt.Fprintf(b, "Inset all=10 { Text text=%q size=13 color=%q }\n", "Nothing named so", mutedColor)
	}
	var kind dsl.DeclKind
	for i, h := range hits {
		if h.kind != kind {
			kind = h.kind
			fmt.Fprintf(b, "SearchSection text=%q\n", searchSections[kind])
		}
		bg, enter := "#00000000", ""
		if i == a.searchPick {
			bg, enter = "#9b8cff26", "↵"
		}
		icon := searchIcons[h.kind]
		fmt.Fprintf(b, "SearchRow icon=%q iconColor=%q pre=%q match=%q post=%q where=%q bg=%q key=%q open=%q\n",
			icon[0], icon[1], h.pre, h.match, h.post, h.where, bg, enter, fmt.Sprintf("search-go:%d", i))
	}
	b.WriteString("} } } }\n")
}

// searchGo goes to the i-th result: selects it, which centers a screen's
// frame; a note goes to its screen.
func (a *studio) searchGo(i int) {
	hits := searchHits(a.decls, a.notes(), a.searchQuery)
	a.dialog, a.searchQuery, a.searchPick = "", "", 0
	if i < 0 || i >= len(hits) {
		return
	}
	h := hits[i]
	kind, name := h.kind, h.name
	if kind == dsl.NoteDecl {
		if h.screen == "" {
			return
		}
		kind, name = dsl.ScreenDecl, h.screen
	}
	// not a second click on the row: that would rename it
	a.lastSel = ""
	a.act("sel:" + string(kind) + ":" + name)
}

type searchInputState struct {
	ed     widget.Editor
	opened int // the opening it was set up for
}

// layoutSearchInput is the quick search's field: it takes the focus when the
// search opens, and its arrows, Enter and Esc drive the results.
func (a *studio) layoutSearchInput(c *Ctx, th *material.Theme) layout.Dimensions {
	gtx, st := c.Gtx, State[searchInputState](c, nil)
	if st.opened != a.dialogOpened {
		st.opened = a.dialogOpened
		st.ed.SingleLine, st.ed.Submit = true, true
		st.ed.SetText(a.searchQuery)
		st.ed.SetCaret(utf8.RuneCountInString(a.searchQuery), 0)
		gtx.Execute(key.FocusCmd{Tag: &st.ed})
	}
	for {
		ev, ok := gtx.Event(
			key.Filter{Focus: &st.ed, Name: key.NameUpArrow},
			key.Filter{Focus: &st.ed, Name: key.NameDownArrow},
			key.Filter{Focus: &st.ed, Name: key.NameEscape},
		)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		switch e.Name {
		case key.NameUpArrow:
			a.searchPick--
		case key.NameDownArrow:
			a.searchPick++
		case key.NameEscape:
			a.act("dialog-close")
			return layout.Dimensions{}
		}
		a.regen()
		a.invalidate()
	}
	for {
		ev, ok := st.ed.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent:
			a.searchQuery, a.searchPick = st.ed.Text(), 0
			a.regen()
			a.invalidate()
		case widget.SubmitEvent:
			a.act(fmt.Sprintf("search-go:%d", a.searchPick))
			return layout.Dimensions{}
		}
	}
	e := material.Editor(th, &st.ed, "Search screens, components and notes")
	e.TextSize, e.Color, e.HintColor, e.SelectionColor = unit.Sp(15), textColor, noteMuted, noteSelect
	e.Font.Typeface = "sans-serif"
	return e.Layout(gtx)
}
