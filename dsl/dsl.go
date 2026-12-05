// Package dsl parses .gockup mockup files.
//
//	fragment Title text="" {
//	  H4 text=$text
//	}
//
//	screen "Login" width=360 height=640 {
//	  Flex axis=vertical spacing=8 {
//	    Title text="Sign in"
//	    Button text="Continue"
//	  }
//	}
//
// Fragments are expanded while parsing, so a parsed File only holds
// screens made of components.
package dsl

import (
	"fmt"
	"strconv"
	"strings"
)

type Kind int

const (
	String Kind = iota
	Number
	Ident
	// Param is a $name reference to a fragment parameter; none survive expansion.
	Param
)

type Value struct {
	Kind Kind
	Str  string
	Num  float64
}

func (v Value) String() string {
	switch v.Kind {
	case String:
		return strconv.Quote(v.Str)
	case Number:
		return strconv.FormatFloat(v.Num, 'g', -1, 64)
	case Param:
		return "$" + v.Str
	}
	return v.Str
}

type Prop struct {
	Name  string
	Value Value
	Line  int
	// File is the imported file the prop was written in; "" for the file being parsed.
	File string
}

type Node struct {
	Type     string
	Props    []Prop
	Children []*Node
	// File is the imported file the node was written in; "" for the file being parsed.
	File string
	Line int
	// Off is where the node was written in its declaration's text, in bytes.
	Off int
	// Calls are the fragment calls an expanded node stands for, as the root
	// they expanded to; the outermost last.
	Calls []*Node
}

// WrittenAt reports whether the node, expanded, is the one written at off in
// the declaration file names, or stands for it as a fragment call's root.
func (n *Node) WrittenAt(file string, off int) bool {
	if n.File == file && n.Off == off {
		return true
	}
	for _, c := range n.Calls {
		if c.File == file && c.Off == off {
			return true
		}
	}
	return false
}

func (n *Node) Prop(name string) (Value, bool) {
	for _, p := range n.Props {
		if p.Name == name {
			return p.Value, true
		}
	}
	return Value{}, false
}

type Screen struct {
	Name          string
	Width, Height int
	// Theme names one of the registry's themes; "" is its default look.
	Theme string
	// State are the names the screen's Whens look at, with what each starts as.
	State []Prop
	Root  *Node
	Line  int
	// Source is the declaration's text, the comments above it included.
	Source string
	// Group is the folder it was declared in, group "Name" { … }; "" for none.
	Group string
	// Motions are its file's, by name: what its nodes' enter plays.
	Motions map[string]*Motion
}

type File struct {
	Screens   []*Screen
	Fragments []*Fragment
	Notes     []*Note
	Journeys  []*Journey
	Motions   []*Motion
	// Deps are the files imported, directly or not, so a watcher reloads on their edits too.
	Deps []string
}

type Fragment struct {
	Name string
	// Params holds every parameter with its default value.
	Params []Prop
	Root   *Node
	Line   int
	File   string
	// Source is the declaration's text, the comments above it included.
	Source string
	// Group is the folder it was declared in, group "Name" { … }; "" for none.
	Group string
}

func (f *File) Screen(name string) *Screen {
	for _, s := range f.Screens {
		if s.Name == name {
			return s
		}
	}
	return nil
}

