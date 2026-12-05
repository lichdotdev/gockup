package gockup

import (
	"encoding/base64"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/lichdotdev/gockup/dsl"
)

// walkClick is one thing the model does on a screen: a click on what says
// Text, or at X and Y, a turn of the wheel there, or a drag from there by Drag.
type walkClick struct {
	Text   string   `json:"text"`
	X      *float32 `json:"x"`
	Y      *float32 `json:"y"`
	Scroll float32  `json:"scroll"`
	Drag   *dp      `json:"drag"`
}

// dragSteps are the moves a drag of try_journey makes on its way.
const dragSteps = 4

// walker tries a journey off screen, with the events a window would send.
type walker struct {
	trial
	file   *dsl.File
	router input.Router
	now    time.Time
}

func newWalker(f *dsl.File, j *dsl.Journey, sess *Session) *walker {
	w := &walker{file: f, now: time.Now(), trial: trial{journey: j.Name, from: j.From, via: j.Via, to: j.To}}
	w.start(sess, func() *dsl.File { return w.file }, func() {})
	w.frame()
	return w
}

// frame lays out the screen the walk is on, as render_screen draws it, with
// every animation of the frame before settled.
func (w *walker) frame() {
	defer w.sess.lockLayout()()
	sc := w.file.Screen(w.screen())
	ops := new(op.Ops)
	w.now = w.now.Add(settleTime)
	metric := unit.Metric{PxPerDp: defaultRenderScale, PxPerSp: defaultRenderScale}
	w.sess.Layout(layout.Context{
		Ops: ops, Source: w.router.Source(), Now: w.now, Metric: metric,
		Constraints: layout.Exact(image.Pt(metric.Dp(unit.Dp(sc.Width)), metric.Dp(unit.Dp(sc.Height)))),
	}, sc)
	w.router.Frame(ops)
}

// do does c and tells what came of it; ok is false when there was nothing to
// click.
func (w *walker) do(c walkClick) (told string, ok bool) {
	sc := w.file.Screen(w.screen())
	at := f32.Pt(float32(sc.Width)/2, float32(sc.Height)/2)
	what := "the middle"
	switch {
	case c.X != nil && c.Y != nil:
		at = f32.Pt(*c.X, *c.Y)
		what = fmt.Sprintf("%g,%g", at.X, at.Y)
		if at.X < 0 || at.Y < 0 || at.X >= float32(sc.Width) || at.Y >= float32(sc.Height) {
			return fmt.Sprintf("%s is off the screen, %d×%d dp", what, sc.Width, sc.Height), false
		}
	case c.Text != "":
		var problem string
		if at, problem = w.find(sc, c.Text); problem != "" {
			return problem, false
		}
		what = fmt.Sprintf("%q", c.Text)
	case c.Scroll == 0:
		return "a click needs the text of what is clicked, or x and y", false
	}
	px := at.Mul(defaultRenderScale)
	if c.Scroll != 0 {
		w.send(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: px, Scroll: f32.Pt(0, c.Scroll*defaultRenderScale)})
		return fmt.Sprintf("scrolled %g at %s", c.Scroll, what), true
	}
	steps := len(w.steps)
	w.send(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: px})
	to, verb := px, "clicked "+what
	if c.Drag != nil {
		to = px.Add(f32.Pt(c.Drag.X, c.Drag.Y).Mul(defaultRenderScale))
		verb = fmt.Sprintf("dragged %s by %g,%g", what, c.Drag.X, c.Drag.Y)
		// a move with the button down is what the router makes a drag of
		for i := 1; i <= dragSteps; i++ {
			on := px.Add(to.Sub(px).Mul(float32(i) / dragSteps))
			w.send(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: on})
		}
	}
	w.send(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: to})
	answered := w.sess.hit != nil && w.sess.answers(w.sess.hitPath)
	now := w.steps[len(w.steps)-1]
	told = verb + ": "
	switch {
	case len(w.steps) == steps && answered:
		told += "it answered, on the same screen"
	case len(w.steps) == steps:
		told += "nothing happened"
	case now.screen != sc.Name:
		told += "opened " + now.screen
	case now.state != "":
		told += "the screen changed, now with " + now.state
	default:
		told += "the screen is as it starts again"
	}
	// what it opened takes the clicks only once laid out
	w.frame()
	return told, true
}

func (w *walker) send(e pointer.Event) {
	e.Time = time.Duration(w.now.UnixNano())
	w.router.Queue(e)
	w.frame()
}

