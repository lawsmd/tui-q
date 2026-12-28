package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/lawsmd/tui-q/internal/checklist"
	"github.com/lawsmd/tui-q/ticket"
)

// Layer IDs of a checklist. The ones with an index after the colon take
// the index of a bucket in the list, or of an item in the items drawn.
const (
	// idCheckNew is the button that adds a bucket.
	idCheckNew = "cknew"
	// idCheckHead is the heading of a bucket, and the three after it the
	// controls on it: show or hide the items checked off, change the
	// order, and the bucket's menu. idCheckAdd is the button under the
	// bucket's items that adds one.
	idCheckHead = "ckhead"
	idCheckAdd  = "ckadd"
	idCheckDone = "ckdone"
	idCheckSort = "cksort"
	idCheckMenu = "ckmenu"
	// idCheckItem is the line of an item, idCheckBox its check box and
	// idCheckMore its menu button. idCheckNote is a note under an item, on
	// every line it wraps onto.
	idCheckItem = "ckitem"
	idCheckBox  = "ckbox"
	idCheckMore = "ckmore"
	idCheckNote = "cknote"
)

// noteIndent is where the text of a note starts, after its bullet, which
// sits under the start of the item's title.
const noteIndent = 7

// checkDateWidth is the room for the date at the end of an item's line.
const checkDateWidth = 8

// checklistView is what a checklist queue holds in place of tickets: the
// list as last read from its file.
type checklistView struct {
	store *checklist.Store
	data  checklist.List
	// items are the IDs of the items in the last frame, by the index in
	// their layer IDs, and notes the notes, by theirs.
	items []string
	notes []noteRef
}

// noteRef is note n of item k of the last frame.
type noteRef struct{ k, n int }

// load reads the checklist's file again.
func (m *Model) loadChecklist(q *queue) {
	l, err := q.list.store.Load()
	q.loading = false
	if err != nil {
		m.notice = q.cfg.Name + " could not be read: " + err.Error()
		return
	}
	q.list.data = l
	q.loadedAt = time.Now()
}

// checkChange makes a change to the checklist on screen and writes it to
// its file. The file is read again first, so a change made to it elsewhere
// is kept.
func (m *Model) checkChange(what string, fn func(*checklist.List, time.Time) error) tea.Cmd {
	q := m.queues[m.activeQueue]
	if q.list == nil {
		return nil
	}
	now := time.Now()
	l, err := q.list.store.Change(func(l *checklist.List) error { return fn(l, now) })
	q.list.data = l
	q.loadedAt = now
	if err != nil {
		m.notice = what + " failed: " + err.Error()
	}
	return nil
}

// checkBucket is the bucket at index j of the list on screen, or nil.
func (m *Model) checkBucket(j int) *checklist.Bucket {
	q := m.queues[m.activeQueue]
	if q.list == nil || j < 0 || j >= len(q.list.data.Buckets) {
		return nil
	}
	return &q.list.data.Buckets[j]
}

// checkItem is the item at index k of the last frame, and its bucket, or
// nils.
func (m *Model) checkItem(k int) (*checklist.Bucket, *checklist.Item) {
	q := m.queues[m.activeQueue]
	if q.list == nil || k < 0 || k >= len(q.list.items) {
		return nil, nil
	}
	return q.list.data.Item(q.list.items[k])
}

// askName opens a form of one line of text, filled with current, and calls
// done with what was typed.
func (m *Model) askName(title, label, current string, done func(string) tea.Cmd) tea.Cmd {
	spec := ticket.FieldSpec{Name: "name", Label: label, Kind: ticket.KindText, Required: true}
	return m.openForm(m.queues[m.activeQueue].src, title, []ticket.FieldSpec{spec}, map[string]ticket.Value{"name": ticket.Text(current)},
		func(v map[string]ticket.Value) tea.Cmd { return done(v["name"].Text) })
}

func (m *Model) newBucket() tea.Cmd {
	return m.askName("New bucket", "Name", "", func(name string) tea.Cmd {
		return m.checkChange("Adding the bucket", func(l *checklist.List, _ time.Time) error {
			_, err := l.AddBucket(name)
			return err
		})
	})
}

