package dsl

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// EnterProp is accepted on any node: the motion it names plays as the node
// appears, as its screen opens or its When starts to hold.
const EnterProp = "enter"

// ExitProp is accepted on any node in a When: the motion it names plays
// backwards as the When stops holding, the node still drawn till it ends.
const ExitProp = "exit"

// LoopProp is accepted on any node: the motion it names plays over and over
// while the node is on its screen.
const LoopProp = "loop"

// HoverProp and PressProp are accepted on any node: the motion they name plays
// on while the pointer is over the node, or pressing it, and back after.
const (
	HoverProp = "hover"
	PressProp = "press"
)

// FollowProp is accepted on any node: the motion it names goes as far as the
// node with the id in FollowIdProp has gone, a Scroll's scroll say.
const (
	FollowProp   = "follow"
	FollowIdProp = "followId"
)

// IdProp names a node that drives a follow: a Scroll, or a node with a drag.
const IdProp = "id"

// DragProp is accepted on any node: it follows the pointer along an axis, x or
// y, while pressed. Dropped DropAtProp dp along, or further, it gives
// DropProp's state its value; short of it, it goes back.
const (
	// not drag: a design system's component may take one of its own (a file dragged over it)
	DragProp   = "dragAxis"
	DropAtProp = "dropAt"
	DropProp   = "drop"
)

// MotionProps are the props that name a motion a node plays.
var MotionProps = []string{EnterProp, ExitProp, LoopProp, HoverProp, PressProp, FollowProp}

// SetAfterProp is accepted on a node with an enter: once the motion ends it
// gives one of the screen's states a value, as a set does on a click.
const SetAfterProp = "setAfter"

// Motion is a named animation a node plays, keyframes over a duration:
//
//	motion "slide-in" dur=240 ease=out {
//	  at 0% opacity=0 y=-8
//	}
type Motion struct {
	Name string
	Dur  time.Duration
	Ease string
	Keys []Key
	Line int
	// Source is the declaration's text, the comments above it included.
	Source string
}

// Key is what a motion's values are at a point of it, At from 0 to 1.
type Key struct {
	At     float64
	Values []Prop
}

// Eases are the curves a motion's time can take.
var Eases = []string{"linear", "in", "out", "inout"}

// MotionValues are what a motion moves, with the value each has untouched.
var MotionValues = map[string]float64{"opacity": 1, "x": 0, "y": 0, "scale": 1, "height": 1}

const (
	defaultMotionDur = 200 * time.Millisecond
	// MaxMotionDur is the longest motion: render_screen draws no further.
	MaxMotionDur = 10 * time.Second
)

func (p *parser) motion() (*Motion, error) {
	kw := p.next()
	name, err := p.expect(tString, "motion name string")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(name.text) == "" {
		return nil, &Error{name.line, "a motion needs a name"}
	}
	props, err := p.props()
	if err != nil {
		return nil, err
	}
	m := &Motion{Name: name.text, Dur: defaultMotionDur, Ease: "out", Line: kw.line}
	for _, pr := range props {
		switch pr.Name {
		case "dur":
			if pr.Value.Kind != Number || pr.Value.Num <= 0 || time.Duration(pr.Value.Num)*time.Millisecond > MaxMotionDur {
				return nil, &Error{pr.Line, fmt.Sprintf("dur is in ms, more than 0 and at most %d", MaxMotionDur.Milliseconds())}
			}
			m.Dur = time.Duration(pr.Value.Num * float64(time.Millisecond))
		case "ease":
			if pr.Value.Kind != Ident || !slices.Contains(Eases, pr.Value.Str) {
				return nil, &Error{pr.Line, "ease is one of " + strings.Join(Eases, ", ")}
			}
			m.Ease = pr.Value.Str
		default:
			return nil, &Error{pr.Line, fmt.Sprintf("unknown motion property %q; a motion has dur and ease", pr.Name)}
		}
	}
	if _, err := p.expect(tLBrace, "{"); err != nil {
		return nil, err
	}
	for p.peek().kind != tRBrace {
		k, err := p.key()
		if err != nil {
			return nil, err
		}
		if n := len(m.Keys); n > 0 && k.At <= m.Keys[n-1].At {
			return nil, &Error{p.toks[p.pos-1].line, "keyframes go in order, each later than the one before"}
		}
		m.Keys = append(m.Keys, k)
	}
	p.next()
	if len(m.Keys) == 0 {
		return nil, &Error{kw.line, "a motion needs a keyframe: at 0% opacity=0"}
	}
	return m, nil
}