// find is the middle, in dp, of what says text on sc, or why there is no one
// such place.
func (w *walker) find(sc *dsl.Screen, text string) (at f32.Point, problem string) {
	nodes := saying(sc.Root, text)
	if len(nodes) == 0 {
		return at, fmt.Sprintf("nothing on %s says %q", sc.Name, text)
	}
	w.sess.measured = make(map[*dsl.Node]int, len(nodes))
	for i, n := range nodes {
		w.sess.measured[n] = i
	}
	w.frame()
	w.sess.measured = nil
	seen := image.Rectangle{Max: image.Pt(sc.Width, sc.Height).Mul(defaultRenderScale)}
	var places []string
	for _, r := range areasIn(&w.router, len(nodes)) {
		if r = r.Intersect(seen); r.Empty() {
			continue
		}
		at = f32.Pt(float32(r.Min.X+r.Max.X), float32(r.Min.Y+r.Max.Y)).Div(2 * defaultRenderScale)
		if p := fmt.Sprintf("%g,%g", math.Round(float64(at.X)), math.Round(float64(at.Y))); !slices.Contains(places, p) {
			places = append(places, p)
		}
	}
	switch len(places) {
	case 0:
		return at, fmt.Sprintf("%q is not in sight on %s: it is further down a list to scroll, or shown only in another state", text, sc.Name)
	case 1:
		return at, ""
	}
	return at, fmt.Sprintf("%d things on %s say %q, at %s: click one by its x and y", len(places), sc.Name, text, strings.Join(places, " and "))
}

// saying are the nodes of n with text in a property, whatever the component
// calls it.
func saying(n *dsl.Node, text string) []*dsl.Node {
	plain := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	var out []*dsl.Node
	if slices.ContainsFunc(n.Props, func(p dsl.Prop) bool {
		return p.Value.Kind == dsl.String && p.Name != dsl.GotoProp && p.Name != dsl.SetProp && strings.EqualFold(plain(p.Value.Str), plain(text))
	}) {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, saying(c, text)...)
	}
	return out
}

// tryJourney walks a journey from its start with the clicks given, and tells
// the way they took and what the screen it got to looks like.
func (s *mcpServer) tryJourney(project, name string, clicks []walkClick) (toolResult, error) {
	f, _, sess, err := s.load(project)
	if err != nil {
		return toolResult{}, err
	}
	j := f.Journey(name)
	if j == nil {
		names := make([]string, len(f.Journeys))
		for i, j := range f.Journeys {
			names[i] = fmt.Sprintf("%q", j.Name)
		}
		if len(names) == 0 {
			return toolResult{}, fmt.Errorf("%s has no journeys: write one with write_item", project)
		}
		return toolResult{}, fmt.Errorf("no journey %q in %s, which has %s", name, project, strings.Join(names, ", "))
	}
	if f.Screen(j.From) == nil {
		return toolResult{}, fmt.Errorf("the journey starts at %q, which is not a screen of %s", j.From, project)
	}
	decls, err := s.db.Decls(project)
	if err != nil {
		return toolResult{}, err
	}
	w := newWalker(f, j, sess)
	var b strings.Builder
	fmt.Fprintf(&b, "%q starts at %s", j.Name, j.From)
	if j.Via != "" {
		b.WriteString(", goes through " + j.Via)
	}
	if j.To != "" {
		b.WriteString(" and is meant to get to " + j.To)
	}
	b.WriteString("\n")
	for i, c := range clicks {
		on := w.screen()
		told, ok := w.do(c)
		if ok {
			told = "on " + on + ", " + told
		}
		fmt.Fprintf(&b, "%d. %s\n", i+1, told)
		if !ok {
			if left := len(clicks) - i - 1; left > 0 {
				fmt.Fprintf(&b, "Stopped there, with %s not tried.\n", plural(left, "click"))
			}
			break
		}
	}
	w.tellEnd(&b, decls)
	sc := f.Screen(w.screen())
	img, err := sess.RenderPNG(sc, defaultRenderScale)
	if err != nil {
		return toolResult{}, err
	}
	fmt.Fprintf(&b, "The picture is %s as it is now, %d×%d dp at %d pixels per dp; x, y and scroll are in dp.", sc.Name, sc.Width, sc.Height, defaultRenderScale)
	return toolResult{Content: []content{
		{Type: "text", Text: b.String()},
		{Type: "image", Data: base64.StdEncoding.EncodeToString(img), MimeType: "image/png"},
	}}, nil
}

// tellEnd writes where the walk is and what it showed.
func (w *walker) tellEnd(b *strings.Builder, decls []dsl.Decl) {
	if len(w.idle) > 0 {
		idle := make([]string, len(w.idle))
		for i, c := range w.idle {
			idle[i] = c.what + " on " + c.screen
		}
		fmt.Fprintf(b, "Clicks that did nothing: %s.\n", strings.Join(idle, ", "))
	}
	if !w.arrived(w.file) {
		fmt.Fprintf(b, "Not there yet: on %s.\n", w.screen())
		if lost := wayOf(w.file, w.file.Journey(w.journey)).lost; lost != "" {
			fmt.Fprintf(b, "It cannot get there: no click leads to %s.\n", lost)
		}
		return
	}
	fmt.Fprintf(b, "Got to %s in %s.\n", w.screen(), plural(len(w.steps), "step"))
	if unopened := w.unopened(w.file, decls); len(unopened) > 0 {
		fmt.Fprintf(b, "Screens of its pages no click opens: %s.\n", strings.Join(unopened, ", "))
	}
}
