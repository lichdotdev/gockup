package dsl

import (
	"fmt"
	"slices"
)

// NoteStatus is where the work a note talks about stands.
type NoteStatus string

const (
	NoteTodo    NoteStatus = "todo"
	NoteDoing   NoteStatus = "doing"
	NoteDecided NoteStatus = "decided"
)

// NoteStatuses are the statuses in the order a note's editor offers them.
var NoteStatuses = []NoteStatus{NoteTodo, NoteDoing, NoteDecided}

// Note is a note on the board: context for whoever reads the project, the
// model included, such as why a screen is the way it is.
//
//	note "Note 1" on="Login" status=doing x=64 y=210 by="user" date="2026-12-01" text="…"
type Note struct {
	Name string
	// On is the screen the note is pinned to; "" leaves it free on the board.
	On     string
	Status NoteStatus
	// X and Y place the note in dp: from its screen's top left corner when
	// pinned, on the board when free.
	X, Y float64
	// By is who wrote it, "user" or "model"; Date when, as written.
	By, Date string
	Text     string
	Line     int
	// Source is the declaration's text, the comments above it included.
	Source string
}

func (p *parser) note() (*Note, error) {
	kw := p.next()
	name, err := p.expect(tString, "note name string")
	if err != nil {
		return nil, err
	}
	props, err := p.props()
	if err != nil {
		return nil, err
	}
	n := &Note{Name: name.text, Status: NoteTodo, Line: kw.line}
	for _, pr := range props {
		switch pr.Name {
		case "x", "y":
			if pr.Value.Kind != Number {
				return nil, &Error{pr.Line, pr.Name + " must be a number"}
			}
			if pr.Name == "x" {
				n.X = pr.Value.Num
			} else {
				n.Y = pr.Value.Num
			}
		case "status":
			s := NoteStatus(pr.Value.Str)
			if pr.Value.Kind != Ident && pr.Value.Kind != String || !slices.Contains(NoteStatuses, s) {
				return nil, &Error{pr.Line, fmt.Sprintf("status must be todo, doing or decided, got %s", pr.Value)}
			}
			n.Status = s
		case "on", "by", "date", "text":
			if pr.Value.Kind != String {
				return nil, &Error{pr.Line, pr.Name + " must be a string"}
			}
			switch pr.Name {
			case "on":
				n.On = pr.Value.Str
			case "by":
				n.By = pr.Value.Str
			case "date":
				n.Date = pr.Value.Str
			default:
				n.Text = pr.Value.Str
			}
		default:
			return nil, &Error{pr.Line, fmt.Sprintf("unknown note property %q; a note has on, status, x, y, by, date and text", pr.Name)}
		}
	}
	return n, nil
}

// Note returns the note named name, or nil.
func (f *File) Note(name string) *Note {
	for _, n := range f.Notes {
		if n.Name == name {
			return n
		}
	}
	return nil
}