// key reads one keyframe, at 40% opacity=0.5 y=4.
func (p *parser) key() (Key, error) {
	at := p.next()
	if at.kind != tIdent || at.text != "at" {
		return Key{}, &Error{at.line, fmt.Sprintf(`expected a keyframe, at 0%% opacity=0, got %q`, at.text)}
	}
	pct := p.next()
	n, err := strconv.ParseFloat(strings.TrimSuffix(pct.text, "%"), 64)
	if pct.kind != tNumber || !strings.HasSuffix(pct.text, "%") || err != nil || n < 0 || n > 100 {
		return Key{}, &Error{pct.line, fmt.Sprintf("expected where the keyframe is, 0%% to 100%%, got %q", pct.text)}
	}
	values, err := p.props()
	if err != nil {
		return Key{}, err
	}
	if len(values) == 0 {
		return Key{}, &Error{pct.line, "a keyframe needs a value: at 0% opacity=0"}
	}
	for _, v := range values {
		if _, ok := MotionValues[v.Name]; !ok {
			return Key{}, &Error{v.Line, fmt.Sprintf("a motion moves opacity, x, y, scale and height, not %q", v.Name)}
		}
		if v.Value.Kind != Number {
			return Key{}, &Error{v.Line, v.Name + " must be a number"}
		}
		if (v.Name == "opacity" || v.Name == "height") && (v.Value.Num < 0 || v.Value.Num > 1) {
			return Key{}, &Error{v.Line, v.Name + " goes from 0 to 1"}
		}
		if v.Name == "scale" && v.Value.Num < 0 {
			return Key{}, &Error{v.Line, "scale cannot be negative"}
		}
	}
	return Key{At: n / 100, Values: values}, nil
}

// Moves reports whether the motion changes the value name.
func (m *Motion) Moves(name string) bool {
	return slices.ContainsFunc(m.Keys, func(k Key) bool {
		return slices.ContainsFunc(k.Values, func(v Prop) bool { return v.Name == name })
	})
}

// At is what the motion's values are at t from 0 to 1 of its duration, its
// curve applied; a value no keyframe at an end names is untouched there.
func (m *Motion) At(t float64) map[string]float64 {
	t = ease(m.Ease, min(max(t, 0), 1))
	out := make(map[string]float64, len(MotionValues))
	for name, rest := range MotionValues {
		from, to := Key{At: 0}, Key{At: 1}
		fv, tv := rest, rest
		for _, k := range m.Keys {
			v, ok := valueIn(k, name)
			if !ok {
				continue
			}
			if k.At <= t {
				from, fv = k, v
			}
			if k.At >= t {
				to, tv = k, v
				break
			}
		}
		if to.At == from.At {
			out[name] = fv
			continue
		}
		out[name] = fv + (tv-fv)*(t-from.At)/(to.At-from.At)
	}
	return out
}

func valueIn(k Key, name string) (float64, bool) {
	for _, v := range k.Values {
		if v.Name == name {
			return v.Value.Num, true
		}
	}
	return 0, false
}

func ease(name string, t float64) float64 {
	switch name {
	case "in":
		return t * t * t
	case "out":
		return 1 - math.Pow(1-t, 3)
	case "inout":
		if t < 0.5 {
			return 4 * t * t * t
		}
		return 1 - math.Pow(-2*t+2, 3)/2
	}
	return t
}

// Motion returns the motion named name, or nil.
func (f *File) Motion(name string) *Motion {
	for _, m := range f.Motions {
		if m.Name == name {
			return m
		}
	}
	return nil
}
