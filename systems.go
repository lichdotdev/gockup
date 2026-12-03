package gockup

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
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
	// broken are installed design systems this build lacks, with why; the
	// source watch writes it while the window and the MCP server read it.
	brokenMu sync.Mutex
	broken   map[string]string
	// outdated is why the installed design systems this build has are not
	// their current source but the last that compiled; "" when they are.
	outdated string
	// added are the installed design systems this process started with, by
	// name, and their sources.
	added map[string]string
	// layoutMu, when set, is the window's: a render lays out only while it
	// holds it, the design systems' text shapers being the window's too.
	layoutMu sync.Locker
	// mcpURL is where the window serves MCP, "" when it does not.
	mcpURL string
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
	if why := s.problems()[name]; why != "" {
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
	for n := range s.problems() {
		names = append(names, n+" (did not build)")
	}
	return strings.Join(names, ", ")
}

func (s *systems) problems() map[string]string {
	s.brokenMu.Lock()
	defer s.brokenMu.Unlock()
	return maps.Clone(s.broken)
}

func (s *systems) outdatedWhy() string {
	s.brokenMu.Lock()
	defer s.brokenMu.Unlock()
	return s.outdated
}

// didNotBuild records why list has no current build, and reports whether this
// process has some of it from the last good one.
func (s *systems) didNotBuild(list []installed, why error) bool {
	s.brokenMu.Lock()
	defer s.brokenMu.Unlock()
	for _, in := range list {
		if _, ok := s.regs[in.Name]; ok {
			s.outdated = firstProblem(why.Error())
		} else {
			s.broken[in.Name] = why.Error()
		}
	}
	return s.outdated != ""
}

// The states of a design system. Restarting is installed but in a build this
// process is about to hand over to; removing, the other way round.
const (
	dsReady      = "ready"
	dsLastGood   = "ready, last good build"
	dsBroken     = "did not build"
	dsRestarting = "restarting"
	dsRemoving   = "removing"
)

// dsState is a design system as the window's page and list_design_systems tell it.
type dsState struct {
	Name, Source string
	Components   int
	BuiltIn      bool
	State        string
	Problem      string
}

// builtinCount is how many components every registry starts with.
var builtinCount = sync.OnceValue(func() int { return len(NewRegistry().comps) })

func (s *systems) states() []dsState {
	var list []installed
	if s.names[0] != "" { // a program that embeds gockup takes no installed ones
		list, _ = readInstalled()
	}
	source := map[string]string{}
	for _, in := range list {
		source[in.Name] = in.Source
	}
	outdated := s.outdatedWhy()
	var out []dsState
	for _, name := range s.names {
		src, listed := source[name]
		was, added := s.added[name]
		st := dsState{Name: name, Source: src, Components: len(s.regs[name].comps) - builtinCount(), BuiltIn: !listed && !added, State: dsReady}
		switch {
		case added && !listed:
			st.State, st.Source = dsRemoving, was
		case listed && outdated != "":
			st.State, st.Problem = dsLastGood, outdated
		}
		out = append(out, st)
	}
	problems := s.problems()
	for _, in := range list {
		if _, ok := s.regs[in.Name]; ok {
			continue
		}
		st := dsState{Name: in.Name, Source: in.Source, State: dsRestarting}
		if why, ok := problems[in.Name]; ok {
			st.State, st.Problem = dsBroken, firstProblem(why)
		}
		out = append(out, st)
	}
	return out
}

// firstProblem is the line of a build's output that says what is wrong.
func firstProblem(out string) string {
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "go ") && strings.HasSuffix(line, "failed:") {
			continue
		}
		return line
	}
	return strings.TrimSpace(out)
}
