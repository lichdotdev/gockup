package dsl

import (
	"fmt"
	"slices"
	"strings"
)

// WeightProp is accepted on any node, fragment calls included; Flex uses it
// to give the child a flexed share of the free space.
const WeightProp = "weight"

// GotoProp is accepted on any node: clicking it in the preview opens the
// screen it names, to walk through a flow.
const GotoProp = "goto"

// Back is goto's value, an identifier, for where the user came from.
const Back = "back"

// IsBack reports whether a goto's value is Back, and not a screen so named.
func IsBack(v Value) bool { return v.Kind == Ident && v.Str == Back }

// IsUniversal reports whether every node takes the prop, whatever its type.
func IsUniversal(name string) bool {
	return name == WeightProp || name == GotoProp || name == SetProp || name == SetAfterProp || name == IdProp || name == FollowIdProp || name == DragProp || name == DropAtProp || name == DropProp || slices.Contains(MotionProps, name)
}

// SlotNode marks where a fragment places the children of the call.
const SlotNode = "Slot"

type expander struct {
	frags map[string]*Fragment
}

// scope is the fragment being expanded: its parameter values and the call's
// already expanded children. A nil scope means a screen body.
type scope struct {
	params map[string]Prop
	slot   []*Node
	// stack lists the fragments being expanded, to report recursion.
	stack []string
}

func expandFile(f *File) error {
	e := &expander{frags: map[string]*Fragment{}}
	for _, fr := range f.Fragments {
		if fr.Name == SlotNode || fr.Name == WhenNode || fr.Name == "screen" || fr.Name == "fragment" {
			return &Error{fr.Line, fmt.Sprintf("%q is reserved and cannot name a fragment", fr.Name)}
		}
		if prev, dup := e.frags[fr.Name]; dup {
			if prev.File != fr.File {
				return &Error{fr.Line, fmt.Sprintf("fragment %q is defined in both %s and %s", fr.Name, where(prev.File), where(fr.File))}
			}
			return &Error{fr.Line, fmt.Sprintf("duplicate fragment %q", fr.Name)}
		}
		e.frags[fr.Name] = fr
	}
	for _, fr := range f.Fragments {
		if err := checkParamRefs(fr, fr.Root); err != nil {
			if fr.File != "" {
				return fmt.Errorf("%s: %w", fr.File, err)
			}
			return err
		}
	}
	motions := map[string]*Motion{}
	for _, m := range f.Motions {
		motions[m.Name] = m
	}
	for _, s := range f.Screens {
		s.Motions = motions
		nodes, err := e.expand(s.Root, nil)
		if err != nil {
			if s.Root.File != "" {
				return fmt.Errorf("%s: %w", s.Root.File, err)
			}
			return err
		}
		if len(nodes) != 1 {
			return &Error{s.Line, fmt.Sprintf("screen %q must have exactly one root node, got %d", s.Name, len(nodes))}
		}
		s.Root = nodes[0]
	}
	return nil
}

// checkParamRefs reports $refs to undeclared parameters even in fragments no screen uses.
func checkParamRefs(fr *Fragment, n *Node) error {
	for _, p := range n.Props {
		if p.Value.Kind == Param && !slices.ContainsFunc(fr.Params, func(d Prop) bool { return d.Name == p.Value.Str }) {
			return &Error{p.Line, fmt.Sprintf("fragment %s has no parameter %q", fr.Name, p.Value.Str)}
		}
	}
	for _, c := range n.Children {
		if err := checkParamRefs(fr, c); err != nil {
			return err
		}
	}
	return nil
}

// expand returns a slice because a Slot turns into any number of nodes.
func (e *expander) expand(n *Node, sc *scope) ([]*Node, error) {
	if n.Type == SlotNode {
		if sc == nil {
			return nil, &Error{n.Line, "Slot can only be used inside a fragment"}
		}
		if len(n.Props) > 0 || len(n.Children) > 0 {
			return nil, &Error{n.Line, "Slot takes no properties or children"}
		}
		return sc.slot, nil
	}
	props, err := substitute(n.Props, sc)
	if err != nil {
		return nil, err
	}
	var kids []*Node
	for _, c := range n.Children {
		ex, err := e.expand(c, sc)
		if err != nil {
			return nil, err
		}
		kids = append(kids, ex...)
	}
	fr, ok := e.frags[n.Type]
	if !ok {
		return []*Node{{Type: n.Type, Props: props, Children: kids, Line: n.Line, File: n.File, Off: n.Off}}, nil
	}
	nodes, err := e.call(fr, n, props, kids, sc)
	for _, x := range nodes {
		x.Calls = append(slices.Clip(x.Calls), n)
	}
	return nodes, err
}

func (e *expander) call(fr *Fragment, n *Node, props []Prop, kids []*Node, sc *scope) ([]*Node, error) {
	var stack []string
	if sc != nil {
		stack = sc.stack
	}
	if slices.Contains(stack, fr.Name) {
		return nil, &Error{n.Line, fmt.Sprintf("fragment %s uses itself: %s", fr.Name, strings.Join(append(stack, fr.Name), " → "))}
	}
	inner := &scope{params: map[string]Prop{}, slot: kids, stack: append(slices.Clip(stack), fr.Name)}
	for _, d := range fr.Params {
		inner.params[d.Name] = d
	}
	var universal []Prop
	for _, p := range props {
		if IsUniversal(p.Name) {
			universal = append(universal, p)
			continue
		}
		if _, ok := inner.params[p.Name]; !ok {
			return nil, &Error{p.Line, fmt.Sprintf("fragment %s has no parameter %q", fr.Name, p.Name)}
		}
		inner.params[p.Name] = p
	}
	if len(kids) > 0 && !hasSlot(fr.Root) {
		return nil, &Error{n.Line, fmt.Sprintf("fragment %s has no Slot, so it takes no children", fr.Name)}
	}
	nodes, err := e.expand(fr.Root, inner)
	if err != nil {
		return nil, err
	}
	if len(universal) > 0 {
		if len(nodes) != 1 {
			return nil, &Error{universal[0].Line, fmt.Sprintf("%s needs fragment %s to expand to a single node", universal[0].Name, fr.Name)}
		}
		root := *nodes[0]
		root.Props = slices.DeleteFunc(slices.Clone(root.Props), func(p Prop) bool {
			return slices.ContainsFunc(universal, func(u Prop) bool { return u.Name == p.Name })
		})
		root.Props = append(root.Props, universal...)
		nodes = []*Node{&root}
	}
	return nodes, nil
}

// substitute resolves $refs; a value keeps the line of the call that supplied
// it, so type errors point where the value was written.
func substitute(props []Prop, sc *scope) ([]Prop, error) {
	out := make([]Prop, len(props))
	for i, p := range props {
		out[i] = p
		if p.Value.Kind != Param {
			continue
		}
		if sc == nil {
			return nil, &Error{p.Line, fmt.Sprintf("$%s can only be used inside a fragment", p.Value.Str)}
		}
		arg := sc.params[p.Value.Str]
		out[i].Value = arg.Value
		out[i].Line = arg.Line
		out[i].File = arg.File
	}
	return out, nil
}

func hasSlot(n *Node) bool {
	return n.Type == SlotNode || slices.ContainsFunc(n.Children, hasSlot)
}
