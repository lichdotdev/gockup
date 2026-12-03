package gockup

import (
	"fmt"
	"image"
	"maps"
	"slices"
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
	via     string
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
	// vars are the states as the step began, by screen, and state those of
	// this one that are not as it starts, "error=yes".
	vars  map[string]map[string]string
	state string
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
	a.trial = trial{journey: j.Name, from: j.From, via: j.Via, to: j.To}
	a.restartTrial()
}

func (a *studio) restartTrial() {
	sess := NewSession(a.reg)
	sess.SetAssets(a.assets)
	// called while a frame is laid out, with a.mu already held
	a.trial.start(sess, func() *dsl.File { return a.file }, func() {
		a.regen()
		a.invalidate()
	})
}

// start begins the trial at its first screen, on a new session. file is the
// project as it is now, and moved is called after each click it notes.
func (t *trial) start(sess *Session, file func() *dsl.File, moved func()) {
	t.steps, t.idle, t.sess = []trialStep{{screen: t.from}}, nil, sess
	walk := func(screen string, from []string) {
		t.walk(file(), screen, from)
		moved()
	}
	sess.Goto = func(screen string) {
		t.innermost()
		at := t.steps[len(t.steps)-1]
		walk(screen, append(slices.Clone(at.from), at.screen))
	}
	sess.back = func() {
		t.innermost()
		from := t.steps[len(t.steps)-1].from
		if n := len(from); n > 0 {
			walk(from[n-1], from[:n-1])
		}
	}
	sess.changed = func() {
		walk(t.screen(), t.steps[len(t.steps)-1].from)
	}
	sess.idle = func(n *dsl.Node) {
		if c := (idleClick{nodeText(n), t.screen()}); !slices.Contains(t.idle, c) {
			t.idle = append(t.idle, c)
			moved()
		}
	}
}

// innermost takes back the step of a goto around the one running now: one
// click runs both, the outer first, and is one step.
func (t *trial) innermost() {
	if t.sess.went {
		t.dropStep()
	}
}

// walk takes the trial to screen by the click that just came.
func (t *trial) walk(f *dsl.File, screen string, from []string) {
	t.steps[len(t.steps)-1].did = nodeText(t.sess.clicked)
	t.steps = append(t.steps, trialStep{screen: screen, from: from, vars: cloneVars(t.sess.vars), state: t.stateText(f, screen)})
}

// trialBack takes the last step back, as if it was not walked.
func (a *studio) trialBack() {
	t := &a.trial
	if len(t.steps) > 1 {
		t.dropStep()
		t.sess.vars = cloneVars(t.steps[len(t.steps)-1].vars)
	}
}

func (t *trial) dropStep() {
	n := len(t.steps)
	t.steps = t.steps[:n-1]
	t.steps[n-2].did = ""
}

func cloneVars(vars map[string]map[string]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(vars))
	for screen, v := range vars {
		out[screen] = maps.Clone(v)
	}
	return out
}

func (a *studio) stateText(screen string) string { return a.trial.stateText(a.file, screen) }

// stateText tells the states of screen that are not as it starts.
func (t *trial) stateText(f *dsl.File, screen string) string {
	sc := f.Screen(screen)
	if sc == nil {
		return ""
	}
	var out []string
	for _, p := range sc.State {
		if now := t.sess.stateNow(sc, p.Name); now != p.Value.Plain() {
			out = append(out, p.Name+"="+now)
		}
	}
	return strings.Join(out, ", ")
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

func (a *studio) arrived() bool { return a.trial.arrived(a.file) }

// arrived reports whether the trial is where the journey ends: the screen it
// is to, or without one, a screen nothing leads out of, once through the
// screen it is via.
func (t *trial) arrived(f *dsl.File) bool {
	if t.via != "" && !slices.ContainsFunc(t.steps, func(s trialStep) bool { return s.screen == t.via }) {
		return false
	}
	if t.to != "" {
		return t.screen() == t.to
	}
	return len(gotos(f.Screen(t.screen()).Root)) == 0
}

func (a *studio) unopened() []string { return a.trial.unopened(a.file, a.decls) }

// unopened are the screens no click opens from the journey's first, of the
// pages the trial walked.
func (t *trial) unopened(f *dsl.File, decls []dsl.Decl) []string {
	reached := way{steps: reachable(f, t.from)}
	pages := map[string]bool{}
	for _, d := range decls {
		if d.Kind == dsl.ScreenDecl && slices.ContainsFunc(t.steps, func(s trialStep) bool { return s.screen == d.Name }) {
			pages[d.Group] = true
		}
	}
	var out []string
	for _, d := range decls {
		if d.Kind == dsl.ScreenDecl && pages[d.Group] && reached.step(d.Name) < 0 {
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
	fmt.Fprintf(&b, "Inset left=%d bottom=16 { Flex axis=vertical { Spacer weight=1\nFlex axis=horizontal { Spacer weight=1\nTrialBar name=%q state=%q back=%q path=%q pathBg=%q\nSpacer weight=1 } } }\n",
		left, t.screen(), t.steps[len(t.steps)-1].state, back, path, pathBg)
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
		row, did := "TrialHere", "You are here"
		switch {
		case i < len(t.steps)-1:
			row, did = "TrialStep", "Clicked "+s.did
		case arrived:
			did = "The end"
		}
		if s.state != "" {
			did = "With " + s.state + ": " + strings.ToLower(did[:1]) + did[1:]
		}
		fmt.Fprintf(b, "%s n=\"%d\" name=%q did=%q\n", row, i+1, s.screen, did)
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
