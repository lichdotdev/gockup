package gockup

import (
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"

	"gioui.org/io/input"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"

	"github.com/lichdotdev/gockup/dsl"
)

// way is the screens a journey goes through, the first it starts at.
type way struct {
	steps []wayStep
	// ordered is a single way; a journey with no end has every screen its
	// start leads to.
	ordered bool
	// lost is the screen it is via or to that no click leads to, "" for none.
	lost string
}

type wayStep struct {
	screen string
	// prev is the step whose click opens this one and link which of that
	// screen's gotos it is, as gotoNodes lists them; -1 on the first.
	prev, link int
}

func (w way) step(screen string) int {
	return slices.IndexFunc(w.steps, func(s wayStep) bool { return s.screen == screen })
}

// wayOf finds the way of a journey: the shortest to its end, through the
// screen it is via, or every screen its start leads to when it has neither.
func wayOf(f *dsl.File, j *dsl.Journey) way {
	if j.Via == "" && j.To == "" {
		return way{steps: reachable(f, j.From)}
	}
	w := way{steps: []wayStep{{j.From, -1, -1}}, ordered: true}
	for _, to := range []string{j.Via, j.To} {
		if to == "" {
			continue
		}
		last := len(w.steps) - 1
		all := reachable(f, w.steps[last].screen)
		i := slices.IndexFunc(all, func(s wayStep) bool { return s.screen == to })
		if i < 0 {
			w.lost = to
			return w
		}
		var leg []wayStep
		for ; i > 0; i = all[i].prev {
			leg = append(leg, all[i])
		}
		slices.Reverse(leg)
		for k := range leg {
			leg[k].prev = last + k
		}
		w.steps = append(w.steps, leg...)
	}
	return w
}

// reachable are the screens from leads to, the nearest first, itself the first.
func reachable(f *dsl.File, from string) []wayStep {
	all := way{steps: []wayStep{{from, -1, -1}}}
	for i := 0; i < len(all.steps); i++ {
		sc := f.Screen(all.steps[i].screen)
		if sc == nil {
			continue
		}
		for link, next := range gotos(sc.Root) {
			if f.Screen(next) != nil && all.step(next) < 0 {
				all.steps = append(all.steps, wayStep{next, i, link})
			}
		}
	}
	return all.steps
}

// areaLabel starts the semantic labels gotoAreas finds the gotos by.
const areaLabel = "gockup goto "

// gotoAreas lays sc out, px pixels per dp, and returns where each of its
// gotos is, as gotoNodes lists them; an empty one is out of sight.
func (s *Session) gotoAreas(sc *dsl.Screen, px float32) []image.Rectangle {
	nodes := gotoNodes(sc.Root)
	s.measured = make(map[*dsl.Node]int, len(nodes))
	for i, n := range nodes {
		s.measured[n] = i
	}
	defer func() { s.measured = nil }()
	var router input.Router
	ops := new(op.Ops)
	metric := unit.Metric{PxPerDp: px, PxPerSp: px}
	s.Layout(layout.Context{
		Ops: ops, Source: router.Source(), Metric: metric,
		Constraints: layout.Exact(image.Pt(metric.Dp(unit.Dp(sc.Width)), metric.Dp(unit.Dp(sc.Height)))),
	}, sc)
	router.Frame(ops)
	return areasIn(&router, len(nodes))
}

// areasIn are where the n nodes measured in the router's last frame were laid out.
func areasIn(router *input.Router, n int) []image.Rectangle {
	areas := make([]image.Rectangle, n)
	for _, n := range router.AppendSemantics(nil) {
		if at, ok := strings.CutPrefix(n.Desc.Label, areaLabel); ok {
			if i, err := strconv.Atoi(at); err == nil {
				areas[i] = n.Desc.Bounds
			}
		}
	}
	return areas
}

// markArea labels the area of a node being measured, size big.
func markArea(ops *op.Ops, i int, size image.Point) {
	defer clip.Rect{Max: size}.Push(ops).Pop()
	semantic.LabelOp(areaLabel + strconv.Itoa(i)).Add(ops)
}

// loadJourneys finds the way of each journey of the project just loaded.
func (a *studio) loadJourneys() {
	a.ways, a.board.flags, a.board.onWay = map[string]way{}, nil, map[string]bool{}
	if a.file != nil {
		for _, j := range a.file.Journeys {
			w := wayOf(a.file, j)
			a.ways[j.Name] = w
			a.board.flags = append(a.board.flags, journeyFlag{name: j.Name, from: j.From})
			for _, s := range w.steps {
				a.board.onWay[s.screen] = true
			}
		}
	}
	if _, ok := a.ways[a.lit]; !ok {
		a.lit = ""
	}
}

