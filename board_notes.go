package gockup

import (
	"image"
	"image/color"
	"slices"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

const (
	// noteWidth is a note's card on the board, in dp; it scales with the zoom
	// as the frames do. noteEditWidth fits the three statuses side by side.
	noteWidth     = 220
	noteEditWidth = 280
)

var (
	noteBg        = color.NRGBA{R: 0x1c, G: 0x1c, B: 0x20, A: 0xff}
	noteBorder    = color.NRGBA{R: 0x2e, G: 0x2e, B: 0x35, A: 0xff}
	noteTextColor = color.NRGBA{R: 0xec, G: 0xec, B: 0xf0, A: 0xff}
	noteMuted     = color.NRGBA{R: 0x5c, G: 0x5c, B: 0x66, A: 0xff}
	noteAccent    = color.NRGBA{R: 0x9b, G: 0x8c, B: 0xff, A: 0xff}
	noteDelete    = color.NRGBA{R: 0xff, G: 0x5c, B: 0x5c, A: 0xff}
)

var (
	todoColor    = color.NRGBA{R: 0xa8, G: 0xa8, B: 0xb2, A: 0xff}
	doingColor   = color.NRGBA{R: 0xf5, G: 0xb1, B: 0x4c, A: 0xff}
	decidedColor = color.NRGBA{R: 0x3e, G: 0xcf, B: 0x8e, A: 0xff}
	noteSelect   = color.NRGBA{R: 0x9b, G: 0x8c, B: 0xff, A: 0x4d}
)

// noteLooks are each status's name and color, the theme's.
var noteLooks = map[dsl.NoteStatus]struct {
	label string
	color *color.NRGBA
}{
	dsl.NoteTodo:    {"To do", &todoColor},
	dsl.NoteDoing:   {"In progress", &doingColor},
	dsl.NoteDecided: {"Decided", &decidedColor},
}

// openness ranks the statuses for a frame's title, the most open first.
var openness = []dsl.NoteStatus{dsl.NoteDoing, dsl.NoteTodo, dsl.NoteDecided}

// noteDraft is a note as the board hands it to be written: at is in dp,
// from its screen's top left corner when on names one, on the board when not.
type noteDraft struct {
	// name is "" for a new note.
	name   string
	on     string
	at     f32.Point
	status dsl.NoteStatus
	text   string
}

// noteEdit is the note being written, the card turned into a field.
type noteEdit struct {
	noteDraft
	editor widget.Editor
	chips  [3]widget.Clickable
	del    widget.Clickable
	// focused is whether the editor has asked for the keys yet.
	focused bool
}

type boardNote struct {
	name string
	// place is the note's top left corner on the board, in dp.
	place f32.Point
	rect  image.Rectangle
}

// noteStatuses is, by screen, the most open status of the notes on it.
func noteStatuses(notes []*dsl.Note) map[string]dsl.NoteStatus {
	out := map[string]dsl.NoteStatus{}
	for _, n := range notes {
		if cur, ok := out[n.On]; n.On != "" && (!ok || slices.Index(openness, n.Status) < slices.Index(openness, cur)) {
			out[n.On] = n.Status
		}
	}
	return out
}

// toBoard is the board point, in dp, under p, in pixels.
func (b *board) toBoard(p f32.Point, px float32) f32.Point {
	return p.Sub(b.offset).Mul(1 / (px * b.zoom))
}

// pin is where a note whose top left corner is at p (board dp) belongs: on
// the frame it falls on, from that frame's corner, or free.
func (b *board) pin(p f32.Point, px float32) (string, f32.Point) {
	at := b.offset.Add(p.Mul(px * b.zoom)).Round()
	for _, f := range slices.Backward(b.frames) {
		if at.In(f.rect) {
			return f.name, p.Sub(f.place)
		}
	}
	return "", p
}

// startNote opens a new note at p, in pixels, with the Note tool.
func (b *board) startNote(p f32.Point, px float32) {
	on, at := b.pin(b.toBoard(p, px), px)
	b.edit = &noteEdit{noteDraft: noteDraft{on: on, at: at, status: dsl.NoteTodo}}
	b.tool, b.selNote = toolMove, ""
}

// editNote opens n's card as a field.
func (b *board) editNote(n *dsl.Note) {
	b.edit = &noteEdit{noteDraft: noteDraft{name: n.Name, on: n.On, at: f32.Pt(float32(n.X), float32(n.Y)), status: n.Status, text: n.Text}}
	b.edit.editor.SetText(n.Text)
}

// commitNote hands the note being written over to be saved.
func (b *board) commitNote() {
	if b.edit == nil {
		return
	}
	d := b.edit.noteDraft
	d.text = strings.TrimSpace(b.edit.editor.Text())
	b.noteSaved, b.edit = &d, nil
}

// cancelNote drops the note being written, as Esc does; it reports whether
// one was.
func (b *board) cancelNote() bool {
	if b.edit == nil {
		return false
	}
	b.edit = nil
	return true
}

// pressNote handles a press on the board for the notes: it reports whether
// a note took it.
func (b *board) pressNote(p f32.Point, now time.Duration) bool {
	if b.edit != nil {
		if b.editRect.Overlaps(image.Rectangle{Min: p.Round(), Max: p.Round().Add(image.Pt(1, 1))}) {
			return true
		}
		b.commitNote()
	}
	for _, n := range slices.Backward(b.notes) {
		if p.Round().In(n.rect) {
			if b.selNote == n.name && now-b.noteClickAt < doubleClick {
				b.noteOpen = n.name
			}
			b.noteGrab, b.dragAt, b.noteClickAt, b.selNote = n.name, n.place, now, n.name
			return true
		}
	}
	b.selNote = ""
	return false
}

// releaseNote ends a press on a note: a drag moves it, pinned to the frame it
// is dropped on, or free on the ground.
func (b *board) releaseNote(px float32) {
	if b.moved {
		on, at := b.pin(b.dragAt, px)
		b.noteMoved = &noteDraft{name: b.noteGrab, on: on, at: at}
	}
	b.noteGrab = ""
}

// noteKeys deletes the selected note with Delete or Backspace.
func (b *board) noteKeys(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(
			// a tag takes the focus only if it asks for focus events
			key.FocusFilter{Target: b},
			key.Filter{Focus: b, Name: key.NameDeleteBackward},
			key.Filter{Focus: b, Name: key.NameDeleteForward},
		)
		if !ok {
			return
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press && b.selNote != "" && b.edit == nil {
			b.noteDeleted, b.selNote = b.selNote, ""
		}
	}
}

// layoutNotes draws the notes over the frames, the one being written as a
// field; places are the frames' places on the board, in dp, by screen.
func (b *board) layoutNotes(gtx layout.Context, th *material.Theme, notes []*dsl.Note, places map[string]f32.Point) {
	px := pxPerDp(gtx)
	b.notes = b.notes[:0]
	if b.noteOpen != "" {
		if i := slices.IndexFunc(notes, func(n *dsl.Note) bool { return n.Name == b.noteOpen }); i >= 0 {
			b.editNote(notes[i])
		}
		b.noteOpen = ""
	}
	for _, n := range notes {
		place := f32.Pt(float32(n.X), float32(n.Y))
		if n.On != "" {
			frame, ok := places[n.On]
			if !ok {
				continue
			}
			place = place.Add(frame)
		}
		if b.noteGrab == n.Name && b.moved {
			place = b.dragAt
		}
		if b.edit != nil && b.edit.name == n.Name {
			continue
		}
		border := noteBorder
		if b.selNote == n.Name {
			border = noteAccent
		}
		rect := b.drawScaled(gtx, place, px, func(gtx layout.Context) layout.Dimensions {
			return layoutNoteCard(gtx, th, n, border)
		})
		b.notes = append(b.notes, boardNote{n.Name, place, rect})
	}
	if e := b.edit; e != nil {
		place := e.at
		if e.on != "" {
			place = place.Add(places[e.on])
		}
		b.editRect = b.drawScaled(gtx, place, px, func(gtx layout.Context) layout.Dimensions {
			return b.layoutNoteEdit(gtx, th)
		})
	}
}

// drawScaled lays w out at the board point place (dp), scaled with the zoom;
// it returns where it went, in pixels.
func (b *board) drawScaled(gtx layout.Context, place f32.Point, px float32, w layout.Widget) image.Rectangle {
	at := b.offset.Add(place.Mul(px * b.zoom))
	st := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(b.zoom, b.zoom)).Offset(at)).Push(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(noteEditWidth), gtx.Dp(2000))}
	dims := w(cgtx)
	st.Pop()
	return image.Rectangle{Min: at.Round(), Max: at.Add(layout.FPt(dims.Size).Mul(b.zoom)).Round()}
}

