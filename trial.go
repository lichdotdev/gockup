package gockup

import (
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"gioui.org/layout"
	"gioui.org/unit"

	"github.com/lichdotdev/gockup/dsl"
)

const (
	// trialStepsShown is how many steps the path lists, the last ones.
	trialStepsShown = 8
	// trialNamesShown is how many places a finding names.
	trialNamesShown = 3
	// trialLabel is the length of a clicked thing's text in the path, in runes.
	trialLabel = 28
)

// trial is a journey being tried: the app alone in the window, answering as
// it would, and the path walked.
type trial struct {
	journey string // "" when none is
	from    string
	to      string
	// sess is the trial's own: what is typed in it starts empty and lasts
	// from a screen to the next.
	sess  *Session
	steps []trialStep
	idle  []idleClick
}

type trialStep struct {
	screen string
	// did is what was clicked on the screen to leave it, "" on the last.
	did string
	// from are the screens goto=back goes back through, the last first left.
	from []string
}

// idleClick is something clicked that did nothing.
type idleClick struct{ what, screen string }

func (t *trial) on() bool { return t.journey != "" }

func (t *trial) screen() string { return t.steps[len(t.steps)-1].screen }

// try starts the journey named name.
func (a *studio) try(name string) {
	if a.file == nil {
		return
	}
	j := a.file.Journey(name)
	if j == nil || a.file.Screen(j.From) == nil {
		return
	}
	a.dialog, a.menu, a.renaming, a.picked = "", "", "", nil
	a.trial = trial{journey: j.Name, from: j.From, to: j.To}
	a.restartTrial()
}

func (a *studio) restartTrial() {
	t := &a.trial
	t.steps, t.idle = []trialStep{{screen: t.from}}, nil
	t.sess = NewSession(a.reg)
	t.sess.SetAssets(a.assets)
	// called while a frame is laid out, with a.mu already held
	t.sess.Goto = func(screen string) {
		a.innermost()
		at := t.steps[len(t.steps)-1]
		a.walk(screen, append(slices.Clone(at.from), at.screen))
	}
	t.sess.back = func() {
		a.innermost()
		from := t.steps[len(t.steps)-1].from
		if n := len(from); n > 0 {
			a.walk(from[n-1], from[:n-1])
		}
	}
	t.sess.idle = func(n *dsl.Node) {
		if c := (idleClick{nodeText(n), t.screen()}); !slices.Contains(t.idle, c) {
			t.idle = append(t.idle, c)
			a.regen()
			a.invalidate()
		}
	}
}

// innermost takes back the step of a goto around the one running now: one
// click runs both, the outer first, and is one step.
func (a *studio) innermost() {
	if a.trial.sess.went {
		a.trialBack()
	}
}

// walk takes the trial to screen by the click that just came.
func (a *studio) walk(screen string, from []string) {
	t := &a.trial
	t.steps[len(t.steps)-1].did = nodeText(t.sess.clicked)
	t.steps = append(t.steps, trialStep{screen: screen, from: from})
	a.regen()
	a.invalidate()
}

// trialBack takes the last step back, as if it was not walked.
func (a *studio) trialBack() {
	t := &a.trial
	if n := len(t.steps); n > 1 {
		t.steps = t.steps[:n-1]
		t.steps[n-2].did = ""
	}
}

func (a *studio) trialExit() {
	if !a.trial.on() {
		return
	}
	a.selKind, a.selName = dsl.ScreenDecl, a.trial.screen()
	a.board.focus, a.trial = a.selName, trial{}
}

// keepTrying goes on with the trial over a project just loaded, or ends it
// when a screen it walked is gone.
func (a *studio) keepTrying() {
	t := &a.trial
	if !t.on() {
		return
	}
	gone := func(s trialStep) bool { return a.file.Screen(s.screen) == nil }
	switch {
	case a.file == nil || slices.ContainsFunc(t.steps, gone):
		*t = trial{}
	case t.sess.reg != a.reg:
		a.restartTrial()
	default:
		t.sess.SetAssets(a.assets)
	}
}

