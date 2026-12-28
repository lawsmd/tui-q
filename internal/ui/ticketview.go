package ui

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/lawsmd/tui-q/ext"
	"github.com/lawsmd/tui-q/ticket"
)

// Ticket view layout limits.
const (
	// The sidebar beside the main column is as wide as its widest label
	// or word, within these bounds. Longer text wraps.
	sidebarMinWidth = 16
	sidebarMaxWidth = 24
	// sideValueRows is the most lines one value of a sidebar field wraps
	// onto, and sideTitleRows the most the title of a linked ticket does.
	// Longer text is cut.
	sideValueRows = 3
	sideTitleRows = 2
	// The sidebar sits beside the main column at this width and above, and
	// over it below.
	sideBySideWidth = 90
	// titleRows is the most lines the title is given.
	titleRows = 3
	// minColumnRows is the fewest rows the main column has under a title
	// that stays in place.
	minColumnRows = 4
)

// editMark follows the label of a field that can be clicked to change it.
const editMark = " ▾"

// renameMark follows the title of a ticket that can be renamed.
const renameMark = " ✎"

// copyControl is set into the top border of a comment, at its right end,
// and copies the comment. minCommentTitle is the cells of title a border
// must still have room for to be given the control.
const (
	copyControl = " copy "
	// copyMark follows the label of a sidebar field that a click copies.
	copyMark        = " (click to copy)"
	minCommentTitle = 12
)

// ticketTab is one open ticket.
type ticketTab struct {
	// src is the source the ticket came from.
	src *source
	t   ticket.Ticket
	// transitions are the moves open to the ticket, loaded with it.
	transitions []ticket.Transition
	loading     bool
	// offset is the first line drawn of the main column, or of the whole
	// body when the sidebar is not beside it.
	offset int
	// sideOffset is the first line of the sidebar drawn when it is beside
	// the main column, and sideX the screen column it started at in the
	// last frame. sideX is 0 when the sidebar is not beside the main column.
	sideOffset int
	// sideFoot is the first line of the buttons that end the sidebar, or 0
	// when it ends with something else.
	sideFoot int
	sideX    int
	// mainArea and sideArea are where the scrolling columns were in the
	// last frame: the main column, or the whole body when the sidebar is
	// not beside it, and the sidebar when it is. Text selected with the
	// mouse stays in the one it began in. mainView is the part of mainArea
	// that a comment box pinned to the edge of the column leaves to the
	// ticket, and the same as mainArea without one.
	mainArea, mainView, sideArea area
	// boxRows is how many rows the editor of the comment box had when the
	// box was last placed.
	boxRows int

	// main caches the rendered main column for one width, with the place
	// of each clickable label in it. Rendering Markdown on every frame
	// would make scrolling slow. mainBox is the line the comment box goes
	// before: under the heading of the comments, beside the newest. mainLoading is whether the ticket was
	// still loading then, which changes what an empty comments section says.
	main        []string
	mainLabels  []labelLine
	mainBox     int
	mainWidth   int
	mainLoading bool
	// mainSplit is whether the cached column leaves the description out,
	// as it does for a ticket whose description is edited in place.
	mainSplit bool

	// part is the part on screen of a ticket whose description is edited
	// in place: the description, or the rest of the ticket.
	part int

	// fields are the names of the fields that can be clicked in the last
	// frame drawn. A field layer's index points into it.
	fields []string
	// fieldAt is where the label of each field that can be clicked was
	// drawn in the last frame, with the width of the column it is in.
	fieldAt map[string]area
	// files are the IDs of the attachments that can be clicked in the last
	// frame drawn. A file layer's index points into it.
	files []string
	// sects are the instance's sections, by their place in the model's
	// list, and sectHits the section lines that can be clicked in the last
	// frame drawn. A section layer's index points into sectHits.
	sects    []sectState
	sectHits []sectHit
}

// labelLine is something clickable in a column: the label of an editable
// field, with the line it is drawn on and how far along the line it
// starts. One with a file is the line of an attachment that can be opened,
// and file is the attachment's ID. One with none of the marks below, and
// neither a name nor a file, is the control for the order of the comments.
//
// One with copies set is the copy control on the border of a comment, and
// comment is the place of that comment among the ticket's.
//
// One with pic set is no label: it is the rows of blank cells a picture is
// drawn over, w by h cells from the line down. room is the columns the
// picture was given to fit in.
type labelLine struct {
	name string
	file string
	line int
	x    int
	text string

	pic        bool
	w, h, room int

	copies  bool
	comment int

	// act marks a line of an instance's section that has actions: line
	// sline of section sect.
	act         bool
	sect, sline int

	// button marks a row of the button of the instance's action number
	// action, drawn in the sidebar.
	button bool
	action int

	// link marks the key of a linked ticket: the link at place linked
	// among the ticket's.
	link   bool
	linked int

	// part marks the switch to part number partN of a ticket whose
	// description is edited in place.
	part  bool
	partN int
}

