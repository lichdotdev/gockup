package dsl

import (
	"fmt"
	"strings"
)

// SetProp is accepted on any node: a click on it, while a journey is tried,
// gives one of the screen's states a value, set="error=yes".
const SetProp = "set"

// WhenNode has its children only while the screen's states have the values
// it is written with, When error=yes { … }.
const WhenNode = "When"

// Plain is the value as text, the way states compare.
func (v Value) Plain() string {
	if v.Kind == Number {
		return v.String()
	}
	return v.Str
}

// ParseSet reads a set's value, the state's name and what it becomes.
func ParseSet(s string) (name, value string, ok bool) {
	name, value, ok = strings.Cut(s, "=")
	return name, value, ok && name != ""
}

// StateOf is what the screen's state name starts as.
func (s *Screen) StateOf(name string) (value string, ok bool) {
	for _, p := range s.State {
		if p.Name == name {
			return p.Value.Plain(), true
		}
	}
	return "", false
}

// state reads the states a screen's body starts with, state error=no step=1.
func (p *parser) state() ([]Prop, error) {
	var all []Prop
	for p.peek().kind == tIdent && p.peek().text == "state" {
		kw := p.next()
		props, err := p.props()
		if err != nil {
			return nil, err
		}
		if len(props) == 0 {
			return nil, &Error{kw.line, "state needs a name and the value it starts with: state error=no"}
		}
		for _, pr := range props {
			if pr.Value.Kind == Param {
				return nil, &Error{pr.Line, fmt.Sprintf("state %s must start with a value, got %s", pr.Name, pr.Value)}
			}
			for _, had := range all {
				if had.Name == pr.Name {
					return nil, &Error{pr.Line, fmt.Sprintf("duplicate state %q", pr.Name)}
				}
			}
			all = append(all, pr)
		}
	}
	return all, nil
}