// nodeText is what a node says, for the path to tell what was clicked: the
// first text in it, or its component's name.
func nodeText(n *dsl.Node) string {
	var find func(n *dsl.Node) string
	find = func(n *dsl.Node) string {
		for _, name := range []string{"text", "label", "title", "name"} {
			if v, ok := n.Prop(name); ok && v.Kind == dsl.String && strings.TrimSpace(v.Str) != "" {
				return strings.Join(strings.Fields(v.Str), " ")
			}
		}
		for _, c := range n.Children {
			if s := find(c); s != "" {
				return s
			}
		}
		return ""
	}
	s := find(n)
	if s == "" {
		return n.Type
	}
	if utf8.RuneCountInString(s) > trialLabel {
		s = strings.TrimSpace(string([]rune(s)[:trialLabel])) + "…"
	}
	return s
}

// arrived reports whether the trial is where the journey ends: the screen it
// is to, or without one, a screen nothing leads out of.
func (a *studio) arrived() bool {
	t := &a.trial
	if t.to != "" {
		return t.screen() == t.to
	}
	return len(gotos(a.file.Screen(t.screen()).Root)) == 0
}

// unopened are the screens no click opens from the journey's first, of the
// pages the trial walked.
func (a *studio) unopened() []string {
	t := &a.trial
	reached := map[string]bool{t.from: true}
	for next := []string{t.from}; len(next) > 0; next = next[1:] {
		sc := a.file.Screen(next[0])
		if sc == nil {
			continue
		}
		for _, to := range gotos(sc.Root) {
			if !reached[to] {
				reached[to] = true
				next = append(next, to)
			}
		}
	}
	pages := map[string]bool{}
	for _, d := range a.decls {
		if d.Kind == dsl.ScreenDecl && slices.ContainsFunc(t.steps, func(s trialStep) bool { return s.screen == d.Name }) {
			pages[d.Group] = true
		}
	}
	var out []string
	for _, d := range a.decls {
		if d.Kind == dsl.ScreenDecl && pages[d.Group] && !reached[d.Name] {
			out = append(out, d.Name)
		}
	}
	return out
}

// someOf lists the first names, and how many more there are.
func someOf(names []string) string {
	if n := len(names) - trialNamesShown; n > 0 {
		return strings.Join(names[:trialNamesShown], ", ") + fmt.Sprintf(" and %d more", n)
	}
	return strings.Join(names, ", ")
}

// trialScreen is the window while a journey is tried: the app alone, the bar
// under it, and the path in the sidebar's place unless it is hidden.
func (a *studio) trialScreen() string {
	t := &a.trial
	left := 0
	if !a.pathHidden {
		left = a.sidebarSpan()
	}
	var b strings.Builder
	b.WriteString("screen \"trial\" { Overlay align=nw {\nBox color=\"#0e0b0a\" fill=true { Spacer }\n")
	fmt.Fprintf(&b, "Tried left=%d\n", left)
	back, path, pathBg := mutedColor, pickedText, pickedFill
	if len(t.steps) > 1 {
		back = "#dccfc7"
	}
	if a.pathHidden {
		path, pathBg = "#9c8d84", "#00000000"
		b.WriteString("Inset left=16 top=16 { Pill top=6 bottom=6 left=8 right=14 { TrialExit } }\n")
	} else {
		a.trialPath(&b)
	}
	fmt.Fprintf(&b, "Inset left=%d bottom=16 { Flex axis=vertical { Spacer weight=1\nFlex axis=horizontal { Spacer weight=1\nTrialBar name=%q back=%q path=%q pathBg=%q\nSpacer weight=1 } } }\n",
		left, t.screen(), back, path, pathBg)
	b.WriteString("} }\n")
	return b.String()
}