// set replaces the ticket and drops the rendered cache.
func (tab *ticketTab) set(t ticket.Ticket) {
	tab.t = t
	tab.main = nil
}

// shows reports whether a field belongs in the view of this ticket. A
// custom field with no value that the ticket's edit screen does not have
// is left out: the platform does not show it on this kind of ticket.
func (tab *ticketTab) shows(name string) bool {
	if ticket.BuiltIn(name) || tab.t.Field(name).String() != "" {
		return true
	}
	_, ok := tab.t.Spec(name)
	return ok
}

// layers draws the ticket: a row of buttons, then the title, the main
// column and the sidebar, the comment box under the heading of the
// comments, with a clickable layer over the label of each
// field that can be changed. In a wide pane the title and the sidebar stay
// in place while the main column scrolls. In a narrow one the title, the
// sidebar and the main column scroll as one column. A comment box that is
// written in or holds text stays in view as the column scrolls (placeBox).
func (tab *ticketTab) layers(m *Model, a area) []*lipgloss.Layer {
	src := tab.src
	s := m.styles
	layers := []*lipgloss.Layer{}

	x := a.x + 1
	button := func(id, text string) {
		b := s.Button.Render(text)
		if x+lipgloss.Width(b) > a.x+a.w {
			return
		}
		layers = append(layers, lipgloss.NewLayer(b).ID(id).X(x).Y(a.y).Z(zItem))
		x += lipgloss.Width(b) + 1
	}
	if tab.t.URL != "" {
		button(idOpen, strings.ToLower(openName(tab.t)))
		button(idCopyLink, "copy link")
	}
	if len(tab.transitions) > 0 {
		button(idMove, "move"+editMark)
	}
	if tab.editable(ticket.FieldAssignee) {
		button(idAssign, "assign"+editMark)
	}
	for _, i := range m.actionsFor(src, tab.t) {
		if !tab.inSidebar(m, src.actions[i]) {
			button(layerID(idAction, i), src.actions[i].Name)
		}
	}
	// The word is left out where the buttons leave it no room: a layer that
	// passes the edge of the pane makes the frame wider than the pane.
	if note := s.Faint.Render("loading..."); tab.loading && x+lipgloss.Width(note) <= a.x+a.w {
		layers = append(layers, lipgloss.NewLayer(note).X(x).Y(a.y).Z(zScenery))
	}

	body := ticketBody(a)
	tab.fields, tab.files, tab.sectHits = nil, nil, nil
	tab.fieldAt = map[string]area{}
	tab.sideX = 0
	tab.mainArea, tab.mainView, tab.sideArea = area{}, area{}, area{}
	if body.h <= 0 || body.w <= 0 {
		return layers
	}

	// column draws the lines of one scrolling column in the area c, from
	// the line offset down, and puts a clickable layer over each label in
	// view. It returns the offset, held to the lines there are.
	column := func(c area, lines []string, labels []labelLine, offset int) int {
		offset = clamp(offset, 0, len(lines)-c.h)
		if c.h <= 0 || len(lines) == 0 {
			return offset
		}
		end := min(offset+c.h, len(lines))
		text := strings.Join(lines[offset:end], "\n")
		layers = append(layers, lipgloss.NewLayer(text).X(c.x).Y(c.y).Z(zScenery))
		for _, l := range labels {
			row := l.line - offset
			if !l.pic && (row < 0 || row >= c.h) {
				continue
			}
			id := idCommentOrder
			switch {
			case l.pic:
				// The rows of a picture open it, as its line does. Only the
				// rows in view have a layer.
				top, bottom := max(row, 0), min(row+l.h, c.h)
				if bottom > top {
					cells := strings.TrimSuffix(strings.Repeat(s.Picture.Render(strings.Repeat(" ", l.w))+"\n", bottom-top), "\n")
					layers = append(layers, lipgloss.NewLayer(cells).ID(layerID(idFile, len(tab.files))).X(c.x+l.x).Y(c.y+top).Z(zItem))
					tab.files = append(tab.files, l.file)
				}
				continue
			case l.copies:
				id = layerID(idCommentCopy, l.comment)
			case l.button:
				id = layerID(idAction, l.action)
			case l.link:
				id = layerID(idLink, l.linked)
			case l.part:
				id = layerID(idPart, l.partN)
			case l.act:
				id = layerID(idSection, len(tab.sectHits))
				tab.sectHits = append(tab.sectHits, sectHit{l.sect, l.sline})
			case l.file != "":
				id = layerID(idFile, len(tab.files))
				tab.files = append(tab.files, l.file)
			case l.name != "":
				id = layerID(idField, len(tab.fields))
				tab.fields = append(tab.fields, l.name)
				tab.fieldAt[l.name] = area{x: c.x + l.x, y: c.y + row, w: c.w - l.x, h: 1}
			}
			layers = append(layers, lipgloss.NewLayer(l.text).ID(id).X(c.x+l.x).Y(c.y+row).Z(zItem))
		}
		return offset
	}

	col, box := tab.boxedColumn(m, a)
	if len(col.head) > 0 {
		column(area{body.x, body.y, body.w, len(col.head)}, col.head, col.headLabels, 0)
	}
	c := col.a
	if c.h <= 0 {
		return layers
	}
	// What can be clicked on the border of the comment box is drawn over it.
	if box.on {
		layers = append(layers, m.composerLayers(tab.src, tab.t, box)...)
	}
	if col.editor {
		// The editor scrolls its own text. The column keeps the place it
		// has among the comments.
		column(c, col.lines, nil, 0)
	} else {
		// Beside a pinned box the lines keep the rows they have without it,
		// and only those in the view are drawn, with what can be clicked in
		// them.
		over := col.view.y - c.y
		tab.offset = column(col.view, col.lines, col.labels, tab.offset+over) - over
		tab.mainArea, tab.mainView = c, col.view
		if box.pinned {
			rows := s.composerLines(c.w, box.all.h-boxBorders)[:box.all.h]
			layers = append(layers, lipgloss.NewLayer(strings.Join(rows, "\n")).X(box.all.x).Y(box.all.y).Z(zScenery))
		}
	}
	if !col.side {
		return layers
	}

	// A space, the dividing line, a space, the sidebar.
	divider := strings.TrimSuffix(strings.Repeat(s.Rule.Render("│")+"\n", c.h), "\n")
	layers = append(layers, lipgloss.NewLayer(divider).X(c.x+c.w+1).Y(c.y).Z(zScenery))

	tab.sideX = c.x + c.w + 3
	sw := tab.sideWidth(m)
	right, rightLabels := tab.sidebarLines(m, sw)
	tab.sideArea = area{tab.sideX, c.y, sw, c.h}
	fields := tab.sideArea
	if first := tab.sideFoot; first > 0 && len(right) > c.h {
		// The buttons at the end stay at the foot of the pane, under a
		// blank row, and the lines over them scroll.
		foot := right[first : len(right)-1]
		if rows := c.h - len(foot) - 1; rows >= minColumnRows {
			var footLabels []labelLine
			for _, l := range rightLabels {
				if l.line >= first {
					l.line -= first
					footLabels = append(footLabels, l)
				}
			}
			column(area{tab.sideX, c.y + rows + 1, sw, len(foot)}, foot, footLabels, 0)
			fields.h, right = rows, right[:first-1]
		}
	}
	tab.sideOffset = column(fields, right, rightLabels, tab.sideOffset)
	return layers
}