func (m *Model) newItem(j int) tea.Cmd {
	b := m.checkBucket(j)
	if b == nil {
		return nil
	}
	id := b.ID
	return m.askName("New item in "+b.Name, "Title", "", func(title string) tea.Cmd {
		return m.checkChange("Adding the item", func(l *checklist.List, now time.Time) error {
			_, err := l.AddItem(id, title, now)
			return err
		})
	})
}

func (m *Model) toggleShowDone(j int) tea.Cmd {
	b := m.checkBucket(j)
	if b == nil {
		return nil
	}
	id, show := b.ID, !b.ShowDone
	return m.checkChange("Changing the bucket", func(l *checklist.List, _ time.Time) error { return l.SetShowDone(id, show) })
}

func (m *Model) toggleSort(j int) tea.Cmd {
	b := m.checkBucket(j)
	if b == nil {
		return nil
	}
	id, order := b.ID, checklist.ByUpdated
	if b.Order() == checklist.ByUpdated {
		order = checklist.ByCreated
	}
	return m.checkChange("Changing the bucket", func(l *checklist.List, _ time.Time) error { return l.SetSort(id, order) })
}

func (m *Model) toggleItem(k int) tea.Cmd {
	_, it := m.checkItem(k)
	if it == nil {
		return nil
	}
	id, done := it.ID, !it.Done
	return m.checkChange("Checking the item", func(l *checklist.List, now time.Time) error { return l.SetDone(id, done, now) })
}

// bucketMenu is the menu of bucket j: from its menu button or a right-click
// on its heading.
func (m *Model) bucketMenu(j, x, y int) {
	b := m.checkBucket(j)
	if b == nil {
		return
	}
	id, name, count := b.ID, b.Name, len(b.Items)
	show := "Show items checked off"
	if b.ShowDone {
		show = "Hide items checked off"
	}
	sort := "Sort by last change"
	if b.Order() == checklist.ByUpdated {
		sort = "Sort by when added"
	}
	items := []menuItem{
		{"Add item...", func() tea.Cmd { return m.newItem(j) }},
		{show, func() tea.Cmd { return m.toggleShowDone(j) }},
		{sort, func() tea.Cmd { return m.toggleSort(j) }},
		{"Rename...", func() tea.Cmd {
			return m.askName("Rename bucket", "Name", name, func(n string) tea.Cmd {
				return m.checkChange("Renaming the bucket", func(l *checklist.List, _ time.Time) error { return l.RenameBucket(id, n) })
			})
		}},
	}
	if j > 0 {
		items = append(items, menuItem{"Move up", func() tea.Cmd {
			return m.checkChange("Moving the bucket", func(l *checklist.List, _ time.Time) error { return l.MoveBucket(id, -1) })
		}})
	}
	if j < len(m.queues[m.activeQueue].list.data.Buckets)-1 {
		items = append(items, menuItem{"Move down", func() tea.Cmd {
			return m.checkChange("Moving the bucket", func(l *checklist.List, _ time.Time) error { return l.MoveBucket(id, 1) })
		}})
	}
	remove := func() tea.Cmd {
		return m.checkChange("Deleting the bucket", func(l *checklist.List, _ time.Time) error { return l.DeleteBucket(id) })
	}
	items = append(items, menuItem{"Delete...", func() tea.Cmd {
		if count == 0 {
			return remove()
		}
		// A bucket with items is deleted only once the user says so again.
		m.showMenu(fmt.Sprintf("Delete %s and its %d items?", name, count), x, y, []menuItem{
			{"Delete", remove},
			{"Keep", func() tea.Cmd { return nil }},
		})
		return nil
	}})
	m.showMenu(name, x, y, items)
}

// itemMenu is the menu of item k of the last frame: from its menu button,
// a click on its line or a right-click.
func (m *Model) itemMenu(k, x, y int) {
	from, it := m.checkItem(k)
	if it == nil {
		return
	}
	id, title := it.ID, it.Title
	check := "Check off"
	if it.Done {
		check = "Open again"
	}
	items := []menuItem{
		{check, func() tea.Cmd { return m.toggleItem(k) }},
		{"Edit...", func() tea.Cmd {
			return m.askName("Edit item", "Title", title, func(t string) tea.Cmd {
				return m.checkChange("Editing the item", func(l *checklist.List, now time.Time) error { return l.RenameItem(id, t, now) })
			})
		}},
		{"Add note...", func() tea.Cmd { return m.addNote(k) }},
	}
	for _, b := range m.queues[m.activeQueue].list.data.Buckets {
		if b.ID == from.ID {
			continue
		}
		to := b.ID
		items = append(items, menuItem{"Move to " + b.Name, func() tea.Cmd {
			return m.checkChange("Moving the item", func(l *checklist.List, now time.Time) error { return l.MoveItem(id, to, now) })
		}})
	}
	items = append(items, menuItem{"Delete", func() tea.Cmd {
		return m.checkChange("Deleting the item", func(l *checklist.List, _ time.Time) error { return l.DeleteItem(id) })
	}})
	m.showMenu(title, x, y, items)
}

