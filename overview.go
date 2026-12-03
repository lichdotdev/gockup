package gockup

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lichdotdev/gockup/dsl"
)

const (
	overviewTitle = "Overview"
	// overviewColumns is how many page cards a row of the overview holds.
	overviewColumns = 3
	// coverScreens is how many of a page's screens its card shows, two a row.
	coverScreens = 4
	// coverSnapWidth is how wide the overview's snapshots are rendered, in dp:
	// a card's preview in a window 1920 wide.
	coverSnapWidth = 280
	// coverRadius rounds a card's previews, in dp, as app.gockup's Cover does
	// their border.
	coverRadius = 6
)

// coverHeight is the height of a card's preview w wide, 16:10 as the desktop
// screens are; a phone's shows its top.
func coverHeight(w int) int { return w * 10 / 16 }

// pages are the groups of the screens, in order, then "" when some are in
// none; nil in a project with no groups, whose board shows every screen.
func (a *studio) pages() []string {
	var out []string
	loose := false
	for _, d := range a.decls {
		switch {
		case d.Kind != dsl.ScreenDecl:
		case d.Group == "":
			loose = true
		case !slices.Contains(out, d.Group):
			out = append(out, d.Group)
		}
	}
	if loose && out != nil {
		out = append(out, "")
	}
	return out
}

// overview reports whether the window shows the pages as cards, with nothing
// selected, instead of the board.
func (a *studio) overview() bool { return !a.paged && a.selName == "" && a.pages() != nil }

// leavePage goes back to the overview, or to the whole board in a project
// with no groups.
func (a *studio) leavePage() {
	a.paged, a.board.fit = false, true
	if a.pages() != nil {
		a.selKind, a.selName, a.picked = "", "", nil
	}
}

// thumbKey is the snapshot a preview wants: the one the board draws, or on
// the overview one of its own. Every preview on the window asks for the same
// one of a screen: two scales asked for in turn would render forever.
func (a *studio) thumbKey(sc *dsl.Screen, px float32) snapKey {
	if !a.overview() {
		return a.board.snapKey(sc, px)
	}
	want := a.board.snapKey(sc, px)
	want.scale = snapScale(min(coverSnapWidth/float32(sc.Width), liveZoom), px)
	return want
}

// overviewCards writes a card a page: its first screens, its name, how many
// screens it has and when one was last edited.
func (a *studio) overviewCards(b *strings.Builder, now time.Time) {
	pages := a.pages()
	fmt.Fprintf(b, "OverviewPage left=%d {\n", a.sidebarSpan())
	a.changedStrip(b)
	for row := 0; row < len(pages); row += overviewColumns {
		b.WriteString("Flex axis=horizontal spacing=12 {\n")
		for i := row; i < row+overviewColumns; i++ {
			if i >= len(pages) {
				// keeps the cards of a short last row as wide as the others
				b.WriteString("Spacer weight=1\n")
				continue
			}
			a.pageCard(b, pages[i], now)
		}
		b.WriteString("}\n")
	}
	b.WriteString("}\n")
}

func (a *studio) pageCard(b *strings.Builder, page string, now time.Time) {
	var names []string
	var last time.Time
	changed := 0
	for _, d := range a.decls {
		if d.Kind != dsl.ScreenDecl || d.Group != page {
			continue
		}
		names = append(names, d.Name)
		if t := a.edited[d.Name]; t.After(last) {
			last = t
		}
		if a.outlined[d.Name] {
			changed++
		}
	}
	edited, editedColor, dot, border, line := "Edited "+ago(last, now), "#80726a", "#00000000", 1, "#302824"
	if changed > 0 {
		edited, editedColor, dot, border, line = fmt.Sprintf("%d changed by the model", changed), okColor, okColor, 2, okColor
	}
	fmt.Fprintf(b, "PageCard weight=1 name=%q count=%q edited=%q editedColor=%q dot=%q border=%d line=%q open=%q {\n",
		groupTitle(page), plural(len(names), "screen"), edited, editedColor, dot, border, line, "page:"+page)
	for i := 0; i < coverScreens; i += 2 {
		b.WriteString("Flex axis=horizontal spacing=10 {\n")
		for j := i; j < i+2; j++ {
			if j < len(names) {
				fmt.Fprintf(b, "Cover name=%q weight=1\n", names[j])
			} else {
				b.WriteString("Thumb cover=true weight=1\n")
			}
		}
		b.WriteString("}\n")
	}
	b.WriteString("}\n")
}

// ago is how long before now t was, in words; a date past yesterday.
func ago(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d.Minutes()), "minute") + " ago"
	case t.Format(time.DateOnly) == now.Format(time.DateOnly):
		return plural(int(d.Hours()), "hour") + " ago"
	case t.Format(time.DateOnly) == now.AddDate(0, 0, -1).Format(time.DateOnly):
		return "yesterday"
	case t.Year() == now.Year():
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2, 2006")
}