// mainCol is the main column of a ticket view: what scrolls, and what stays
// in place over it.
type mainCol struct {
	// a is where the column is. It has no height when the pane has no
	// room for a ticket.
	a      area
	lines  []string
	labels []labelLine
	// view is the part of a where the lines are seen: all of it, or what a
	// pinned comment box leaves. The lines keep their rows in a.
	view area
	// head holds the lines that stay in place over the column, with what
	// can be clicked in them. A pane too narrow or too short for that has
	// none, and the title scrolls with the rest.
	head       []string
	headLabels []labelLine
	// side says the sidebar is beside the column. Without it the sidebar
	// is among the lines of the column.
	side bool
	// box is the line the comment box goes before, or -1 for a column
	// that has none.
	box int
	// editor says the column is the editor of the description: a is the
	// rectangle the editor is drawn in, and the lines are what its cells
	// hold under the image.
	editor bool
}

// boxedColumn is mainColumn with the comment box in it. The box has its
// lines among those of the column and scrolls with them, and the labels
// after it are moved down by its lines. A pinned box keeps those lines, and
// is drawn over the edge of the column that the view leaves out.
func (tab *ticketTab) boxedColumn(m *Model, a area) (mainCol, boxPlace) {
	col := tab.mainColumn(m, a)
	col.view = col.a
	if col.a.h <= 0 || col.box < 0 {
		return col, boxPlace{}
	}
	at := col.box
	box := tab.placeBox(m, col.a, len(col.lines), at)
	if box.on {
		col.view = box.view
		col.lines = slices.Concat(col.lines[:at], m.styles.composerLines(col.a.w, box.rows), col.lines[at:])
		col.labels = slices.Clone(col.labels)
		for i := range col.labels {
			if col.labels[i].line >= at {
				col.labels[i].line += box.rows + boxLines
			}
		}
	}
	return col, box
}