// trialPath writes the steps walked and, at the journey's end, how it went.
func (a *studio) trialPath(b *strings.Builder) {
	t := &a.trial
	arrived := a.arrived()
	text := "Started at " + t.from
	if arrived {
		text = "Got to " + t.screen() + " in " + plural(len(t.steps), "step")
	}
	fmt.Fprintf(b, "Sidebar width=%d {\nTrialHead title=%q text=%q\n", a.sideWidth, t.journey, text)
	first := max(0, len(t.steps)-trialStepsShown)
	if first > 0 {
		fmt.Fprintf(b, "Inset left=8 top=4 bottom=4 { Text text=%q size=12 color=\"#9c8d84\" }\n", plural(first, "step")+" before")
	}
	for i := first; i < len(t.steps); i++ {
		s := t.steps[i]
		n := strconv.Itoa(i + 1)
		switch {
		case i < len(t.steps)-1:
			fmt.Fprintf(b, "TrialStep n=%q name=%q did=%q\n", n, s.screen, "Clicked "+s.did)
		case arrived:
			fmt.Fprintf(b, "TrialHere n=%q name=%q did=\"The end\"\n", n, s.screen)
		default:
			fmt.Fprintf(b, "TrialHere n=%q name=%q did=\"You are here\"\n", n, s.screen)
		}
	}
	if arrived {
		a.trialFindings(b)
	}
	b.WriteString("}\n")
}

func (a *studio) trialFindings(b *strings.Builder) {
	b.WriteString("Inset top=12 bottom=10 { HLine }\nInset left=8 { Flex axis=vertical spacing=12 align=stretch {\nText text=\"WHAT IT SHOWED\" size=11 bold=true color=\"#80726a\"\n")
	idle := make([]string, len(a.trial.idle))
	for i, c := range a.trial.idle {
		idle[i] = c.what + " on " + c.screen
	}
	unopened := a.unopened()
	if len(idle) > 0 {
		fmt.Fprintf(b, "TrialFinding text=%q where=%q color=%q\n", plural(len(idle), "click")+" did nothing", someOf(idle), warnColor)
	}
	if len(unopened) > 0 {
		fmt.Fprintf(b, "TrialFinding text=%q where=%q color=\"#4db5ff\"\n", plural(len(unopened), "screen")+" no click opens", someOf(unopened))
	}
	if len(idle)+len(unopened) == 0 {
		fmt.Fprintf(b, "TrialFinding text=\"Every click answered\" where=\"and every screen of its pages can be reached\" color=%q\n", okColor)
	}
	b.WriteString("} }\n")
}

func (a *studio) layoutTried(c *Ctx) layout.Dimensions {
	gtx := c.Gtx
	sc := a.file.Screen(a.trial.screen())
	if sc == nil {
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y)}
	}
	return layoutAlone(gtx, a.trial.sess, sc, gtx.Dp(unit.Dp(c.Number("left"))))
}

// journeysMenu writes the project's journeys, to try one or make another.
func (a *studio) journeysMenu(b *strings.Builder) {
	b.WriteString("Flex axis=horizontal { Spacer weight=1 Inset top=56 right=10 { Surface { JourneysBox {\n")
	for _, d := range a.decls {
		if d.Kind != dsl.JourneyDecl {
			continue
		}
		ref := string(dsl.JourneyDecl) + ":" + d.Name
		if a.renaming == ref {
			fmt.Fprintf(b, "RenameRow name=%q icon=\"route.svg\" iconColor=\"#ff5f3d\" key=%q submit=%q\n", d.Name, ref, "rename-to:"+ref+groupSep)
			continue
		}
		text := ""
		if a.file != nil {
			if j := a.file.Journey(d.Name); j != nil {
				text = "Starts at " + j.From
			}
		}
		trash := mutedColor
		if a.confirm == "del:"+ref {
			text, trash = "Click again to delete", errColor
		}
		fmt.Fprintf(b, "JourneyRow name=%q text=%q open=%q rename=%q delete=%q trash=%q\n", d.Name, text, "try:"+d.Name, "journey-rename:"+ref, "del:"+ref, trash)
	}
	if a.selKind == dsl.ScreenDecl && a.selName != "" {
		fmt.Fprintf(b, "JourneyNew text=%q\n", "New journey from "+a.selName)
	} else {
		b.WriteString("Inset all=10 { Text text=\"Select a screen to start a journey from it.\" size=12 color=\"#9c8d84\" }\n")
	}
	if a.status != "" {
		fmt.Fprintf(b, "Notice text=%q color=%q textColor=%q\n", a.status, "#2e131b", errColor)
	}
	b.WriteString("} } } }\n")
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
	a.renaming = string(dsl.JourneyDecl) + ":" + name
	return nil
}