// layoutNoteCard is a note on the board: its status, its text, and where and
// whose it is.
func layoutNoteCard(gtx layout.Context, th *material.Theme, n *dsl.Note, border color.NRGBA) layout.Dimensions {
	look := noteLooks[n.Status]
	return noteBox(gtx, noteWidth, border, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical, Spacing: layout.SpaceEnd}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return statusLabel(gtx, th, look.label, *look.color) }),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(noteLabel(th, 14, n.Text, noteTextColor)),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(noteLabel(th, 12, noteByline(n.On, n.By, n.Date), noteMuted)),
		)
	})
}

// layoutNoteEdit is the note being written: the statuses to pick, the text,
// and Delete for a note already written.
func (b *board) layoutNoteEdit(gtx layout.Context, th *material.Theme) layout.Dimensions {
	e := b.edit
	for i, s := range dsl.NoteStatuses {
		if e.chips[i].Clicked(gtx) {
			e.status = s
		}
	}
	if e.del.Clicked(gtx) {
		b.edit.editor.SetText("")
		b.commitNote()
		return layout.Dimensions{}
	}
	if !e.focused {
		gtx.Execute(key.FocusCmd{Tag: &e.editor})
		e.focused = true
	}
	return noteBox(gtx, noteEditWidth, noteAccent, func(gtx layout.Context) layout.Dimensions {
		chips := make([]layout.FlexChild, 0, 2*len(dsl.NoteStatuses))
		for i, s := range dsl.NoteStatuses {
			chips = append(chips, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return e.chips[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return statusChip(gtx, th, s, s == e.status)
				})
			}), layout.Rigid(layout.Spacer{Width: 6}.Layout))
		}
		ed := material.Editor(th, &e.editor, "Write a note")
		ed.TextSize, ed.Color, ed.HintColor, ed.SelectionColor = 14, noteTextColor, noteMuted, noteSelect
		ed.Font.Typeface = "sans-serif"
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, chips...)
			}),
			layout.Rigid(layout.Spacer{Height: 10}.Layout),
			layout.Rigid(ed.Layout),
			layout.Rigid(layout.Spacer{Height: 10}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				right := layout.Rigid(noteLabel(th, 12, "Esc drops it", noteMuted))
				if e.name != "" {
					right = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return e.del.Layout(gtx, noteLabel(th, 12, "Delete", noteDelete))
					})
				}
				where := ""
				if e.on != "" {
					where = "On " + e.on
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, noteLabel(th, 12, where, noteMuted)),
					right,
				)
			}),
		)
	})
}

