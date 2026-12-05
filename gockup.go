// Package gockup renders mockups written in the .gockup DSL with the real Gio
// components of a design system registered by the user.
package gockup

import (
	"fmt"
	"image"
	"image/color"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/lichdotdev/gockup/dsl"
)

type PropType int

const (
	String PropType = iota
	Number
	Bool
	Enum
	Color
)

func (t PropType) String() string {
	return [...]string{"string", "number", "bool", "enum", "color"}[t]
}

type Prop struct {
	Name string
	Type PropType
	// Enum lists the accepted identifiers when Type is Enum; the first one is the default.
	Enum    []string
	Default any
	Doc     string
	// Check, when set, vets a string value the type alone cannot, such as an
	// icon name; it returns the problem or "".
	Check func(string) string
}

type Component struct {
	Doc      string
	Props    []Prop
	Children bool
	Layout   func(c *Ctx) layout.Dimensions
}

func (c *Component) prop(name string) *Prop {
	for i := range c.Props {
		if c.Props[i].Name == name {
			return &c.Props[i]
		}
	}
	return nil
}

const (
	WeightProp = dsl.WeightProp
	GotoProp   = dsl.GotoProp
)

type Registry struct {
	// Background is painted under every screen; a design system whose
	// widgets composite onto their surface sets it to its own ground.
	Background color.NRGBA
	// Themes are the looks a screen can ask for with theme=name.
	Themes map[string]Theme
	// Settle is real time a render waits, laying the screen out again, for
	// work widgets do in the background (a code view's highlighting) to land
	// in the frame it keeps; 0 for none.
	Settle time.Duration
	// Rules are the design system's conventions, checked on every node of
	// the expanded tree; a breach is a warning and never stops a write.
	Rules []Rule

	comps map[string]*Component
	src   *sourceWatch
}

// Theme is a named look: the screen's ground, and a value handed to every node
// under ThemeKey (a design system's theme object, say).
type Theme struct {
	Background color.NRGBA
	Value      any
}

// ThemeKey is the Lookup key of the screen's Theme.Value.
type ThemeKey struct{}

var defaultBackground = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}

func NewRegistry() *Registry {
	r := &Registry{Background: defaultBackground, comps: map[string]*Component{}}
	registerBuiltins(r)
	return r
}

func (r *Registry) Register(name string, c Component) {
	if _, dup := r.comps[name]; dup {
		panic(fmt.Sprintf("gockup: component %q registered twice", name))
	}
	if c.Layout == nil {
		panic(fmt.Sprintf("gockup: component %q has no Layout", name))
	}
	for _, p := range c.Props {
		if dsl.IsUniversal(p.Name) {
			panic(fmt.Sprintf("gockup: component %q declares %q, which every node already takes", name, p.Name))
		}
	}
	r.comps[name] = &c
}