type Error struct {
	Line int
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

const (
	defaultWidth  = 360
	defaultHeight = 640
)

type tokKind int

const (
	tEOF tokKind = iota
	tIdent
	tString
	tNumber
	tLBrace
	tRBrace
	tEq
	tParam
)

type token struct {
	kind tokKind
	text string
	line int
	// off and end delimit the token's bytes in the source.
	off, end int
}

func lex(src string) ([]token, error) {
	var toks []token
	line := 1
	for i := 0; i < len(src); {
		c, start, n := src[i], i, len(toks)
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '{':
			toks = append(toks, token{tLBrace, "{", line, 0, 0})
			i++
		case c == '}':
			toks = append(toks, token{tRBrace, "}", line, 0, 0})
			i++
		case c == '=':
			toks = append(toks, token{tEq, "=", line, 0, 0})
			i++
		case c == '"':
			j := i + 1
			for j < len(src) && src[j] != '"' {
				if src[j] == '\\' {
					j++
				}
				if j < len(src) && src[j] == '\n' {
					return nil, &Error{line, "unterminated string"}
				}
				j++
			}
			if j >= len(src) {
				return nil, &Error{line, "unterminated string"}
			}
			s, err := strconv.Unquote(src[i : j+1])
			if err != nil {
				return nil, &Error{line, "invalid string: " + err.Error()}
			}
			toks = append(toks, token{tString, s, line, 0, 0})
			i = j + 1
		case c == '-' || isDigit(c):
			j := i + 1
			for j < len(src) && (isDigit(src[j]) || src[j] == '.') {
				j++
			}
			// a keyframe's place, at 40%
			if j < len(src) && src[j] == '%' {
				j++
			}
			toks = append(toks, token{tNumber, src[i:j], line, 0, 0})
			i = j
		case c == '$':
			j := i + 1
			for j < len(src) && (isIdentStart(src[j]) || isDigit(src[j]) || src[j] == '-') {
				j++
			}
			if j == i+1 || !isIdentStart(src[i+1]) {
				return nil, &Error{line, "expected a parameter name after $"}
			}
			toks = append(toks, token{tParam, src[i+1 : j], line, 0, 0})
			i = j
		case isIdentStart(c):
			j := i + 1
			for j < len(src) && (isIdentStart(src[j]) || isDigit(src[j]) || src[j] == '-') {
				j++
			}
			toks = append(toks, token{tIdent, src[i:j], line, 0, 0})
			i = j
		default:
			return nil, &Error{line, fmt.Sprintf("unexpected character %q", c)}
		}
		// the cases above leave the new token's offsets zero
		if len(toks) > n {
			toks[n].off, toks[n].end = start, i
		}
	}
	return append(toks, token{tEOF, "", line, len(src), len(src)}), nil
}

