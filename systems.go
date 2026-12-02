package gockup

import (
	"fmt"
	"slices"
	"strings"
)

// System is a design system: the name projects record, and what it registers.
type System struct {
	Name     string
	Register func(*Registry)
}

// systems are the design systems of this build, the first the default; a
// project draws with the one it records.
type systems struct {
	names []string
	regs  map[string]*Registry
	// broken are installed design systems this build lacks, with why.
	broken map[string]string
}

func newSystems(list []System, src *sourceWatch) *systems {
	if len(list) == 0 {
		panic("gockup: Main needs at least one design system")
	}
	s := &systems{regs: map[string]*Registry{}, broken: map[string]string{}}
	for _, ds := range list {
		if _, dup := s.regs[ds.Name]; dup {
			panic(fmt.Sprintf("gockup: design system %q given twice", ds.Name))
		}
		r := NewRegistry()
		r.src = src
		ds.Register(r)
		s.names = append(s.names, ds.Name)
		s.regs[ds.Name] = r
	}
	return s
}

// single is a set of just r, for a program that embeds one registry.
func single(r *Registry) *systems {
	return &systems{names: []string{""}, regs: map[string]*Registry{"": r}, broken: map[string]string{}}
}

func (s *systems) first() *Registry { return s.regs[s.names[0]] }

// get is the registry of the design system name, "" for the default.
func (s *systems) get(name string) (*Registry, error) {
	if name == "" {
		name = s.names[0]
	}
	if r := s.regs[name]; r != nil {
		return r, nil
	}
	if why := s.broken[name]; why != "" {
		return nil, fmt.Errorf("design system %q did not build: %s", name, why)
	}
	if list, _ := readInstalled(); slices.ContainsFunc(list, func(in installed) bool { return in.Name == name }) {
		return nil, fmt.Errorf("design system %q is installed and gockup is restarting into the build that has it: try again in a few seconds", name)
	}
	return nil, fmt.Errorf("no design system %q; there are: %s", name, s.list())
}

// resolve is the name projects record for name: the default's for "".
func (s *systems) resolve(name string) (string, error) {
	if _, err := s.get(name); err != nil {
		return "", err
	}
	if name == "" {
		return s.names[0], nil
	}
	return name, nil
}

func (s *systems) list() string {
	names := slices.Clone(s.names)
	for n := range s.broken {
		names = append(names, n+" (did not build)")
	}
	return strings.Join(names, ", ")
}