// mainColumn is the scrolling column that holds the main fields of the
// ticket. In a narrow pane the column is the whole body and nothing stays
// in place over it. In a wide one the title stays in place, and the
// sidebar is beside the column.
//
// A ticket whose description is edited in place (ticketTab.edits) has two
// parts, and a row of switches under the title that stays in place with
// it. The description is one part: the column is then the editor, which
// fills it. The other part is the rest of the ticket, with the comments
// and the comment box, and in a narrow pane the sidebar.
func (tab *ticketTab) mainColumn(m *Model, a area) mainCol {
	body := ticketBody(a)
	if body.h <= 0 || body.w <= 0 {
		return mainCol{box: -1}
	}
	title, titleLabels := tab.titleLines(m, body.w)
	wide := body.w >= sideBySideWidth
	if tab.edits(m) {
		head, headLabels := tab.partRow(m, title, titleLabels, body.w)
		if body.h-len(head) >= minColumnRows {
			col := mainCol{head: head, headLabels: headLabels, side: wide, box: -1}
			col.a = area{x: body.x, y: body.y + len(head), w: body.w, h: body.h - len(head)}
			if wide {
				col.a.w = body.w - tab.sideWidth(m) - 3
			}
			if tab.part == partBody {
				col.editor = true
				col.lines = m.bodyLines(tab, col.a)
				return col
			}
			col.lines, col.labels = tab.mainLines(m, col.a.w, true)
			col.box = tab.mainBox
			if !wide {
				side, sideLabels := tab.sidebarLines(m, body.w)
				col.lines, col.labels = stack(nil, nil, side, sideLabels, col.lines, col.labels)
				col.box += len(side)
			}
			return col
		}
	}
	// A pane too short to hold the title over a column of its own scrolls
	// the title with the rest, as a narrow one does.
	if !wide || body.h-len(title) < minColumnRows {
		side, sideLabels := tab.sidebarLines(m, body.w)
		main, mainLabels := tab.mainLines(m, body.w, false)
		col := mainCol{a: body, box: len(title) + len(side) + tab.mainBox}
		col.lines, col.labels = stack(title, titleLabels, side, sideLabels, main, mainLabels)
		return col
	}
	head := title
	if head == nil {
		head = []string{}
	}
	col := mainCol{head: head, headLabels: titleLabels, side: true}
	col.a = area{x: body.x, y: body.y + len(head), w: body.w - tab.sideWidth(m) - 3, h: body.h - len(head)}
	col.lines, col.labels = tab.mainLines(m, col.a.w, false)
	col.box = tab.mainBox
	return col
}

// stack puts the lines of three parts of a column one under the other, and
// moves the labels of each part down to where its lines are.
func stack(a []string, al []labelLine, b []string, bl []labelLine, c []string, cl []labelLine) ([]string, []labelLine) {
	var lines []string
	var labels []labelLine
	for _, part := range []struct {
		lines  []string
		labels []labelLine
	}{{a, al}, {b, bl}, {c, cl}} {
		for _, l := range part.labels {
			l.line += len(lines)
			labels = append(labels, l)
		}
		lines = append(lines, part.lines...)
	}
	return lines, labels
}