// addNote asks for a note to add under item k.
func (m *Model) addNote(k int) tea.Cmd {
	_, it := m.checkItem(k)
	if it == nil {
		return nil
	}
	id := it.ID
	return m.askName("Add note to "+it.Title, "Note", "", func(text string) tea.Cmd {
		return m.checkChange("Adding the note", func(l *checklist.List, now time.Time) error { return l.AddNote(id, text, now) })
	})
}

// noteMenu is the menu of note i of the last frame: from a click or a
// right-click on it.
func (m *Model) noteMenu(i, x, y int) {
	q := m.queues[m.activeQueue]
	if q.list == nil || i < 0 || i >= len(q.list.notes) {
		return
	}
	ref := q.list.notes[i]
	_, it := m.checkItem(ref.k)
	if it == nil || ref.n >= len(it.Notes) {
		return
	}
	id, n, text := it.ID, ref.n, it.Notes[ref.n]
	change := func(what string, fn func(*checklist.List, time.Time) error) func() tea.Cmd {
		return func() tea.Cmd { return m.checkChange(what, fn) }
	}
	items := []menuItem{
		{"Edit note...", func() tea.Cmd {
			return m.askName("Edit note", "Note", text, func(t string) tea.Cmd {
				return m.checkChange("Editing the note", func(l *checklist.List, now time.Time) error { return l.EditNote(id, n, t, now) })
			})
		}},
		{"Add note...", func() tea.Cmd { return m.addNote(ref.k) }},
	}
	if n > 0 {
		items = append(items, menuItem{"Move up", change("Moving the note", func(l *checklist.List, now time.Time) error { return l.MoveNote(id, n, -1, now) })})
	}
	if n < len(it.Notes)-1 {
		items = append(items, menuItem{"Move down", change("Moving the note", func(l *checklist.List, now time.Time) error { return l.MoveNote(id, n, 1, now) })})
	}
	items = append(items, menuItem{"Delete note", change("Deleting the note", func(l *checklist.List, now time.Time) error { return l.DeleteNote(id, n, now) })})
	m.showMenu(it.Title, x, y, items)
}

// checkRow is one line of a checklist below its top line: a blank line, the
// heading of bucket, an item of it, a line of a note under an item, a
// message in faint text, or the button that adds an item to the bucket.
type checkRow struct {
	bucket int
	item   *checklist.Item
	// k is the index of the item in the frame's items, on the item's line
	// and on the lines of its notes.
	k int
	// note is the index of the note in the frame's notes plus one, on a
	// line of a note, and text that line. first is set on its first line,
	// which carries the bullet.
	note  int
	text  string
	first bool
	msg   string
	odd   bool
	blank bool
	add   bool
}

// checkRows lists the lines of the checklist from top to bottom, for a
// pane w cells wide, and numbers the items and notes for the layer IDs.
// Each bucket has a blank line over its heading, then the items it shows,
// each with its notes wrapped under it, or a message when it shows none,
// and last the button that adds an item.
func (c *checklistView) checkRows(w int) []checkRow {
	var out []checkRow
	c.items, c.notes = c.items[:0], c.notes[:0]
	room := max(w-noteIndent-moreWidth, 1)
	for j := range c.data.Buckets {
		b := &c.data.Buckets[j]
		out = append(out, checkRow{bucket: j, blank: true}, checkRow{bucket: j})
		shown := b.Shown()
		for n := range shown {
			it := &shown[n]
			k := len(c.items)
			c.items = append(c.items, it.ID)
			odd := n%2 == 1
			out = append(out, checkRow{bucket: j, item: it, k: k, odd: odd})
			for i, text := range it.Notes {
				c.notes = append(c.notes, noteRef{k: k, n: i})
				for l, line := range strings.Split(lipgloss.Wrap(text, room, ""), "\n") {
					out = append(out, checkRow{bucket: j, item: it, k: k, note: len(c.notes), text: line, first: l == 0, odd: odd})
				}
			}
		}
		if len(shown) == 0 {
			msg := "Nothing open."
			if done := len(b.Items); done > 0 {
				msg = fmt.Sprintf("Nothing open. %d checked off, hidden.", done)
			}
			out = append(out, checkRow{bucket: j, msg: msg})
		}
		out = append(out, checkRow{bucket: j, add: true})
	}
	if len(c.data.Buckets) == 0 {
		out = append(out, checkRow{blank: true}, checkRow{msg: "No buckets yet. Click + bucket to add one."})
	}
	return out
}