func isDigit(c byte) bool      { return c >= '0' && c <= '9' }
func isIdentStart(c byte) bool { return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

type parser struct {
	toks []token
	pos  int
}

func (p *parser) peek() token  { return p.toks[p.pos] }
func (p *parser) peek2() token { return p.toks[min(p.pos+1, len(p.toks)-1)] }
func (p *parser) next() token {
	t := p.toks[p.pos]
	if t.kind != tEOF {
		p.pos++
	}
	return t
}

func (p *parser) expect(k tokKind, what string) (token, error) {
	t := p.next()
	if t.kind != k {
		return t, &Error{t.line, fmt.Sprintf("expected %s, got %q", what, t.text)}
	}
	return t, nil
}

// Parse parses a file that imports nothing; use ParseFile or ParseAt for one that does.
// dedent removes up to n leading spaces or tabs from every line but the first.
func dedent(text string, n int) string {
	if n <= 0 {
		return text
	}
	lines := strings.Split(text, "\n")
	for i := 1; i < len(lines); i++ {
		j := 0
		for j < n && j < len(lines[i]) && (lines[i][j] == ' ' || lines[i][j] == '\t') {
			j++
		}
		lines[i] = lines[i][j:]
	}
	return strings.Join(lines, "\n")
}

func Parse(src string) (*File, error) { return ParseAt(src, "") }

type importDecl struct {
	path string
	line int
}

// parseRaw parses one file without resolving its imports or expanding fragments.
func parseRaw(src string) (*File, []importDecl, error) {
	toks, err := lex(src)
	if err != nil {
		return nil, nil, err
	}
	p := &parser{toks: toks}
	f := &File{}
	var imports []importDecl
	// from is where the next declaration's text starts: the end of the previous one
	from := 0
	// source cuts the declaration just parsed, the comments above it included,
	// out of src; inside a group it loses the group's indentation
	source := func(start token) string {
		end := p.toks[p.pos-1].end
		col := start.off - strings.LastIndexByte(src[:start.off], '\n') - 1
		text := dedent(strings.TrimSpace(src[from:end]), col)
		from = end
		return text
	}
	decl := func(group string) error {
		start := p.peek()
		if start.kind == tIdent && start.text == "note" {
			n, err := p.note()
			if err != nil {
				return err
			}
			if f.Note(n.Name) != nil {
				return &Error{n.Line, fmt.Sprintf("duplicate note %q", n.Name)}
			}
			n.Source = source(start)
			f.Notes = append(f.Notes, n)
			return nil
		}
		if start.kind == tIdent && start.text == "journey" {
			j, err := p.journey()
			if err != nil {
				return err
			}
			if f.Journey(j.Name) != nil {
				return &Error{j.Line, fmt.Sprintf("duplicate journey %q", j.Name)}
			}
			j.Source = source(start)
			f.Journeys = append(f.Journeys, j)
			return nil
		}
		if start.kind == tIdent && start.text == "motion" {
			m, err := p.motion()
			if err != nil {
				return err
			}
			if f.Motion(m.Name) != nil {
				return &Error{m.Line, fmt.Sprintf("duplicate motion %q", m.Name)}
			}
			m.Source = source(start)
			f.Motions = append(f.Motions, m)
			return nil
		}
		if start.kind == tIdent && start.text == "fragment" {
			fr, err := p.fragment()
			if err != nil {
				return err
			}
			fr.Source, fr.Group = source(start), group
			f.Fragments = append(f.Fragments, fr)
			return nil
		}
		s, err := p.screen()
		if err != nil {
			return err
		}
		if f.Screen(s.Name) != nil {
			return &Error{s.Line, fmt.Sprintf("duplicate screen %q", s.Name)}
		}
		s.Source, s.Group = source(start), group
		f.Screens = append(f.Screens, s)
		return nil
	}
	for p.peek().kind != tEOF {
		t := p.peek()
		switch {
		case t.kind == tIdent && t.text == "import":
			p.next()
			path, err := p.expect(tString, "the imported file's path")
			if err != nil {
				return nil, nil, err
			}
			imports = append(imports, importDecl{path.text, t.line})
			from = path.end
		case t.kind == tIdent && t.text == "group":
			p.next()
			name, err := p.expect(tString, "the group's name")
			if err != nil {
				return nil, nil, err
			}
			if strings.TrimSpace(name.text) == "" {
				return nil, nil, &Error{name.line, "a group needs a name"}
			}
			open, err := p.expect(tLBrace, `"{"`)
			if err != nil {
				return nil, nil, err
			}
			from = open.end
			for p.peek().kind != tRBrace {
				if p.peek().kind == tEOF {
					return nil, nil, &Error{t.line, fmt.Sprintf("group %q is not closed", name.text)}
				}
				if err := decl(name.text); err != nil {
					return nil, nil, err
				}
			}
			from = p.next().end
		default:
			if err := decl(""); err != nil {
				return nil, nil, err
			}
		}
	}
	return f, imports, nil
}

func (p *parser) fragment() (*Fragment, error) {
	kw := p.next()
	name, err := p.expect(tIdent, "fragment name")
	if err != nil {
		return nil, err
	}
	params, err := p.props()
	if err != nil {
		return nil, err
	}
	for _, pr := range params {
		if pr.Value.Kind == Param {
			return nil, &Error{pr.Line, fmt.Sprintf("default of %s cannot reference another parameter", pr.Name)}
		}
		if IsUniversal(pr.Name) {
			return nil, &Error{pr.Line, pr.Name + " is reserved and cannot be a fragment parameter"}
		}
	}
	children, err := p.block()
	if err != nil {
		return nil, err
	}
	if len(children) != 1 {
		return nil, &Error{kw.line, fmt.Sprintf("fragment %s must have exactly one root node, got %d", name.text, len(children))}
	}
	return &Fragment{Name: name.text, Params: params, Root: children[0], Line: kw.line}, nil
}

func (p *parser) screen() (*Screen, error) {
	kw, err := p.expect(tIdent, `"screen"`)
	if err != nil {
		return nil, err
	}
	if kw.text != "screen" {
		return nil, &Error{kw.line, fmt.Sprintf(`expected "screen", got %q`, kw.text)}
	}
	name, err := p.expect(tString, "screen name string")
	if err != nil {
		return nil, err
	}
	props, err := p.props()
	if err != nil {
		return nil, err
	}
	s := &Screen{Name: name.text, Width: defaultWidth, Height: defaultHeight, Line: kw.line}
	for _, pr := range props {
		if pr.Name == "theme" {
			if pr.Value.Kind != Ident && pr.Value.Kind != String {
				return nil, &Error{pr.Line, "theme must be a name"}
			}
			s.Theme = pr.Value.Str
			continue
		}
		if pr.Value.Kind != Number || pr.Value.Num <= 0 {
			return nil, &Error{pr.Line, pr.Name + " must be a positive number"}
		}
		switch pr.Name {
		case "width":
			s.Width = int(pr.Value.Num)
		case "height":
			s.Height = int(pr.Value.Num)
		default:
			return nil, &Error{pr.Line, fmt.Sprintf("unknown screen property %q", pr.Name)}
		}
	}
	if _, err := p.expect(tLBrace, "{"); err != nil {
		return nil, err
	}
	if s.State, err = p.state(); err != nil {
		return nil, err
	}
	children, err := p.nodes()
	if err != nil {
		return nil, err
	}
	if len(children) != 1 {
		return nil, &Error{kw.line, fmt.Sprintf("screen %q must have exactly one root node, got %d", s.Name, len(children))}
	}
	s.Root = children[0]
	return s, nil
}

func (p *parser) block() ([]*Node, error) {
	if _, err := p.expect(tLBrace, "{"); err != nil {
		return nil, err
	}
	return p.nodes()
}

// nodes reads the rest of a block, its closing brace included.
func (p *parser) nodes() ([]*Node, error) {
	var nodes []*Node
	for p.peek().kind != tRBrace {
		n, err := p.node()
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	p.next()
	return nodes, nil
}

func (p *parser) node() (*Node, error) {
	t, err := p.expect(tIdent, "component name")
	if err != nil {
		return nil, err
	}
	n := &Node{Type: t.text, Line: t.line, Off: t.off}
	if n.Props, err = p.props(); err != nil {
		return nil, err
	}
	if p.peek().kind == tLBrace {
		if n.Children, err = p.block(); err != nil {
			return nil, err
		}
	}
	return n, nil
}

// props reads `name=value` pairs; an identifier not followed by `=` starts the next node.
func (p *parser) props() ([]Prop, error) {
	var props []Prop
	for p.peek().kind == tIdent && p.peek2().kind == tEq {
		name := p.next()
		p.next()
		t := p.next()
		var v Value
		switch t.kind {
		case tString:
			v = Value{Kind: String, Str: t.text}
		case tIdent:
			v = Value{Kind: Ident, Str: t.text}
		case tParam:
			v = Value{Kind: Param, Str: t.text}
		case tNumber:
			f, err := strconv.ParseFloat(t.text, 64)
			if err != nil {
				return nil, &Error{t.line, fmt.Sprintf("invalid number %q", t.text)}
			}
			v = Value{Kind: Number, Num: f}
		default:
			return nil, &Error{t.line, fmt.Sprintf("expected value for %s, got %q", name.text, t.text)}
		}
		for _, existing := range props {
			if existing.Name == name.text {
				return nil, &Error{name.line, fmt.Sprintf("duplicate property %q", name.text)}
			}
		}
		props = append(props, Prop{Name: name.text, Value: v, Line: name.line})
	}
	return props, nil
}