// pad extends a styled line with spaces to w cells.
func pad(s string, w int) string {
	if gap := w - lipgloss.Width(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return s
}

// labelFor renders the label of a field w cells wide, with the edit mark
// when the field can be changed.
func (tab *ticketTab) labelFor(m *Model, name string, w int) string {
	src := tab.src
	label := src.label(name)
	if tab.editable(name) {
		label += editMark
	}
	return m.styles.Label.Render(fit(label, w))
}

// titleLines is the key and title of the ticket over one blank line, when
// the profile puts the title in the main column. A title that wraps onto
// more than titleRows lines is cut. When the title can be changed, a pencil
// follows it, and the pencil is the one label.
func (tab *ticketTab) titleLines(m *Model, w int) ([]string, []labelLine) {
	src := tab.src
	if !slices.Contains(src.prof.Ticket.Main, ticket.FieldTitle) {
		return nil, nil
	}
	mark := lipgloss.Width(renameMark)
	edit := tab.editable(ticket.FieldTitle) && w > mark+1
	if edit {
		w -= mark
	}
	text := tab.t.Key + "  " + tab.t.Field(ticket.FieldTitle).String()
	lines := strings.Split(lipgloss.Wrap(text, w, ""), "\n")
	if len(lines) > titleRows {
		last := strings.Join(lines[titleRows-1:], " ")
		lines = append(lines[:titleRows-1], ansi.Truncate(last, w, "…"))
	}
	var labels []labelLine
	if edit {
		last := len(lines) - 1
		labels = []labelLine{{
			name: ticket.FieldTitle,
			line: last,
			x:    lipgloss.Width(lines[last]) + 1,
			text: m.styles.Label.Render(strings.TrimSpace(renameMark)),
		}}
	}
	for i, line := range lines {
		lines[i] = m.styles.Title.Render(line)
	}
	return append(lines, ""), labels
}

// mainLines is the main column: the profile's main fields in order under a
// rule each, then the comments when the profile asks for them. The title
// is drawn by titleLines. With split set the description is left out: the
// ticket shows it in an editor of its own.
func (tab *ticketTab) mainLines(m *Model, w int, split bool) ([]string, []labelLine) {
	src := tab.src
	if tab.main != nil && tab.mainWidth == w && tab.mainLoading == tab.loading && tab.mainSplit == split {
		return tab.main, tab.mainLabels
	}
	s := m.styles
	lines := []string{}
	var labels []labelLine
	add := func(text string) {
		lines = append(lines, strings.Split(lipgloss.Wrap(text, w, ""), "\n")...)
	}
	// markdown renders text width cells wide and gives the lines of the
	// pictures in it that can be opened as labels. at is the line of the
	// column the first line of the text goes on, and x how far along the
	// column the text starts.
	//
	// A picture that is ready to draw gets rows of blank cells under the
	// line that names it, the first time the text shows it, and an entry
	// in the labels that says where they are.
	drawn := map[string]bool{}
	markdown := func(text string, width, at, x int) []string {
		out, files := s.markdownFiles(text, width)
		added := 0
		for _, f := range files {
			if !m.canOpen(src, tab.t, f.id) || f.text == "" {
				continue
			}
			line := f.line + added
			labels = append(labels, labelLine{file: f.id, line: at + line, x: x + f.x, text: s.Label.Render(f.text)})
			pic := m.pictureOf(src, tab.t.ID, f.id)
			if pic == nil || drawn[f.id] {
				continue
			}
			// The margin is left free on the right as well, which keeps
			// the rows inside a comment whichever way its margin is cut.
			room := width - f.x - markdownMargin
			pw, ph := pic.Fit(room, pictureRows)
			if pw < 1 || ph < 1 {
				continue
			}
			drawn[f.id] = true
			row := strings.Repeat(" ", f.x) + s.Picture.Render(strings.Repeat(" ", pw))
			out = slices.Insert(out, line+1, slices.Repeat([]string{row}, ph)...)
			labels = append(labels, labelLine{file: f.id, pic: true, line: at + line + 1, x: x + f.x, w: pw, h: ph, room: room})
			added += ph
		}
		return out
	}
	for _, name := range src.prof.Ticket.Main {
		if name == ticket.FieldTitle || !tab.shows(name) || split && name == ticket.FieldBody {
			continue
		}
		value := tab.t.Field(name).String()
		label := src.label(name)
		empty := "none"
		if name == ticket.FieldBody {
			empty = "(no description)"
			value = ticket.NameFiles(value, tab.t.Attachments)
		} else if tab.editable(name) {
			label += editMark
			text := s.Section.Render(ruleTitle(label, w))
			labels = append(labels, labelLine{name: name, line: len(lines), x: ruleIndent, text: text})
		}
		lines = append(lines, s.rule(label, w), "")
		if value == "" {
			add(s.Faint.Render(empty))
		} else {
			lines = append(lines, markdown(value, w, len(lines), 0)...)
		}
		lines = append(lines, "")
	}
	// The comment box goes under the heading of the comments, beside the
	// newest comment: before the comments when the newest is first, after
	// them when it is last. Without comments in the profile it ends the
	// column.
	tab.mainBox = len(lines)
	if src.prof.Ticket.Comments && len(tab.t.Comments) == 0 {
		// A ticket opened from a queue carries no comments until its full
		// load returns, so say so rather than claim there are none.
		empty := "No comments yet."
		if tab.loading {
			empty = "loading..."
		}
		lines = append(lines, s.rule("Comments", w), "")
		tab.mainBox = len(lines)
		lines = append(lines, s.Faint.Render(empty), "")
	}
	if src.prof.Ticket.Comments && len(tab.t.Comments) > 0 {
		oldestFirst := src.prefs.CommentsOldestFirst
		// The comments are drawn in order of age. Each keeps its place
		// among the ticket's, which is how its copy control names it.
		order := make([]int, len(tab.t.Comments))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(a, b int) int {
			ca, cb := tab.t.Comments[a].Created, tab.t.Comments[b].Created
			if oldestFirst {
				return ca.Compare(cb)
			}
			return cb.Compare(ca)
		})

		heading := fmt.Sprintf("Comments (%d)", len(order))
		// The control for the order sits at the right end of the rule,
		// when the rule has room for it after the heading.
		control := " newest first" + editMark + " "
		if oldestFirst {
			control = " oldest first" + editMark + " "
		}
		if x := w - lipgloss.Width(control) - 2; x >= ruleIndent+lipgloss.Width(heading)+2 {
			labels = append(labels, labelLine{line: len(lines), x: x, text: s.Label.Render(control)})
		}
		lines = append(lines, s.rule(heading, w), "")
		tab.mainBox = len(lines)

		colours := commenterColours(tab.t.Comments, s.Commenters)
		for i, n := range order {
			if i > 0 {
				lines = append(lines, "") // a blank line between comments
			}
			c := tab.t.Comments[n]
			author, border := s.CommentAuthor, s.CommentBorder
			if colour, ok := colours[c.Author]; ok {
				author, border = author.Foreground(colour), border.Foreground(colour)
			}
			title := author.Render(c.Author) +
				s.Faint.Render(" · "+c.Created.Local().Format("2006-01-02 15:04"))
			if c.Kind != "" {
				title += s.Faint.Render(" · ") + s.Label.Render(c.Kind)
			}
			// The copy control sits at the right end of the top border,
			// and the title is cut to leave a cell of border before it. A
			// border too narrow for both has the title alone.
			if x := w - lipgloss.Width(copyControl) - 2; x-ruleIndent-2 >= minCommentTitle {
				title = ansi.Truncate(title, x-ruleIndent-2, "…")
				labels = append(labels, labelLine{copies: true, comment: n, line: len(lines), x: x, text: s.Label.Render(copyControl)})
			}
			// Inside the box the text starts one line down, after the
			// border and a space, with the margin of the Markdown cut off.
			first := len(labels)
			text := unindent(markdown(c.Body, w-4+markdownMargin, len(lines)+1, 2-markdownMargin), markdownMargin)
			for i, line := range text {
				text[i] = pad(line, w-4)
			}
			// unindent keeps the margin when some line has text in it, so
			// each label is put where its text ended up.
			for i := first; i < len(labels); i++ {
				if labels[i].pic {
					labels[i].x = labels[i-1].x // under the line that names it
					continue
				}
				line := ansi.Strip(text[labels[i].line-len(lines)-1])
				if at := strings.Index(line, ansi.Strip(labels[i].text)); at >= 0 {
					labels[i].x = 2 + ansi.StringWidth(line[:at])
				}
			}
			lines = append(lines, titledBox(title, text, w, border)...)
		}
		if oldestFirst {
			tab.mainBox = len(lines)
		}
	}
	tab.main, tab.mainLabels, tab.mainWidth, tab.mainLoading, tab.mainSplit = lines, labels, w, tab.loading, split
	m.drawnWidth.Store(int64(w))
	return lines, labels
}

