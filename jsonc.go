package gockup

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// jsonNode is a value of a JSON text with comments and trailing commas, and
// where it is in it: an edit changes its part of the text and nothing else.
type jsonNode struct {
	start, end int
	val        any
	object     bool
	members    []jsonMember
	// last is where an object's content ends: past its last value, comma or comment
	last int
}

type jsonMember struct {
	key   string
	start int
	value jsonNode
	comma int // the offset of the comma after it, -1 without one
}

// member is the object's one named key, nil without it.
func (n *jsonNode) member(key string) *jsonMember {
	i := slices.IndexFunc(n.members, func(m jsonMember) bool { return m.key == key })
	if i < 0 {
		return nil
	}
	return &n.members[i]
}

type jsonParser struct {
	src string
	pos int
	// content is where what was read so far ends, the spaces after it left out
	content int
}

func parseJSONC(src string) (jsonNode, error) {
	p := &jsonParser{src: src}
	n, err := p.value()
	if err != nil {
		return n, err
	}
	if err := p.space(); err != nil {
		return n, err
	}
	if p.pos < len(src) {
		return n, p.fail("text after the end")
	}
	return n, nil
}

func (p *jsonParser) fail(what string) error {
	return fmt.Errorf("line %d: %s", 1+strings.Count(p.src[:p.pos], "\n"), what)
}

// space skips spaces and comments.
func (p *jsonParser) space() error {
	for p.pos < len(p.src) {
		rest := p.src[p.pos:]
		switch {
		case strings.ContainsRune(" \t\r\n", rune(rest[0])):
			p.pos++
			continue
		case strings.HasPrefix(rest, "//"):
			n := strings.IndexByte(rest, '\n')
			if n < 0 {
				n = len(rest)
			}
			p.pos += len(strings.TrimRight(rest[:n], "\r"))
		case strings.HasPrefix(rest, "/*"):
			n := strings.Index(rest, "*/")
			if n < 0 {
				return p.fail("a comment without its end")
			}
			p.pos += n + len("*/")
		default:
			return nil
		}
		p.content = p.pos
	}
	return nil
}

func (p *jsonParser) peek() byte {
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}
	return 0
}

func (p *jsonParser) value() (jsonNode, error) {
	if err := p.space(); err != nil {
		return jsonNode{}, err
	}
	n := jsonNode{start: p.pos}
	var err error
	switch p.peek() {
	case '{':
		err = p.objectInto(&n)
	case '[':
		err = p.arrayInto(&n)
	case '"':
		n.val, err = p.str()
	default:
		end := strings.IndexAny(p.src[p.pos:], " \t\r\n,]}/")
		if end < 0 {
			end = len(p.src) - p.pos
		}
		if json.Unmarshal([]byte(p.src[p.pos:p.pos+end]), &n.val) != nil {
			return n, p.fail("not a JSON value")
		}
		p.pos += end
	}
	n.end, p.content = p.pos, p.pos
	return n, err
}

func (p *jsonParser) str() (string, error) {
	for i := p.pos + 1; i < len(p.src) && p.src[i] != '\n'; i++ {
		switch p.src[i] {
		case '\\':
			i++
		case '"':
			var s string
			if json.Unmarshal([]byte(p.src[p.pos:i+1]), &s) != nil {
				return "", p.fail("not a JSON string")
			}
			p.pos = i + 1
			return s, nil
		}
	}
	return "", p.fail("a string without its end")
}

func (p *jsonParser) objectInto(n *jsonNode) error {
	vals := map[string]any{}
	n.val, n.object = vals, true
	p.pos++
	p.content = p.pos
	for {
		if err := p.space(); err != nil {
			return err
		}
		if p.peek() == '}' {
			n.last = p.content
			p.pos++
			return nil
		}
		if len(n.members) > 0 && n.members[len(n.members)-1].comma < 0 {
			return p.fail("a comma is missing")
		}
		if p.peek() != '"' {
			return p.fail("a name in quotes is missing")
		}
		m := jsonMember{start: p.pos, comma: -1}
		var err error
		if m.key, err = p.str(); err != nil {
			return err
		}
		if err := p.space(); err != nil {
			return err
		}
		if p.peek() != ':' {
			return p.fail("a colon is missing")
		}
		p.pos++
		if m.value, err = p.value(); err != nil {
			return err
		}
		if err := p.space(); err != nil {
			return err
		}
		if p.peek() == ',' {
			m.comma = p.pos
			p.pos++
			p.content = p.pos
		}
		vals[m.key] = m.value.val
		n.members = append(n.members, m)
	}
}