// lightJourney shows a journey on the board, going to its first screen when the
// board is on others, or stops showing it.
func (a *studio) lightJourney(name string) {
	w, ok := a.ways[name]
	if !ok || a.lit == name {
		a.lit = ""
		return
	}
	a.lit, a.picked = name, nil
	from := w.steps[0].screen
	onBoard := slices.ContainsFunc(a.boardScreens(), func(sc *dsl.Screen) bool { return sc.Name == from })
	if a.selKind == dsl.ScreenDecl && onBoard {
		return
	}
	a.selKind, a.selName, a.tab, a.board.focus = dsl.ScreenDecl, from, dsl.ScreenDecl, from
	if i := findDecl(a.decls, dsl.ScreenDecl, from); i >= 0 && a.pages() != nil {
		a.enterPage(a.decls[i].Group)
	}
}

// journeysOn opens the journeys with one that goes through screen lit.
func (a *studio) journeysOn(screen string) {
	a.journeysOpen = true
	for _, f := range a.board.flags {
		if a.ways[f.name].step(screen) >= 0 {
			a.lit = f.name
			return
		}
	}
}

const (
	// journeysRoom is the most the journeys take of the sidebar, in dp, before
	// they scroll.
	journeysRoom    = 280
	journeyRowRoom  = 32
	journeyStepRoom = 24
)

// journeysSection writes the sidebar's journeys, under its tree: the lit one
// with the screens it goes through and what is clicked to leave each.
func (a *studio) journeysSection(b *strings.Builder) {
	room := 0
	var rows strings.Builder
	for _, f := range a.board.flags {
		ref := string(dsl.JourneyDecl) + ":" + f.name
		room += journeyRowRoom
		if a.renaming == ref {
			fmt.Fprintf(&rows, "RenameRow name=%q icon=\"route.svg\" iconColor=\"#ff5f3d\" key=%q submit=%q\n", f.name, ref, "rename-to:"+ref+groupSep)
			continue
		}
		if f.name != a.lit {
			fmt.Fprintf(&rows, "JourneyRow name=%q open=%q try=%q\n", f.name, "light:"+f.name, "try:"+f.name)
			continue
		}
		trash := "#9c8d84"
		if a.confirm == "del:"+ref {
			trash = errColor
		}
		fmt.Fprintf(&rows, "JourneyLitRow name=%q open=%q try=%q rename=%q delete=%q trash=%q\n",
			f.name, "light:"+f.name, "try:"+f.name, "journey-rename:"+ref, "del:"+ref, trash)
		w := a.ways[f.name]
		for i, s := range w.steps {
			n := "·"
			if w.ordered {
				n = strconv.Itoa(i + 1)
			}
			did := ""
			if w.ordered && i+1 < len(w.steps) {
				did = nodeText(gotoNodes(a.file.Screen(s.screen).Root)[w.steps[i+1].link])
			}
			fmt.Fprintf(&rows, "JourneyStep n=%q name=%q did=%q open=%q\n", n, s.screen, did, "toast-go:sel:screen:"+s.screen)
			room += journeyStepRoom
		}
		if w.lost != "" {
			fmt.Fprintf(&rows, "Inset left=30 top=4 bottom=4 { Text text=%q size=12 color=%q }\n", "No click leads to "+w.lost, warnColor)
			room += journeyStepRoom
		}
	}
	fmt.Fprintf(b, "JourneysSection count=\"%d\" {\n", len(a.board.flags))
	if room > journeysRoom {
		fmt.Fprintf(b, "Sized height=%d { Scroll axis=vertical {\n%s} }\n", journeysRoom, rows.String())
	} else {
		b.WriteString(rows.String())
	}
	if a.selKind == dsl.ScreenDecl && a.selName != "" {
		fmt.Fprintf(b, "JourneyNew text=%q\n", "New journey from "+a.selName)
	} else if len(a.board.flags) == 0 {
		b.WriteString("Inset left=10 top=4 bottom=8 { Text text=\"Select a screen to start a journey from it.\" size=12 color=\"#9c8d84\" }\n")
	}
	b.WriteString("}\n")
}

// newJourney makes a journey from the selected screen, its name to be written.
func (a *studio) newJourney() error {
	if a.selKind != dsl.ScreenDecl || a.selName == "" {
		return nil
	}
	name := ""
	for i := 1; name == "" || findDecl(a.decls, dsl.JourneyDecl, name) >= 0; i++ {
		name = fmt.Sprintf("Journey %d", i)
	}
	d := dsl.Decl{Kind: dsl.JourneyDecl, Name: name, Text: fmt.Sprintf("journey %s from=%s", strconv.Quote(name), strconv.Quote(a.selName))}
	if err := a.db.Put(a.project, "", d); err != nil {
		return err
	}
	a.lit, a.renaming = name, string(dsl.JourneyDecl)+":"+name
	return nil
}