// checkDate is the date drawn at the end of an item's line: when it was
// added, or when it last changed, as its bucket is sorted.
func checkDate(t time.Time, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	t = t.Local()
	if t.Year() == now.Year() {
		return t.Format("Jan 2")
	}
	return t.Format("2006-01")
}

// checklistLayers draws the checklist: a top line with the button that
// adds a bucket, then the buckets one under another.
func (q *queue) checklistLayers(m *Model, a area) []*lipgloss.Layer {
	s := m.styles
	c := q.list
	add := s.Button.Render("+ bucket")
	layers := []*lipgloss.Layer{
		lipgloss.NewLayer(add).ID(idCheckNew).X(a.x + a.w - lipgloss.Width(add) - 1).Y(a.y).Z(zButton),
	}

	rows := c.checkRows(a.w)
	visible := a.h - 1
	q.offset = clamp(q.offset, 0, len(rows)-visible)
	now := time.Now()
	for r := 0; r < visible && q.offset+r < len(rows); r++ {
		row := rows[q.offset+r]
		y := a.y + 1 + r
		switch {
		case row.blank:
		case row.add:
			layers = append(layers, lipgloss.NewLayer(s.Button.Render("+ item")).ID(layerID(idCheckAdd, row.bucket)).X(a.x+1).Y(y).Z(zButton))
		case row.msg != "":
			layers = append(layers, lipgloss.NewLayer(s.Faint.Render(fit("     "+row.msg, a.w))).X(a.x).Y(y).Z(zScenery))
		case row.item == nil:
			layers = append(layers, q.checkHeading(m, a, y, row.bucket)...)
		case row.note > 0:
			layers = append(layers, checkNoteLayer(s, a, y, row))
		default:
			b := &c.data.Buckets[row.bucket]
			layers = append(layers, checkItemLayers(s, a, y, row.k, row, b.Order(), now)...)
		}
	}
	return layers
}

// checkNoteLayer draws one line of a note under its item, in faint text on
// the item's background. The first line of a note has a bullet under the
// start of the item's title, and the rest line up with the text after it.
func checkNoteLayer(s Styles, a area, y int, row checkRow) *lipgloss.Layer {
	style := s.Row
	if row.odd {
		style = s.RowAlt
	}
	lead := strings.Repeat(" ", noteIndent)
	if row.first {
		lead = strings.Repeat(" ", noteIndent-2) + "• "
	}
	line := style.Foreground(s.Faint.GetForeground()).Render(fit(lead+row.text, a.w))
	return lipgloss.NewLayer(line).ID(layerID(idCheckNote, row.note-1)).X(a.x).Y(y).Z(zItem)
}

// checkHeading draws the heading of bucket j with its controls at the
// right end. A pane too narrow for every control drops them from the left;
// the bucket's menu holds them all.
func (q *queue) checkHeading(m *Model, a area, y, j int) []*lipgloss.Layer {
	s := m.styles
	b := &q.list.data.Buckets[j]
	title := fmt.Sprintf(" %s (%d)", b.Name, b.Open())
	layers := []*lipgloss.Layer{
		lipgloss.NewLayer(s.Bucket.Render(fit(title, a.w))).ID(layerID(idCheckHead, j)).X(a.x).Y(y).Z(zScenery),
	}
	done := "done: hidden"
	if b.ShowDone {
		done = "done: shown"
	}
	sort := "by: added"
	if b.Order() == checklist.ByUpdated {
		sort = "by: changed"
	}
	controls := []struct{ id, text string }{
		{layerID(idCheckMenu, j), "  " + moreGlyph + "  "},
		{layerID(idCheckSort, j), " " + sort + " "},
		{layerID(idCheckDone, j), " " + done + " "},
	}
	x := a.x + a.w
	room := a.x + lipgloss.Width(title) + 2
	for _, ctl := range controls {
		w := lipgloss.Width(ctl.text)
		if x-w < room {
			break
		}
		x -= w
		layers = append(layers, lipgloss.NewLayer(s.Bucket.Render(ctl.text)).ID(ctl.id).X(x).Y(y).Z(zButton))
	}
	return layers
}