func (p *jsonParser) arrayInto(n *jsonNode) error {
	vals := []any{}
	p.pos++
	for comma := true; ; {
		if err := p.space(); err != nil {
			return err
		}
		if p.peek() == ']' {
			p.pos++
			n.val = vals
			return nil
		}
		if !comma {
			return p.fail("a comma is missing")
		}
		v, err := p.value()
		if err != nil {
			return err
		}
		vals = append(vals, v.val)
		if err := p.space(); err != nil {
			return err
		}
		if comma = p.peek() == ','; comma {
			p.pos++
		}
	}
}

var errNotObject = errors.New("is not an object")

// setJSONMember is src with value, a JSON text, as root's key in, both
// created when missing.
func setJSONMember(src, in, key, value string) (string, error) {
	if strings.TrimSpace(src) == "" {
		src = "{}\n"
	}
	root, err := parseJSONC(src)
	if err != nil {
		return "", err
	}
	if !root.object {
		return "", fmt.Errorf("it %w", errNotObject)
	}
	unit := jsonIndent(src, root)
	parent := root.member(in)
	if parent == nil {
		nl := newlineOf(src)
		return insertJSONMember(src, root, "", unit, in, "{"+nl+unit+unit+quoteJSON(key)+": "+value+nl+unit+"}"), nil
	}
	if !parent.value.object {
		return "", fmt.Errorf("its %q %w", in, errNotObject)
	}
	if m := parent.value.member(key); m != nil {
		return src[:m.value.start] + value + src[m.value.end:], nil
	}
	return insertJSONMember(src, parent.value, unit, unit, key, value), nil
}

// insertJSONMember is src with a last member in the object obj, whose own
// line is indented by indent.
func insertJSONMember(src string, obj jsonNode, indent, unit, key, value string) string {
	nl := newlineOf(src)
	before, after := src[:obj.last], src[obj.last:]
	if n := len(obj.members); n > 0 && obj.members[n-1].comma < 0 {
		end := obj.members[n-1].value.end
		before = src[:end] + "," + src[end:obj.last]
	}
	if !strings.Contains(src[obj.last:obj.end], "\n") {
		after = nl + indent + strings.TrimLeft(after, " \t")
	}
	return before + nl + indent + unit + quoteJSON(key) + ": " + value + after
}

// removeJSONMember is src without root's key in.
func removeJSONMember(src, in, key string) (string, error) {
	root, err := parseJSONC(src)
	if err != nil {
		return "", err
	}
	parent := root.member(in)
	if parent == nil {
		return src, nil
	}
	members := parent.value.members
	i := slices.IndexFunc(members, func(m jsonMember) bool { return m.key == key })
	if i < 0 {
		return src, nil
	}
	m := members[i]
	before, end := strings.TrimRight(src[:m.start], " \t\r\n"), m.value.end
	switch {
	case m.comma >= 0:
		end = m.comma + 1
	case i > 0:
		c := members[i-1].comma
		before = before[:c] + before[c+1:]
	}
	return before + src[end:], nil
}

// jsonIndent is what a level of src is indented by.
func jsonIndent(src string, root jsonNode) string {
	if len(root.members) > 0 {
		line := src[:root.members[0].start]
		line = line[strings.LastIndexByte(line, '\n')+1:]
		if line != "" && strings.TrimLeft(line, " \t") == "" {
			return line
		}
	}
	return "  "
}

func newlineOf(src string) string {
	if strings.Contains(src, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
