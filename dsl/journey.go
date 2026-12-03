package dsl

import "fmt"

// Journey is a way through the app to try: where it starts and, when it says,
// the screen it is meant to get to.
//
//	journey "Create account" from="Login" to="Welcome"
type Journey struct {
	Name, From, To string
	Line           int
	// Source is the declaration's text, the comments above it included.
	Source string
}

func (p *parser) journey() (*Journey, error) {
	kw := p.next()
	name, err := p.expect(tString, "journey name string")
	if err != nil {
		return nil, err
	}
	props, err := p.props()
	if err != nil {
		return nil, err
	}
	j := &Journey{Name: name.text, Line: kw.line}
	for _, pr := range props {
		if pr.Name != "from" && pr.Name != "to" {
			return nil, &Error{pr.Line, fmt.Sprintf("unknown journey property %q; a journey has from and to", pr.Name)}
		}
		if pr.Value.Kind != String {
			return nil, &Error{pr.Line, pr.Name + " must be a screen's name, a string"}
		}
		if pr.Name == "from" {
			j.From = pr.Value.Str
		} else {
			j.To = pr.Value.Str
		}
	}
	if j.Name == "" || j.From == "" {
		return nil, &Error{kw.line, "a journey needs a name and the screen it starts from, from="}
	}
	return j, nil
}

// Journey returns the journey named name, or nil.
func (f *File) Journey(name string) *Journey {
	for _, j := range f.Journeys {
		if j.Name == name {
			return j
		}
	}
	return nil
}