// noteBox is a note's card, width dp wide, around content.
func noteBox(gtx layout.Context, width unit.Dp, border color.NRGBA, content layout.Widget) layout.Dimensions {
	w := gtx.Dp(width)
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
	m := op.Record(gtx.Ops)
	dims := layout.Inset{Top: 10, Bottom: 12, Left: 12, Right: 12}.Layout(gtx, content)
	call := m.Stop()
	r := image.Rectangle{Max: image.Pt(w, dims.Size.Y)}
	rr := gtx.Dp(12)
	paint.FillShape(gtx.Ops, border, clip.UniformRRect(r, rr).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, noteBg, clip.UniformRRect(r.Inset(gtx.Dp(1)), rr-gtx.Dp(1)).Op(gtx.Ops))
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: r.Max}
}

func noteLabel(th *material.Theme, size unit.Sp, text string, col color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		l := material.Label(th, size, text)
		l.Color, l.Font.Typeface = col, "sans-serif"
		return l.Layout(gtx)
	}
}

// statusLabel is a status as a dot and its name in its color.
func statusLabel(gtx layout.Context, th *material.Theme, label string, col color.NRGBA) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := gtx.Dp(6)
			paint.FillShape(gtx.Ops, col, clip.Ellipse{Max: image.Pt(d, d)}.Op(gtx.Ops))
			return layout.Dimensions{Size: image.Pt(d, d)}
		}),
		layout.Rigid(layout.Spacer{Width: 6}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(th, 12, label)
			l.Color, l.Font.Typeface, l.Font.Weight = col, "sans-serif", font.Medium
			return l.Layout(gtx)
		}),
	)
}