// prewarm renders the Markdown of a ticket that has just been read, so the
// interface finds it rendered when it draws the ticket and does not stop to
// render it. It runs in the command that read the ticket, off the UI
// goroutine. The width is the one a main column was last drawn at. A
// ticket drawn at another width is rendered when it is drawn, as before.
func (m *Model) prewarm(src *source, t ticket.Ticket) {
	w := int(m.drawnWidth.Load())
	if w < 1 {
		return
	}
	for _, name := range src.prof.Ticket.Main {
		if name == ticket.FieldTitle {
			continue
		}
		if value := t.Field(name).String(); value != "" {
			m.styles.markdownFiles(value, w)
		}
	}
	if src.prof.Ticket.Comments {
		for _, c := range t.Comments {
			m.styles.markdownFiles(c.Body, w-4+markdownMargin)
		}
	}
}

// commenterColours gives each author in comments a colour from palette. The
// author of the oldest comment gets the first colour, the next new author
// the second, and the palette is used again from the start when the authors
// outnumber it. An author keeps one colour whichever way the comments are
// shown. The map is empty when the palette is.
func commenterColours(comments []ticket.Comment, palette []color.Color) map[string]color.Color {
	colours := map[string]color.Color{}
	if len(palette) == 0 {
		return colours
	}
	byAge := slices.Clone(comments)
	slices.SortStableFunc(byAge, func(a, b ticket.Comment) int {
		return a.Created.Compare(b.Created)
	})
	for _, c := range byAge {
		if _, ok := colours[c.Author]; !ok {
			colours[c.Author] = palette[len(colours)%len(palette)]
		}
	}
	return colours
}

