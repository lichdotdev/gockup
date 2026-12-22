package gockup

import (
	"hash/maphash"
	"image"
	"slices"
	"time"

	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/lichdotdev/gockup/dsl"
)

// maxStops is how many places of a screen the model's pointer goes to for one
// write: past it, changes near each other are one.
const maxStops = 6

// changedNodes are the nodes of new that differ from old, both expanded, from
// the top down; one something was taken out of is among them.
func changedNodes(old, new *dsl.Node) []*dsl.Node {
	d := nodeDiff{}
	return laidOut(d.changed(old, new))
}

// laidOut puts a When's children in its place: it is never laid out itself.
func laidOut(nodes []*dsl.Node) []*dsl.Node {
	var out []*dsl.Node
	for _, n := range nodes {
		if n.Type == dsl.WhenNode {
			out = append(out, laidOut(n.Children)...)
		} else {
			out = append(out, n)
		}
	}
	return out
}

// nodeDiff keeps the print of each node compared.
type nodeDiff map[*dsl.Node]uint64

// print is what the node and what is in it are written with, not where.
func (d nodeDiff) print(n *dsl.Node) uint64 {
	if p, ok := d[n]; ok {
		return p
	}
	var h maphash.Hash
	h.SetSeed(contentSeed)
	maphash.WriteComparable(&h, n.Type)
	maphash.WriteComparable(&h, image.Pt(len(n.Props), len(n.Children)))
	for _, p := range n.Props {
		maphash.WriteComparable(&h, p.Name)
		maphash.WriteComparable(&h, p.Value)
	}
	for _, c := range n.Children {
		maphash.WriteComparable(&h, d.print(c))
	}
	d[n] = h.Sum64()
	return d[n]
}

func sameProps(old, new *dsl.Node) bool {
	return slices.EqualFunc(old.Props, new.Props, func(o, n dsl.Prop) bool { return o.Name == n.Name && o.Value == n.Value })
}

func (d nodeDiff) changed(old, new *dsl.Node) []*dsl.Node {
	if d.print(old) == d.print(new) {
		return nil
	}
	if old.Type != new.Type {
		return []*dsl.Node{new}
	}
	var own []*dsl.Node
	if !sameProps(old, new) {
		own = append(own, new)
	}
	pairs, gone := d.pair(old.Children, new.Children)
	var within [][]*dsl.Node
	total := len(own)
	for i, c := range new.Children {
		in := []*dsl.Node{c}
		if pairs[i] >= 0 {
			in = d.changed(old.Children[pairs[i]], c)
		}
		total += len(in)
		within = append(within, in)
	}
	if gone && total == 0 {
		return []*dsl.Node{new}
	}
	if total > maxStops {
		total = len(own)
		for i, in := range within {
			if len(in) > 1 {
				within[i] = []*dsl.Node{new.Children[i]}
			}
			total += len(within[i])
		}
	}
	if total > maxStops {
		return []*dsl.Node{new}
	}
	return append(own, slices.Concat(within...)...)
}

// pair finds the old child each new one was, -1 for one added, keeping their
// order, and whether an old one is gone.
func (d nodeDiff) pair(old, new []*dsl.Node) (pairs []int, gone bool) {
	const same, alike = 4, 1
	alikeness := func(o, n *dsl.Node) int {
		switch {
		case d.print(o) == d.print(n):
			return same
		case o.Type != n.Type:
			return 0
		case sameProps(o, n):
			return 2 * alike
		}
		return alike
	}
	// best[i][j] is the most alike old[i:] and new[j:] can be paired
	best := make([][]int, len(old)+1)
	for i := range best {
		best[i] = make([]int, len(new)+1)
	}
	for i := len(old) - 1; i >= 0; i-- {
		for j := len(new) - 1; j >= 0; j-- {
			best[i][j] = max(best[i+1][j], best[i][j+1])
			if a := alikeness(old[i], new[j]); a > 0 {
				best[i][j] = max(best[i][j], a+best[i+1][j+1])
			}
		}
	}
	pairs = make([]int, len(new))
	i, paired := 0, 0
	for j := range new {
		pairs[j] = -1
		for ; i < len(old) && best[i][j] > best[i][j+1]; i++ {
			if a := alikeness(old[i], new[j]); a > 0 && best[i][j] == a+best[i+1][j+1] {
				pairs[j] = i
				paired++
				i++
				break
			}
		}
	}
	return pairs, paired < len(old)
}

// partsOf are the parts a new screen is shown being made of, from the top
// down: the biggest is split till there are a few.
func partsOf(root *dsl.Node) []*dsl.Node {
	const few = 4
	var size func(n *dsl.Node) int
	size = func(n *dsl.Node) int {
		s := 1
		for _, c := range n.Children {
			s += size(c)
		}
		return s
	}
	// a node with one thing in it is that thing's frame, its color or its room
	var splits func(n *dsl.Node) bool
	splits = func(n *dsl.Node) bool {
		return len(n.Children) > 1 || slices.ContainsFunc(n.Children, splits)
	}
	parts := laidOut([]*dsl.Node{root})
	for len(parts) < few {
		at := -1
		for i, p := range parts {
			if splits(p) && (at < 0 || size(p) > size(parts[at])) {
				at = i
			}
		}
		if at < 0 {
			break
		}
		parts = slices.Replace(parts, at, at+1, laidOut(parts[at].Children)...)
	}
	return parts
}

// fewer joins areas next to each other till there are at most maxStops.
func fewer(areas []image.Rectangle) []image.Rectangle {
	if len(areas) <= maxStops {
		return areas
	}
	out := make([]image.Rectangle, maxStops)
	for i, r := range areas {
		at := i * maxStops / len(areas)
		out[at] = out[at].Union(r)
	}
	return out
}

// nodeAreas lays sc out off screen, px pixels per dp, its motions over, and
// returns where nodes are in it; one out of sight is left out.
func (s *Session) nodeAreas(sc *dsl.Screen, nodes []*dsl.Node, px float32) []image.Rectangle {
	size := image.Pt(int(float32(sc.Width)*px), int(float32(sc.Height)*px))
	var router input.Router
	ops := new(op.Ops)
	start := time.Now()
	for _, at := range []time.Duration{0, settleOf(sc)} {
		func() {
			defer s.lockLayout()()
			s.still, s.measured = true, make(map[*dsl.Node]int, len(nodes))
			defer func() { s.still, s.measured = false, nil }()
			for i, n := range nodes {
				s.measured[n] = i
			}
			ops.Reset()
			s.Layout(layout.Context{
				Ops: ops, Source: router.Source(), Now: start.Add(at),
				Metric: unit.Metric{PxPerDp: px, PxPerSp: px}, Constraints: layout.Exact(size),
			}, sc)
		}()
	}
	router.Frame(ops)
	var out []image.Rectangle
	for _, r := range areasIn(&router, len(nodes)) {
		r = r.Intersect(image.Rectangle{Max: size})
		if !r.Empty() && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}