// statusChip is a status to pick, the picked one filled in its color.
func statusChip(gtx layout.Context, th *material.Theme, s dsl.NoteStatus, picked bool) layout.Dimensions {
	look := noteLooks[s]
	tint, border := color.NRGBA{}, noteBorder
	if picked {
		tint, border = *look.color, *look.color
		tint.A, border.A = 0x1f, 0x66
	}
	m := op.Record(gtx.Ops)
	dims := layout.Inset{Top: 3, Bottom: 3, Left: 8, Right: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return statusLabel(gtx, th, look.label, *look.color)
	})
	call := m.Stop()
	r := image.Rectangle{Max: dims.Size}
	rr := dims.Size.Y / 2
	paint.FillShape(gtx.Ops, border, clip.UniformRRect(r, rr).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, noteBg, clip.UniformRRect(r.Inset(gtx.Dp(1)), rr-gtx.Dp(1)).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, tint, clip.UniformRRect(r.Inset(gtx.Dp(1)), rr-gtx.Dp(1)).Op(gtx.Ops))
	call.Add(gtx.Ops)
	return dims
}

// noteByline is where a note is and whose: "On Login · you, Dec 1".
func noteByline(on, by, date string) string {
	if by == "user" {
		by = "you"
	}
	if d, err := time.Parse(time.DateOnly, date); err == nil {
		date = d.Format("Jan 2")
	}
	var parts []string
	for _, p := range []string{by, date} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	whose := strings.Join(parts, ", ")
	if on == "" {
		return whose
	}
	if whose == "" {
		return "On " + on
	}
	return "On " + on + " · " + whose
}

// layoutTitleStatus draws status beside a frame's title, at its left middle,
// if it fits in room pixels; it reports whether it did.
func layoutTitleStatus(gtx layout.Context, th *material.Theme, s dsl.NoteStatus, at image.Point, room int) bool {
	look := noteLooks[s]
	gtx.Constraints.Min = image.Point{}
	m := op.Record(gtx.Ops)
	dims := layout.Inset{Top: 2, Bottom: 2, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return statusLabel(gtx, th, look.label, *look.color)
	})
	call := m.Stop()
	if dims.Size.X > room {
		return false
	}
	defer op.Offset(at.Sub(image.Pt(0, dims.Size.Y/2))).Push(gtx.Ops).Pop()
	tint := *look.color
	tint.A = 0x1f
	paint.FillShape(gtx.Ops, tint, clip.UniformRRect(image.Rectangle{Max: dims.Size}, dims.Size.Y/2).Op(gtx.Ops))
	call.Add(gtx.Ops)
	return true
}