// sidebarLines is the instance's sections, then the profile's sidebar
// fields and the instance's under a rule, a label over each value, then
// the buttons of the actions placed under the fields, then the tickets
// this one is linked to.
func (tab *ticketTab) sidebarLines(m *Model, w int) ([]string, []labelLine) {
	s := m.styles
	lines, labels := tab.sectionLines(m, w)
	lines = append(lines, s.rule(ext.DetailsSection, w), "")
	for _, name := range tab.sideFields(m) {
		if !tab.shows(name) {
			continue
		}
		text := tab.labelFor(m, name, w)
		copies := tab.copies(name)
		if copies {
			text = s.Label.Render(fit(tab.src.label(name)+copyMark, w))
		}
		if copies || tab.editable(name) {
			labels = append(labels, labelLine{name: name, line: len(lines), text: text})
		}
		lines = append(lines, text)
		for _, value := range tab.sideValues(m, name) {
			for _, part := range wrapCut(value, w, sideValueRows) {
				if copies {
					labels = append(labels, labelLine{name: name, line: len(lines), text: part})
				}
				lines = append(lines, part)
			}
		}
		lines = append(lines, "")
	}
	fields := len(lines)
	lines, labels = tab.sideButtons(m, ext.DetailsSection, w, lines, labels)
	tab.sideFoot = 0
	if len(lines) > fields && !tab.showsLinks(m) {
		tab.sideFoot = fields
	}
	return tab.linkLines(m, w, lines, labels)
}

// copies reports whether a click on a sidebar field copies its value: the
// profile says so and the ticket has one.
func (tab *ticketTab) copies(name string) bool {
	return tab.src.prof.Fields[name].Copy && tab.t.Field(name).String() != ""
}

// sideFields names the fields of the sidebar for this ticket: the
// profile's, then the instance's that apply to the ticket and are not
// already there.
func (tab *ticketTab) sideFields(m *Model) []string {
	src := tab.src
	names := src.prof.Ticket.Sidebar
	for _, f := range src.fields {
		if f.Applies != nil && !f.Applies(tab.t) {
			continue
		}
		for _, name := range f.Names {
			if !slices.Contains(names, name) {
				// Clipped, so the profile's own list is never written to.
				names = append(slices.Clip(names), name)
			}
		}
	}
	return names
}

// linksSection is the title of the sidebar section that lists the tickets
// a ticket is linked to.
const linksSection = "Links"

// showsLinks reports whether the sidebar lists the tickets this one is
// linked to: the profile asks for them and the ticket has some.
func (tab *ticketTab) showsLinks(m *Model) bool {
	src := tab.src
	return src.prof.Ticket.Links && len(tab.t.Links) > 0
}

// relationOf is what a link says the other ticket is to this one, or a
// word to stand for it on a platform that does not say.
func relationOf(l ticket.Link) string {
	if l.Relation == "" {
		return "linked to"
	}
	return l.Relation
}

// linkGroups gathers the places of a ticket's links by what each link is
// to the ticket, in the order the platform first gave each relation.
func linkGroups(links []ticket.Link) [][]int {
	var groups [][]int
	at := map[string]int{}
	for i, l := range links {
		g, ok := at[relationOf(l)]
		if !ok {
			g = len(groups)
			at[relationOf(l)] = g
			groups = append(groups, nil)
		}
		groups[g] = append(groups[g], i)
	}
	return groups
}

// linkKey is the lines of a linked ticket that name it: its key, which
// can be clicked, and its status after it, or on the next line, cut to the
// width, when it does not fit beside the key.
func (tab *ticketTab) linkKey(m *Model, l ticket.Link, w int) (key string, lines []string) {
	key = m.styles.CardKey.Render(ansi.Truncate(l.Key, w, "…"))
	switch {
	case l.Status == "":
		return key, []string{key}
	case lipgloss.Width(key)+2+lipgloss.Width(l.Status) <= w:
		return key, []string{key + "  " + l.Status}
	}
	return key, []string{key, ansi.Truncate(l.Status, w, "…")}
}

// linkLines adds the tickets this one is linked to under a rule of their
// own: each relation as a label, and under it the tickets that have it,
// the key and status of each and its title on up to
// sideTitleRows lines under it. A click on a key opens that ticket in a tab.
func (tab *ticketTab) linkLines(m *Model, w int, lines []string, labels []labelLine) ([]string, []labelLine) {
	if !tab.showsLinks(m) {
		return lines, labels
	}
	s := m.styles
	lines = append(lines, s.rule(linksSection, w), "")
	for _, group := range linkGroups(tab.t.Links) {
		lines = append(lines, s.Label.Render(fit(relationOf(tab.t.Links[group[0]]), w)))
		for _, i := range group {
			l := tab.t.Links[i]
			key, named := tab.linkKey(m, l, w)
			labels = append(labels, labelLine{link: true, linked: i, line: len(lines), text: key})
			lines = append(lines, named...)
			for _, part := range wrapCut(l.Title, w, sideTitleRows) {
				lines = append(lines, s.Faint.Render(part))
			}
		}
		lines = append(lines, "")
	}
	return lines, labels
}