func (r *Registry) themeNames() string {
	if len(r.Themes) == 0 {
		return "none"
	}
	names := make([]string, 0, len(r.Themes))
	for n := range r.Themes {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.comps))
	for n := range r.comps {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Describe renders the component catalog in a format meant for the model.
func (r *Registry) Describe() string {
	var b strings.Builder
	if len(r.Themes) > 0 {
		fmt.Fprintf(&b, "Themes (screen theme=…): %s\n\n", r.themeNames())
	}
	for _, name := range r.Names() {
		c := r.comps[name]
		fmt.Fprintf(&b, "%s", name)
		if c.Children {
			b.WriteString(" { children }")
		}
		if c.Doc != "" {
			fmt.Fprintf(&b, " — %s", c.Doc)
		}
		b.WriteString("\n")
		for _, p := range c.Props {
			typ := p.Type.String()
			if p.Type == Enum {
				typ = strings.Join(p.Enum, "|")
			}
			fmt.Fprintf(&b, "  %s: %s", p.Name, typ)
			if p.Default != nil {
				fmt.Fprintf(&b, " = %v", p.Default)
			}
			if p.Doc != "" {
				fmt.Fprintf(&b, " — %s", p.Doc)
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

type Problem struct {
	Line int
	Msg  string
	// File is the imported file the problem is in; "" for the file checked.
	File string
	// Warning marks a design rule's breach: reported, but the mockup is valid.
	Warning bool
}

func (p Problem) String() string {
	msg := p.Msg
	if p.Warning {
		msg = "warning: " + msg
	}
	if p.File != "" {
		return fmt.Sprintf("%s: line %d: %s", p.File, p.Line, msg)
	}
	return fmt.Sprintf("line %d: %s", p.Line, msg)
}

// Rule checks one node against a design-system convention and returns a
// message per breach.
type Rule func(n *dsl.Node) []string

// Errors drops the warnings.
func Errors(probs []Problem) []Problem {
	var errs []Problem
	for _, p := range probs {
		if !p.Warning {
			errs = append(errs, p)
		}
	}
	return errs
}

func (r *Registry) Validate(f *dsl.File) []Problem {
	var probs []Problem
	var on *dsl.Screen
	// ids are the screen's nodes by their id
	var ids map[string]*dsl.Node
	var walk func(n *dsl.Node)
	walk = func(n *dsl.Node) {
		if n.Type == dsl.WhenNode {
			probs = append(probs, checkWhen(on, n)...)
			for _, ch := range n.Children {
				walk(ch)
			}
			return
		}
		c, ok := r.comps[n.Type]
		if !ok {
			probs = append(probs, Problem{Line: n.Line, Msg: fmt.Sprintf("unknown component %q", n.Type), File: n.File})
		}
		for _, p := range n.Props {
			if p.Name == WeightProp {
				if p.Value.Kind != dsl.Number || p.Value.Num < 0 {
					probs = append(probs, Problem{Line: p.Line, Msg: "weight must be a non-negative number", File: p.File})
				}
				continue
			}
			if p.Name == GotoProp {
				// "" is no link: the default of a fragment's optional one
				if !dsl.IsBack(p.Value) && (p.Value.Kind != dsl.String || p.Value.Str != "" && f.Screen(p.Value.Str) == nil) {
					probs = append(probs, Problem{Line: p.Line, Msg: fmt.Sprintf("goto must name a screen of this file, got %s", p.Value), File: p.File})
				}
				continue
			}
			if p.Name == dsl.SetProp {
				if msg := checkSet(on, p); msg != "" {
					probs = append(probs, Problem{Line: p.Line, Msg: msg, File: p.File})
				}
				continue
			}
			if slices.Contains(dsl.MotionProps, p.Name) {
				msg := checkMotion(f, n, p)
				if _, ok := n.Prop(dsl.FollowIdProp); p.Name == dsl.FollowProp && !ok && msg == "" {
					msg = "follow needs the id of what it goes with, followId=\"feed\" for a Scroll id=\"feed\""
				}
				if msg != "" {
					probs = append(probs, Problem{Line: p.Line, Msg: msg, File: p.File})
				}
				continue
			}
			if p.Name == dsl.IdProp {
				continue // collectIds
			}
			if p.Name == dsl.DragProp || p.Name == dsl.DropAtProp || p.Name == dsl.DropProp {
				if msg := checkDrag(on, n, p); msg != "" {
					probs = append(probs, Problem{Line: p.Line, Msg: msg, File: p.File})
				}
				continue
			}
			if p.Name == dsl.FollowIdProp {
				if msg := checkFollow(n, p, ids); msg != "" {
					probs = append(probs, Problem{Line: p.Line, Msg: msg, File: p.File})
				}
				continue
			}
			if p.Name == dsl.SetAfterProp {
				msg := checkSet(on, p)
				if _, ok := n.Prop(dsl.EnterProp); !ok {
					msg = "setAfter goes with an enter: it gives the state its value once the motion ends"
				}
				if msg != "" {
					probs = append(probs, Problem{Line: p.Line, Msg: msg, File: p.File})
				}
				continue
			}
			if !ok {
				continue
			}
			spec := c.prop(p.Name)
			if spec == nil {
				probs = append(probs, Problem{Line: p.Line, Msg: fmt.Sprintf("%s has no property %q", n.Type, p.Name), File: p.File})
				continue
			}
			if msg := checkValue(spec, p.Value); msg != "" {
				probs = append(probs, Problem{Line: p.Line, Msg: fmt.Sprintf("%s.%s: %s", n.Type, p.Name, msg), File: p.File})
			}
		}
		for _, rule := range r.Rules {
			for _, msg := range rule(n) {
				probs = append(probs, Problem{Line: n.Line, Msg: msg, File: n.File, Warning: true})
			}
		}
		if ok && !c.Children && len(n.Children) > 0 {
			probs = append(probs, Problem{Line: n.Line, Msg: fmt.Sprintf("%s does not accept children", n.Type), File: n.File})
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	for _, s := range f.Screens {
		if _, ok := r.Themes[s.Theme]; s.Theme != "" && !ok {
			probs = append(probs, Problem{Line: s.Line, Msg: fmt.Sprintf("screen %q asks for theme %q; there are: %s", s.Name, s.Theme, r.themeNames())})
		}
	}
	for _, fr := range f.Fragments {
		if _, ok := r.comps[fr.Name]; ok {
			probs = append(probs, Problem{Line: fr.Line, Msg: fmt.Sprintf("fragment %s hides the component of the same name", fr.Name), File: fr.File})
		}
	}
	for _, s := range f.Screens {
		on, ids = s, map[string]*dsl.Node{}
		probs = append(probs, collectIds(s.Root, ids)...)
		if s.Root.Type == dsl.WhenNode {
			probs = append(probs, Problem{Line: s.Root.Line, Msg: fmt.Sprintf("screen %q cannot be a When: put it inside a layout", s.Name), File: s.Root.File})
		}
		walk(s.Root)
	}
	for _, n := range f.Notes {
		if n.On != "" && f.Screen(n.On) == nil {
			label := dsl.Decl{Kind: dsl.NoteDecl, Name: n.Name}.Label()
			probs = append(probs, Problem{Line: n.Line, Msg: fmt.Sprintf("on must name a screen of this project, got %q", n.On), File: label})
		}
	}
	for _, j := range f.Journeys {
		for _, end := range [][2]string{{"from", j.From}, {"via", j.Via}, {"to", j.To}} {
			if end[1] != "" && f.Screen(end[1]) == nil {
				label := dsl.Decl{Kind: dsl.JourneyDecl, Name: j.Name}.Label()
				probs = append(probs, Problem{Line: j.Line, Msg: fmt.Sprintf("%s must name a screen of this project, got %q", end[0], end[1]), File: label})
			}
		}
	}
	return probs
}

func checkWhen(on *dsl.Screen, n *dsl.Node) []Problem {
	var probs []Problem
	if len(n.Props) == 0 {
		probs = append(probs, Problem{Line: n.Line, Msg: "When needs a state and its value: When error=yes", File: n.File})
	}
	for _, p := range n.Props {
		if dsl.IsUniversal(p.Name) {
			probs = append(probs, Problem{Line: p.Line, Msg: p.Name + " goes on what is inside a When, not on it", File: p.File})
		} else if _, ok := on.StateOf(p.Name); !ok {
			probs = append(probs, Problem{Line: p.Line, Msg: noState(on, p.Name), File: p.File})
		}
	}
	return probs
}

// checkSet vets a set, or a setAfter: one of the screen's states and its value.
func checkSet(on *dsl.Screen, p dsl.Prop) string {
	v := p.Value
	if v.Kind == dsl.String && v.Str == "" {
		return "" // the default of a fragment's optional one
	}
	name, _, ok := dsl.ParseSet(v.Str)
	if v.Kind != dsl.String || !ok {
		return fmt.Sprintf("%s must be a state and its value, \"error=yes\", got %s", p.Name, v)
	}
	if _, ok := on.StateOf(name); !ok {
		return noState(on, name)
	}
	return ""
}

func noState(on *dsl.Screen, name string) string {
	return fmt.Sprintf("screen %q has no state %q: declare it first in its body, state %s=no", on.Name, name, name)
}

func checkValue(spec *Prop, v dsl.Value) string {
	switch spec.Type {
	case String:
		if v.Kind != dsl.String {
			return "expected a string"
		}
		if spec.Check != nil {
			return spec.Check(v.Str)
		}
	case Number:
		if v.Kind != dsl.Number {
			return "expected a number"
		}
	case Bool:
		if v.Kind != dsl.Ident || v.Str != "true" && v.Str != "false" {
			return "expected true or false"
		}
	case Enum:
		if v.Kind != dsl.Ident || !contains(spec.Enum, v.Str) {
			return "expected one of " + strings.Join(spec.Enum, ", ")
		}
	case Color:
		if _, ok := parseColor(v); !ok {
			return `expected a color like "#rrggbb" or "#rrggbbaa"`
		}
	}
	return ""
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func parseColor(v dsl.Value) (color.NRGBA, bool) {
	s := v.Str
	if v.Kind != dsl.String || len(s) != 7 && len(s) != 9 || s[0] != '#' {
		return color.NRGBA{}, false
	}
	n, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return color.NRGBA{}, false
	}
	if len(s) == 7 {
		n = n<<8 | 0xff
	}
	return color.NRGBA{R: uint8(n >> 24), G: uint8(n >> 16), B: uint8(n >> 8), A: uint8(n)}, true
}

// Session lays out mockups and keeps widget state (clicks, editor text,
// toggles) alive across frames and across reloads of the same file.
type Session struct {
	// Goto, when set, makes nodes with goto="Screen" clickable and is called
	// with the screen to open; the preview sets it, offscreen renders do not.
	Goto func(screen string)
	// back does the same for goto=back; without it one does nothing.
	back func()
	// idle, when set, is called with what a click landed on and did nothing.
	idle func(n *dsl.Node)
	// changed, when set, makes the nodes with a set change the screen's states,
	// and is called after a click that did and opened no screen.
	changed func()
	// vars are the states changed, by screen; the others are as declared.
	vars map[string]map[string]string
	// screen is the one being laid out, and hidden the paths of its Whens not shown.
	screen *dsl.Screen
	hidden []string
	// clicked is the node whose goto or set runs. This frame, acted tells one
	// did, wrote that a set changed a state, went that a goto already ran, and
	// hit is the leaf a click landed on, with its path.
	clicked *dsl.Node
	// measured are the gotos gotoAreas is after, by node.
	measured map[*dsl.Node]int
	acted    bool
	wrote    bool
	went     bool
	hit      *dsl.Node
	hitPath  string

	reg   *Registry
	state map[string]map[string]*stateEntry // by screen, then by node path and state type
	// layoutMu, when set, is held while an off-screen render lays the screen
	// out: the design system's widgets (a theme's text shaper) are shared with
	// a window laying out on another goroutine.
	layoutMu sync.Locker
	// assets are what Image draws, by name; rasters caches them drawn at a size.
	assets  map[string][]byte
	rasters map[rasterKey]*image.RGBA
	// imageOps keep one handle per raster: a new one each frame made the GPU
	// upload the image again each frame
	imageOps map[rasterKey]paint.ImageOp
	// naturals are the assets' own sizes; parsing an SVG for it each frame
	// took most of a snapshot's time
	naturals map[string][2]float32
	// highlight is the layer outlined where it is drawn
	highlight layerRef
	cur       map[string]*stateEntry
	frame     uint64
	// passes is the frame each screen was last laid out in, by name;
	// lastPass the one before the screen being laid out now.
	passes   map[string]uint64
	lastPass uint64
	// appeared is when each node with a motion appeared, by screen and path.
	appeared map[string]*appearance
	// still draws loops at their start: a snapshot is of the screen at rest.
	still bool
	// pointing, when set, is where a render puts the pointer.
	pointing *pointing
	// driven is how far each node with an id has gone, by screen and id.
	driven map[string]float64
}

type stateEntry struct {
	v any
	// props are the node's properties when v was seeded; editing them re-seeds v.
	props string
	frame uint64
}

func NewSession(r *Registry) *Session {
	s := &Session{reg: r, state: map[string]map[string]*stateEntry{}, passes: map[string]uint64{}}
	s.SetAssets(nil)
	return s
}

func (s *Session) Layout(gtx layout.Context, sc *dsl.Screen) layout.Dimensions {
	s.frame++
	s.lastPass = s.passes[sc.Name]
	s.passes[sc.Name] = s.frame
	if s.state[sc.Name] == nil {
		s.state[sc.Name] = map[string]*stateEntry{}
	}
	s.cur = s.state[sc.Name]
	bg, env := s.reg.Background, (*envEntry)(nil)
	if th, ok := s.reg.Themes[sc.Theme]; ok {
		bg, env = th.Background, &envEntry{key: ThemeKey{}, val: th.Value}
	}
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: gtx.Constraints.Max}.Op())
	s.screen, s.hidden = sc, s.hidden[:0]
	s.acted, s.wrote, s.went, s.hit = false, false, false, nil
	dims := s.layoutNode(gtx, sc.Root, sc.Root.Type, env)
	if s.hit != nil && !s.acted && !s.answers(s.hitPath) {
		s.idle(s.hit)
	}
	if s.wrote && !s.went {
		s.changed()
	}
	// shortcut: state not requested this frame is dropped, so an adapter that
	// skips laying out a child loses its state; track liveness per subtree if
	// virtualized layouts appear. A When's comes back with what was typed in it.
	for k, e := range s.cur {
		if e.frame != s.frame && !slices.ContainsFunc(s.hidden, func(p string) bool { return strings.HasPrefix(k, p) }) {
			delete(s.cur, k)
		}
	}
	return dims
}

func (s *Session) layoutNode(gtx layout.Context, n *dsl.Node, path string, env *envEntry) layout.Dimensions {
	if _, drag := n.Prop(dsl.DragProp); !drag && !slices.ContainsFunc(dsl.MotionProps, func(p string) bool { return s.motionOf(n, p) != nil }) {
		return s.layoutStill(gtx, n, path, env)
	}
	a := s.appear(gtx.Now, path)
	moving := func(gtx layout.Context) layout.Dimensions { return s.layoutMoving(gtx, n, path, env, a) }
	if enter := s.motionOf(n, dsl.EnterProp); enter != nil {
		return s.play(gtx, n, enter, a, moving)
	}
	return moving(gtx)
}

func (s *Session) layoutStill(gtx layout.Context, n *dsl.Node, path string, env *envEntry) layout.Dimensions {
	c, ok := s.reg.comps[n.Type]
	if !ok {
		return errorBox(gtx, fmt.Sprintf("unknown component %q", n.Type))
	}
	ctx := &Ctx{Gtx: gtx, node: n, comp: c, path: path, sess: s, env: env}
	var dims layout.Dimensions
	if click := s.clickOf(n); click != nil {
		dims = s.layoutClick(ctx, click)
	} else {
		dims = c.Layout(ctx)
	}
	if i, ok := s.measured[n]; ok {
		markArea(gtx.Ops, i, dims.Size)
	}
	if s.idle != nil && len(n.Children) == 0 && n.Type != "Spacer" && n.Type != "Box" {
		s.watchClicks(ctx, dims.Size)
	}
	if h := s.highlight; h.off > 0 && n.WrittenAt(h.file, h.off) {
		w := gtx.Dp(2)
		r := image.Rectangle{Max: dims.Size}
		paint.FillShape(gtx.Ops, highlightColor, clip.Stroke{Path: clip.Rect(r.Inset(w / 2)).Path(), Width: float32(w)}.Op())
	}
	return dims
}

// layerRef is a node as written: its declaration's label and its offset in
// the declaration's text; off 0 is none.
type layerRef struct {
	file string
	off  int
}

// highlightColor outlines the layer picked in the sidebar on its frame.
var highlightColor = color.NRGBA{R: 0xff, G: 0x5f, B: 0x3d, A: 0xff}

type gotoClick struct{ pressed bool }

// clickOf is what a click on n does, its set before its goto; nil for nothing.
func (s *Session) clickOf(n *dsl.Node) func() {
	var open func()
	if v, ok := n.Prop(GotoProp); ok && v.Kind == dsl.String && v.Str != "" && s.Goto != nil {
		open = func() { s.replay(); s.Goto(v.Str) }
	} else if dsl.IsBack(v) && s.back != nil {
		open = func() { s.replay(); s.back() }
	}
	set, _ := n.Prop(dsl.SetProp)
	name, value, ok := dsl.ParseSet(set.Str)
	if !ok || s.changed == nil {
		if open == nil {
			return nil
		}
		return func() { open(); s.went = true }
	}
	return func() {
		s.setState(name, value)
		if open != nil {
			open()
			s.went = true
		}
	}
}

func (s *Session) setState(name, value string) {
	if s.stateNow(s.screen, name) == value {
		return
	}
	if s.vars == nil {
		s.vars = map[string]map[string]string{}
	}
	if s.vars[s.screen.Name] == nil {
		s.vars[s.screen.Name] = map[string]string{}
	}
	s.vars[s.screen.Name][name] = value
	s.wrote = true
}

func (s *Session) stateNow(sc *dsl.Screen, name string) string {
	if v, ok := s.vars[sc.Name][name]; ok {
		return v
	}
	v, _ := sc.StateOf(name)
	return v
}

// shows reports whether a When's states have its values.
func (s *Session) shows(when *dsl.Node) bool {
	return !slices.ContainsFunc(when.Props, func(p dsl.Prop) bool { return s.stateNow(s.screen, p.Name) != p.Value.Plain() })
}

// watchClick tells the clicks on a leaf, which its own handlers get too.
type watchClick struct{ pressed bool }

// watchClicks notes a click on the node just laid out, size big: the last one
// noted is the one on top.
func (s *Session) watchClicks(c *Ctx, size image.Point) {
	click := State[watchClick](c, nil)
	for {
		ev, ok := c.Gtx.Event(pointer.Filter{Target: click, Kinds: pointer.Press | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		switch e, _ := ev.(pointer.Event); e.Kind {
		case pointer.Press:
			click.pressed = e.Source != pointer.Mouse || e.Buttons.Contain(pointer.ButtonPrimary)
		case pointer.Release:
			if click.pressed {
				s.hit, s.hitPath = c.node, c.path
			}
			click.pressed = false
		case pointer.Cancel:
			click.pressed = false
		}
	}
	defer clip.Rect{Max: size}.Push(c.Gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(c.Gtx.Ops).Pop()
	event.Op(c.Gtx.Ops, click)
}

// answers reports whether the node at path, or one it is in, does something
// with a click of its own: it keeps a state other than a click's or a
// scroll's, as a field or a switch does.
func (s *Session) answers(path string) bool {
	for key, e := range s.cur {
		at, _, _ := strings.Cut(key, "|")
		if at != path && !strings.HasPrefix(path, at+"/") {
			continue
		}
		switch e.v.(type) {
		case *widget.Clickable, *gotoClick, *watchClick, *layout.List, *widget.List:
		default:
			return true
		}
	}
	return false
}

// layoutClick lays the node out and lays a click area over it that lets the
// node's own pointer handlers see the same events.
func (s *Session) layoutClick(c *Ctx, do func()) layout.Dimensions {
	click := State[gotoClick](c, nil)
	for {
		ev, ok := c.Gtx.Event(pointer.Filter{Target: click, Kinds: pointer.Press | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		switch e, _ := ev.(pointer.Event); e.Kind {
		case pointer.Press:
			// a right click is a context menu's, not a goto
			click.pressed = e.Source != pointer.Mouse || e.Buttons.Contain(pointer.ButtonPrimary)
		case pointer.Release:
			if click.pressed {
				s.clicked, s.acted = c.node, true
				do()
			}
			click.pressed = false
		case pointer.Cancel:
			click.pressed = false
		}
	}
	dims := c.comp.Layout(c)
	defer clip.Rect{Max: dims.Size}.Push(c.Gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(c.Gtx.Ops).Pop()
	pointer.CursorPointer.Add(c.Gtx.Ops)
	event.Op(c.Gtx.Ops, click)
	return dims
}

type Ctx struct {
	Gtx  layout.Context
	node *dsl.Node
	comp *Component
	// path identifies the node by its position and type, so state survives
	// edits elsewhere in the file but resets when the node itself changes kind.
	path string
	sess *Session
	env  *envEntry
}

// envEntry is one value a node handed down to its subtree, chained to the
// values its ancestors handed down.
type envEntry struct {
	key, val any
	parent   *envEntry
}

// Provide hands val down to the children this node lays out after the call,
// under key: a surface's theme, say, for widgets that paint against it.
func (c *Ctx) Provide(key, val any) {
	c.env = &envEntry{key: key, val: val, parent: c.env}
}

// Lookup is the nearest value an ancestor (or this node) provided under key.
func (c *Ctx) Lookup(key any) (any, bool) {
	for e := c.env; e != nil; e = e.parent {
		if e.key == key {
			return e.val, true
		}
	}
	return nil, false
}

func (c *Ctx) value(name string) (dsl.Value, *Prop) {
	spec := c.comp.prop(name)
	if spec == nil {
		panic(fmt.Sprintf("gockup: %s reads undeclared property %q", c.node.Type, name))
	}
	v, ok := c.node.Prop(name)
	if !ok || checkValue(spec, v) != "" {
		return dsl.Value{}, spec
	}
	return v, nil
}

// Has reports whether the property was set in the mockup.
func (c *Ctx) Has(name string) bool {
	_, def := c.value(name)
	return def == nil
}

func (c *Ctx) String(name string) string {
	v, def := c.value(name)
	if def != nil {
		s, _ := def.Default.(string)
		return s
	}
	return v.Str
}

func (c *Ctx) Number(name string) float32 {
	v, def := c.value(name)
	if def != nil {
		f, _ := toFloat(def.Default)
		return f
	}
	return float32(v.Num)
}

func (c *Ctx) Dp(name string) unit.Dp { return unit.Dp(c.Number(name)) }

func (c *Ctx) Bool(name string) bool {
	v, def := c.value(name)
	if def != nil {
		b, _ := def.Default.(bool)
		return b
	}
	return v.Str == "true"
}

func (c *Ctx) Enum(name string) string {
	v, def := c.value(name)
	if def != nil {
		if s, ok := def.Default.(string); ok {
			return s
		}
		return def.Enum[0]
	}
	return v.Str
}

func (c *Ctx) Color(name string) color.NRGBA {
	v, def := c.value(name)
	if def != nil {
		col, _ := def.Default.(color.NRGBA)
		return col
	}
	col, _ := parseColor(v)
	return col
}

func toFloat(v any) (float32, bool) {
	switch v := v.(type) {
	case float32:
		return v, true
	case float64:
		return float32(v), true
	case int:
		return float32(v), true
	}
	return 0, false
}

type Child struct {
	Widget layout.Widget
	Weight float32
}

func (c *Ctx) Children() []Child {
	return c.childrenOf(make([]Child, 0, len(c.node.Children)), c.node, c.path)
}

// childrenOf appends n's children, those of a When shown in its place.
func (c *Ctx) childrenOf(kids []Child, parent *dsl.Node, at string) []Child {
	env := c.env
	for i, n := range parent.Children {
		path := fmt.Sprintf("%s/%d:%s", at, i, n.Type)
		if n.Type == dsl.WhenNode {
			if c.sess.shows(n) {
				kids = c.childrenOf(kids, n, path)
			} else {
				c.sess.hidden = append(c.sess.hidden, path+"/")
				kids = c.leaving(kids, n, path)
			}
			continue
		}
		kids = append(kids, Child{
			Widget: func(gtx layout.Context) layout.Dimensions { return c.sess.layoutNode(gtx, n, path, env) },
			Weight: weightOf(n),
		})
	}
	return kids
}

func weightOf(n *dsl.Node) float32 {
	if v, ok := n.Prop(WeightProp); ok && v.Kind == dsl.Number {
		return float32(v.Num)
	}
	return 0
}

// State returns the node's persistent *T, creating it with init on first use
// and again whenever the node's properties change in the file. init may be
// nil; it is the place to seed a widget from the mockup's props.
func State[T any](c *Ctx, init func(*T)) *T {
	key := c.path + "|" + reflect.TypeFor[T]().String()
	props := propsKey(c.node)
	e := c.sess.cur[key]
	if e == nil || e.props != props {
		v := new(T)
		if init != nil {
			init(v)
		}
		e = &stateEntry{v: v, props: props}
		c.sess.cur[key] = e
	}
	e.frame = c.sess.frame
	return e.v.(*T)
}

// writing reports whether the focus is in a text field of one of the screens.
func (s *Session) writing(gtx layout.Context) bool {
	for _, states := range s.state {
		for _, e := range states {
			if editorFocused(gtx, reflect.ValueOf(e.v).Elem()) {
				return true
			}
		}
	}
	return false
}

// editorFocused looks for the editor in v's fields too: a design system's field
// often keeps it in a struct of its own.
func editorFocused(gtx layout.Context, v reflect.Value) bool {
	if v.Type() == reflect.TypeFor[widget.Editor]() {
		// NewAt: Interface refuses a pointer got through an unexported field
		ed := reflect.NewAt(v.Type(), v.Addr().UnsafePointer()).Interface().(*widget.Editor)
		return !ed.ReadOnly && gtx.Focused(ed)
	}
	if v.Kind() != reflect.Struct {
		return false
	}
	for i := range v.NumField() {
		if editorFocused(gtx, v.Field(i)) {
			return true
		}
	}
	return false
}

func propsKey(n *dsl.Node) string {
	var b strings.Builder
	for _, p := range n.Props {
		if !dsl.IsUniversal(p.Name) {
			fmt.Fprintf(&b, "%s=%s ", p.Name, p.Value)
		}
	}
	return b.String()
}