// checkItemLayers draws one item: its check box, its title, the date its
// bucket sorts by and its menu button. An item checked off is drawn faint.
func checkItemLayers(s Styles, a area, y, k int, row checkRow, order string, now time.Time) []*lipgloss.Layer {
	it := row.item
	style := s.Row
	if row.odd {
		style = s.RowAlt
	}
	text := style
	box := "[ ]"
	if it.Done {
		text = style.Foreground(s.Faint.GetForeground())
		box = "[x]"
	}
	when := it.Created
	if order == checklist.ByUpdated {
		when = it.Updated
	}
	date := fmt.Sprintf("%*s", checkDateWidth, checkDate(when, now))
	lead := 1 + lipgloss.Width(box) + 1
	titleW := max(a.w-lead-checkDateWidth-moreWidth, 1)
	line := text.Render(fit(strings.Repeat(" ", lead)+it.Title, lead+titleW) + date + strings.Repeat(" ", moreWidth))
	return []*lipgloss.Layer{
		lipgloss.NewLayer(fit(line, a.w)).ID(layerID(idCheckItem, k)).X(a.x).Y(y).Z(zItem),
		lipgloss.NewLayer(style.Inherit(s.More).Render(box)).ID(layerID(idCheckBox, k)).X(a.x + 1).Y(y).Z(zButton),
		lipgloss.NewLayer(style.Inherit(s.More).Render("  " + moreGlyph + "  ")).ID(layerID(idCheckMore, k)).X(a.x + a.w - moreWidth).Y(y).Z(zButton),
	}
}

// checkClick handles a click on a control of a checklist. It reports
// whether the click was on one.
func (m *Model) checkClick(ev hitEvent) (tea.Cmd, bool) {
	kind, n := splitID(ev.ID)
	switch kind {
	case idCheckNew:
		return m.newBucket(), true
	case idCheckAdd:
		return m.newItem(n), true
	case idCheckDone:
		return m.toggleShowDone(n), true
	case idCheckSort:
		return m.toggleSort(n), true
	case idCheckMenu:
		m.bucketMenu(n, ev.X, ev.Y)
		return nil, true
	case idCheckBox:
		return m.toggleItem(n), true
	case idCheckItem, idCheckMore:
		m.itemMenu(n, ev.X, ev.Y)
		return nil, true
	case idCheckNote:
		m.noteMenu(n, ev.X, ev.Y)
		return nil, true
	}
	return nil, false
}

// checkMenuFor opens the menu of a bucket or item of a checklist for a
// right-click on it. It reports whether the click was on one.
func (m *Model) checkMenuFor(ev hitEvent) bool {
	kind, n := splitID(ev.ID)
	switch kind {
	case idCheckHead, idCheckMenu, idCheckAdd, idCheckDone, idCheckSort:
		m.bucketMenu(n, ev.X, ev.Y)
	case idCheckItem, idCheckBox, idCheckMore:
		m.itemMenu(n, ev.X, ev.Y)
	case idCheckNote:
		m.noteMenu(n, ev.X, ev.Y)
	default:
		return false
	}
	return true
}

// checkSettings is the menu of the gear on a checklist: the file it is kept
// in, and a way to copy where that is.
func (m *Model) checkSettings(x, y int) {
	path := m.queues[m.activeQueue].list.store.Path()
	if path == "" {
		m.showMenu("Settings", x, y, []menuItem{{label: "Kept in memory until tq quits"}})
		return
	}
	m.showMenu("Settings", x, y, []menuItem{
		{label: "Kept in"},
		{label: path},
		{"Copy file path", func() tea.Cmd { return m.copy(path, "the path of the checklist") }},
	})
}