// sideValues is the value of a sidebar field as lines: one per item of a
// list, so a list takes height and not width, or "none" when it is empty.
func (tab *ticketTab) sideValues(m *Model, name string) []string {
	src := tab.src
	v := tab.t.Field(name)
	if len(v.Items) > 0 {
		return v.Items
	}
	if value := m.withIcon(src, name, v.String()); value != "" {
		return []string{value}
	}
	return []string{m.styles.Faint.Render("none")}
}

// sideButtons adds the buttons of the actions placed under a sidebar
// section to its lines, one under another, each followed by a blank line.
// A name too long for the width wraps inside its button.
func (tab *ticketTab) sideButtons(m *Model, section string, w int, lines []string, labels []labelLine) ([]string, []labelLine) {
	src := tab.src
	s := m.styles
	inner := w - s.Button.GetHorizontalFrameSize()
	if inner < 1 {
		return lines, labels
	}
	for _, i := range m.actionsFor(src, tab.t) {
		a := src.actions[i]
		if a.Section != section || !tab.inSidebar(m, a) {
			continue
		}
		parts := strings.Split(lipgloss.Wrap(a.Name, inner, ""), "\n")
		bw := 0
		for _, p := range parts {
			bw = max(bw, lipgloss.Width(p))
		}
		for _, p := range parts {
			text := s.Button.Render(pad(p, bw))
			labels = append(labels, labelLine{button: true, action: i, line: len(lines), text: text})
			lines = append(lines, text)
		}
		lines = append(lines, "")
	}
	return lines, labels
}

// inSidebar reports whether an action's button is drawn in the sidebar: it
// names a section that is shown for the ticket.
func (tab *ticketTab) inSidebar(m *Model, a ext.Action) bool {
	src := tab.src
	if a.Section == "" {
		return false
	}
	if a.Section == ext.DetailsSection {
		return true
	}
	for i, st := range tab.sects {
		if st.shown && i < len(src.sections) && src.sections[i].Title == a.Section {
			return true
		}
	}
	return false
}

// sideWidth is the width of the sidebar beside the main column: that of
// its widest rule title, label, clickable line or key of a linked ticket,
// or of the longest word of a value, a button or a plain line of an
// instance's section, which wrap, between sidebarMinWidth and
// sidebarMaxWidth. The status and title of a linked ticket do not count:
// they are cut or wrapped to the width.
func (tab *ticketTab) sideWidth(m *Model) int {
	src := tab.src
	need := 0
	fits := func(n int) { need = max(need, n) }
	for i, st := range tab.sects {
		if !st.shown || i >= len(src.sections) {
			continue
		}
		fits(ruleIndent + 2 + lipgloss.Width(src.sections[i].Title))
		for _, l := range st.lines {
			if len(l.Actions) > 0 {
				fits(lipgloss.Width(l.Text + editMark))
			} else {
				fits(longestWord(l.Text))
			}
		}
	}
	fits(ruleIndent + 2 + lipgloss.Width(ext.DetailsSection))
	for _, name := range tab.sideFields(m) {
		if !tab.shows(name) {
			continue
		}
		label := src.label(name)
		if tab.editable(name) {
			label += editMark
		}
		fits(lipgloss.Width(label))
		for _, v := range tab.sideValues(m, name) {
			fits(longestWord(v))
		}
	}
	for _, i := range m.actionsFor(src, tab.t) {
		if a := src.actions[i]; tab.inSidebar(m, a) {
			fits(longestWord(a.Name) + m.styles.Button.GetHorizontalFrameSize())
		}
	}
	if tab.showsLinks(m) {
		fits(ruleIndent + 2 + lipgloss.Width(linksSection))
		for _, l := range tab.t.Links {
			fits(lipgloss.Width(relationOf(l)))
			fits(lipgloss.Width(l.Key))
		}
	}
	return clamp(need, sidebarMinWidth, sidebarMaxWidth)
}

// wrapCut wraps text to w columns at spaces, and cuts it to rows lines
// with an ellipsis at the end of the last when it runs longer. A word wider
// than w is broken.
func wrapCut(text string, w, rows int) []string {
	if text == "" || w <= 0 {
		return nil
	}
	text = strings.NewReplacer("\r\n", " ", "\n", " ", "\t", " ").Replace(text)
	lines := strings.Split(lipgloss.Wrap(text, w, ""), "\n")
	if len(lines) <= rows {
		return lines
	}
	lines = lines[:rows]
	last := strings.TrimRight(lines[rows-1], " ")
	if lipgloss.Width(last) >= w {
		last = ansi.Truncate(last, w-1, "")
	}
	lines[rows-1] = last + "…"
	return lines
}

// longestWord is the width of the widest word of text.
func longestWord(text string) int {
	n := 0
	for _, w := range strings.Fields(text) {
		n = max(n, lipgloss.Width(w))
	}
	return n
}
