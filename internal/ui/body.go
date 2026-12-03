package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/lawsmd/tui-q/internal/editor"
	"github.com/lawsmd/tui-q/internal/ops"
	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/ticket"
)

// A profile with body = "slate" has the description of a ticket edited in
// place, in an editor that fills the main column, where the platform keeps
// the description as Markdown. Such a ticket has two parts and a row of
// switches under its title: the description, and the rest of the ticket
// with its comments.
//
// One editor is open at a time: the editor of the description while that
// part is on screen, and the comment box while the other is. Each is
// closed through Model.retire and the next waits for it, as one comment
// box waits for the one before it.
//
// What the user types is written to the platform a moment after they stop,
// and at once when the description leaves the screen. The text of each
// description touched is kept in Model.saves until the program ends, so
// that nothing typed is lost to a write that failed or to a read that
// returned while one was running.

// The parts of a ticket whose description is edited in place.
const (
	partBody = iota
	partRest
)

// bodyDelay is how long after the last change the description is written.
var bodyDelay = time.Second

// bodyWriteTimeout bounds the writes made when the program ends, and a
// change made to the text of an open editor.
const bodyWriteTimeout = 10 * time.Second

// ownFor is how long a text that tq wrote, and has since written over,
// still counts as tq's own when a read returns it. A read that began
// before a write ended returns the text from before the write.
const ownFor = 10 * time.Second

// bodyBox is the open editor of a description.
type bodyBox struct {
	src     *source
	id, key string
	// box is nil while the editor is opening.
	box editor.Box
	// rect is where the box was last placed and covered whether it was
	// last told that it cannot draw.
	rect    area
	covered bool
	// writing says the box has the keyboard, and dragging that the button
	// went down inside it and has not come up.
	writing  bool
	dragging bool
}

func (b *bodyBox) of(src *source, id string) bool { return b.src == src && b.id == id }

// saveKey names a ticket in Model.saves.
type saveKey struct {
	src *source
	id  string
}

// bodySave is the description of one ticket as tq has it.
type bodySave struct {
	// key is the key of the ticket, for what the user is told.
	key string
	// text is the description as the user last had it, and written the
	// text the platform is known to hold: what tq last wrote, or read.
	// dirty says they differ.
	text, written string
	dirty         bool
	// writing says a write is running, and failed that the last one
	// failed. due says the text is to be written without waiting.
	writing, failed, due bool
	// n counts the changes. The wait that the newest change began writes.
	n int
	// own holds the texts tq wrote before the one in written, each with
	// the time until which a read that returns it is taken for a late one.
	own []ownText
	// seen is the description the open ticket last had when it was looked
	// at, which tells when a read has brought another.
	seen string
}

type ownText struct {
	text  string
	until time.Time
}

// plain is a description as it is compared: with the line ends of every
// system as one, and without the blank space at its end, which a platform
// that keeps descriptions in files may add or drop.
func plain(text string) string {
	return strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), " \t\n")
}

// wrote notes that the platform now holds text, written by tq.
func (s *bodySave) wrote(text string, now time.Time) {
	if text == s.written {
		return
	}
	s.own = append(s.own, ownText{s.written, now.Add(ownFor)})
	if len(s.own) > 4 {
		s.own = s.own[len(s.own)-4:]
	}
	s.written = text
}

// late reports whether text is one tq wrote over a moment ago.
func (s *bodySave) late(text string, now time.Time) bool {
	for _, o := range s.own {
		if o.text == text && now.Before(o.until) {
			return true
		}
	}
	return false
}

type (
	// bodyOpenedMsg carries the editor of a description, or why it did not
	// open.
	bodyOpenedMsg struct {
		src *source
		id  string
		box editor.Box
		err error
	}
	// bodySaveMsg says the wait after change number n of a description is
	// over.
	bodySaveMsg struct {
		key saveKey
		n   int
	}
	// bodySavedMsg says a write of a description ended.
	bodySavedMsg struct {
		key  saveKey
		text string
		err  error
	}
	// bodySetMsg says an open editor was given the text a read brought.
	bodySetMsg struct {
		key string
		err error
	}
)

// edits reports whether the description of the ticket is edited in place:
// the profile asks for it, the platform keeps the description as Markdown,
// which only a ticket read in full says, and the editor can be opened.
func (tab *ticketTab) edits(m *Model) bool {
	if tab.src.prof.Ticket.Body != profile.BodySlate || m.openEditor == nil || m.noBody != "" {
		return false
	}
	spec, ok := tab.t.Spec(ticket.FieldBody)
	return ok && spec.Kind == ticket.KindMarkdown
}

// partRow adds the row of switches between the two parts of a ticket, and
// a blank line, under its title.
func (tab *ticketTab) partRow(m *Model, title []string, titleLabels []labelLine, w int) ([]string, []labelLine) {
	s := m.styles
	names := []string{tab.src.label(ticket.FieldBody), fmt.Sprintf("Comments (%d)", len(tab.t.Comments))}
	if !tab.src.prof.Ticket.Comments {
		names[partRest] = "Details"
	}
	labels := slices.Clone(titleLabels)
	row, x := "", 0
	for n, name := range names {
		style := s.Part
		if n == tab.part {
			style = s.PartOn
		}
		text := style.Render(name)
		if x+lipgloss.Width(text) > w {
			break
		}
		labels = append(labels, labelLine{part: true, partN: n, line: len(title), x: x, text: text})
		row += text + " "
		x += lipgloss.Width(text) + 1
	}
	return append(slices.Clone(title), strings.TrimRight(row, " "), ""), labels
}

// bodyLines are the rows of the column the editor of a description is
// drawn in. Under an open editor they are blank cells in the colour the
// editor is drawn on, which text would wipe the image from. Until the
// editor is open they hold the description as text.
func (m *Model) bodyLines(tab *ticketTab, c area) []string {
	if b := m.body; b != nil && b.box != nil && b.of(tab.src, tab.t.ID) {
		cells := lipgloss.NewStyle()
		if bg := b.box.Background(); bg != "" {
			// The colour is written out: a cell left in the terminal's
			// own colour is not written again when the image goes.
			cells = cells.Background(lipgloss.Color(bg))
		}
		return slices.Repeat([]string{cells.Render(strings.Repeat(" ", c.w))}, c.h)
	}
	text := tab.t.Body
	if s := m.saves[saveKey{tab.src, tab.t.ID}]; s != nil {
		text = s.text
	}
	lines := m.styles.markdownLines(text, c.w)
	return lines[:min(len(lines), c.h)]
}

// bodyPlace returns the ticket on screen and the rectangle of its
// description, when that is edited in place and is the part on screen.
func (m *Model) bodyPlace() (*ticketTab, area, bool) {
	if m.activeTab < 0 || m.activeTab >= len(m.tabs) {
		return nil, area{}, false
	}
	tab := m.tabs[m.activeTab]
	if tab.part != partBody || !tab.edits(m) {
		return nil, area{}, false
	}
	col := tab.mainColumn(m, m.contentArea())
	return tab, col.a, col.editor
}

// awaitsBody reports whether the ticket on screen may yet have its
// description edited in place: the profile asks for that, and the ticket
// has not been read in full, which is what says how the platform keeps the
// description.
func (m *Model) awaitsBody() bool {
	if m.activeTab < 0 || m.activeTab >= len(m.tabs) {
		return false
	}
	tab := m.tabs[m.activeTab]
	if !tab.loading || tab.part != partBody || m.openEditor == nil || m.noBody != "" ||
		tab.src.prof.Ticket.Body != profile.BodySlate {
		return false
	}
	_, read := tab.t.Spec(ticket.FieldBody)
	return !read
}

// syncEditors brings the editor of the description and the comment box in
// line with the screen after a message. The one that is to go is closed
// before the other is opened.
func (m *Model) syncEditors() tea.Cmd {
	read := m.bodiesRead()
	tab, rect, edits := m.bodyPlace()
	if b := m.body; b != nil && (!edits || !b.of(tab.src, tab.t.ID)) {
		m.closeBody()
	}
	due := m.writeDue()
	if !edits && m.awaitsBody() {
		// Neither editor is opened for a ticket that is still being read:
		// a comment box opened now would be closed again for the editor of
		// the description a moment later.
		m.closeComposer(true)
		return tea.Batch(read, due)
	}
	if !edits {
		return tea.Batch(read, due, m.syncComposer())
	}
	m.closeComposer(true)
	return tea.Batch(read, due, m.syncBody(tab, rect))
}

// syncBody opens the editor of the description on screen, moves it when
// the layout changed, and stops it drawing while something is shown over
// it or the frame is drawn grey, which writes every cell of it.
func (m *Model) syncBody(tab *ticketTab, rect area) tea.Cmd {
	b := m.body
	if b == nil {
		return m.openBody(tab)
	}
	if b.box == nil {
		return nil
	}
	var cmds []tea.Cmd
	ok := rect.h > 0 && rect.w > 0 && m.w >= minWidth && m.h >= minHeight
	if ok && rect != b.rect {
		b.rect = rect
		cmds = append(cmds, b.box.SetRect(rect.x, rect.y, rect.w, rect.h))
	}
	if covered := !ok || m.menu != nil || m.form != nil || m.picker != nil || m.blocked(); covered != b.covered {
		b.covered = covered
		cmds = append(cmds, b.box.Cover(covered))
	}
	return tea.Batch(cmds...)
}

// saveOf returns what is kept of the description of a ticket, and makes it
// from the ticket the first time.
func (m *Model) saveOf(src *source, t ticket.Ticket) *bodySave {
	key := saveKey{src, t.ID}
	if s := m.saves[key]; s != nil {
		return s
	}
	if m.saves == nil {
		m.saves = map[saveKey]*bodySave{}
	}
	s := &bodySave{key: t.Key, text: plain(t.Body), written: plain(t.Body), seen: t.Body}
	m.saves[key] = s
	return s
}

// openBody opens the editor of the description of a ticket, on the text
// the user last had.
func (m *Model) openBody(tab *ticketTab) tea.Cmd {
	src, t := tab.src, tab.t
	m.closeComposer(true)
	m.closeBody()
	s := m.saveOf(src, t)
	m.body = &bodyBox{src: src, id: t.ID, key: t.Key}
	open := m.openEditor
	cfg := editor.Config{
		Format:   editor.Markdown,
		Markdown: s.text,
		Title:    "body of " + t.Key,
		Meta:     map[string]string{"ticket": src.ref(t), "part": "description"},
	}
	// As the comment box does, it waits for the box before it to close.
	gone := m.retired
	return m.start("Opening the description of "+t.Key, ops.Background, func(context.Context) (tea.Msg, error) {
		if gone != nil {
			<-gone
		}
		box, err := open(cfg)
		return bodyOpenedMsg{src: src, id: t.ID, box: box, err: err}, nil
	})
}

// bodyOpened takes the editor of a description once it is open.
func (m *Model) bodyOpened(msg bodyOpenedMsg) tea.Cmd {
	b := m.body
	if b == nil || !b.of(msg.src, msg.id) || b.box != nil {
		// The description left the screen while the editor was opening.
		if msg.box != nil {
			m.retire(msg.box)
		}
		return nil
	}
	if msg.err != nil {
		m.body = nil
		m.bodyFailed(msg.err.Error())
		return nil
	}
	b.box = msg.box
	b.box.Focus(b.writing)
	// The box needs the window's size before it can draw.
	return tea.Batch(b.box.Init(), b.box.Changes(), b.box.Update(tea.WindowSizeMsg{Width: m.w, Height: m.h}))
}

// bodyFailed turns the editing of descriptions in place off, for a reason
// the user is told. Tickets then show their description as text, until the
// user asks for the editor again.
func (m *Model) bodyFailed(why string) {
	m.noBody = why
	m.notice = "Descriptions are shown as text. The editor did not open: " + why
	for _, tab := range m.tabs {
		tab.main = nil
	}
}

// bodyUnshown closes the editor of a description that the terminal cannot
// show.
func (m *Model) bodyUnshown(msg editor.Unshown) bool {
	b := m.body
	if b == nil || b.box == nil || b.box != msg.Box {
		return false
	}
	m.closeBody()
	m.bodyFailed(msg.Why)
	return true
}

// closeBody removes the editor of the description. What the user typed in
// it is kept, and is written without waiting.
func (m *Model) closeBody() {
	b := m.body
	if b == nil {
		return
	}
	if b.box != nil {
		if s := m.saves[saveKey{b.src, b.id}]; s != nil && s.dirty {
			s.text = plain(b.box.Text())
			s.dirty = s.text != s.written
			s.due = s.dirty
		}
		m.retire(b.box)
	}
	m.body = nil
}

// editBody shows the description of the ticket on screen and gives its
// editor the keyboard. An editor that failed to open is tried again.
func (m *Model) editBody() tea.Cmd {
	if m.activeTab < 0 || m.activeTab >= len(m.tabs) {
		return nil
	}
	tab := m.tabs[m.activeTab]
	m.noBody = ""
	if !tab.edits(m) {
		return nil
	}
	if tab.part != partBody {
		m.showPart(tab, partBody)
	}
	var cmd tea.Cmd
	if m.body == nil || !m.body.of(tab.src, tab.t.ID) {
		cmd = m.openBody(tab)
	}
	m.focusBody(true)
	return cmd
}

// showPart puts one of the two parts of a ticket on screen. The editor of
// the part that goes is closed here, before the other is asked for.
func (m *Model) showPart(tab *ticketTab, part int) {
	if tab.part == part {
		return
	}
	tab.part = part
	tab.main = nil
	if part == partBody {
		m.closeComposer(true)
	} else {
		m.closeBody()
	}
}

// focusBody gives the keyboard to the editor of the description or takes
// it away.
func (m *Model) focusBody(on bool) {
	b := m.body
	if b == nil || b.writing == on {
		return
	}
	b.writing = on
	if b.box != nil {
		b.box.Focus(on)
	}
}

// bodyKey handles a key while the editor of the description has the
// keyboard. It reports false for a key that is not the editor's to take.
func (m *Model) bodyKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	b := m.body
	if b == nil || !b.writing || m.menu != nil || m.picker != nil {
		return nil, false
	}
	switch msg.String() {
	case "esc":
		m.focusBody(false)
		return nil, true
	case "ctrl+s":
		return m.saveBodyNow(), true
	}
	if b.box == nil || b.covered {
		// The editor is still opening, or is not drawn. A key typed now is
		// dropped, not taken for one of the ticket view's shortcuts.
		return nil, true
	}
	return b.box.Update(msg), true
}

// bodyMouse gives the editor of the description the mouse events that are
// its own. It reports false for one the rest of the interface handles.
func (m *Model) bodyMouse(msg tea.MouseMsg) (tea.Cmd, bool) {
	b := m.body
	if b == nil || b.box == nil || b.covered {
		return nil, false
	}
	at := msg.Mouse()
	inside := b.box.Contains(at.X, at.Y)
	switch msg.(type) {
	case tea.MouseClickMsg:
		if !inside {
			// A click anywhere else takes the keyboard out of the editor,
			// and then runs as any other.
			m.focusBody(false)
			return nil, false
		}
		m.notice = ""
		m.mouse.Cancel()
		m.focusBody(true)
		b.dragging = true
		return b.box.Update(msg), true
	case tea.MouseWheelMsg:
		// The editor scrolls its own text, with or without the keyboard.
		if !inside {
			return nil, false
		}
		return b.box.Update(msg), true
	case tea.MouseReleaseMsg:
		if !b.dragging {
			return nil, false
		}
		b.dragging = false
		return b.box.Update(msg), true
	}
	if !b.dragging {
		return nil, false
	}
	return b.box.Update(msg), true
}

// bodyPass gives the editor of the description a message the model has no
// use for. The editor's own messages arrive this way, so none may be
// dropped. Pasted text is the editor's only while it has the keyboard.
func (m *Model) bodyPass(msg tea.Msg) tea.Cmd {
	b := m.body
	if b == nil || b.box == nil {
		return nil
	}
	if _, paste := msg.(tea.PasteMsg); paste && (!b.writing || b.covered || m.jumping) {
		return nil
	}
	return b.box.Update(msg)
}

// bodyChanged takes a change to the text of the open description, and
// reports whether the message was about that editor. A change the user or
// another program made is written a moment later. One that tq made itself,
// to show what a read brought, is not.
func (m *Model) bodyChanged(msg editor.Changed) (tea.Cmd, bool) {
	b := m.body
	if b == nil || b.box == nil || msg.Box != b.box {
		return nil, false
	}
	wait := b.box.Changes()
	switch msg.Origin {
	case editor.OriginFile, "host", "":
		return wait, true
	}
	s := m.saves[saveKey{b.src, b.id}]
	if s == nil {
		return wait, true
	}
	s.text = plain(b.box.Text())
	s.dirty = s.text != s.written
	s.n++
	key, n := saveKey{b.src, b.id}, s.n
	return tea.Batch(wait, tea.Tick(bodyDelay, func(time.Time) tea.Msg { return bodySaveMsg{key: key, n: n} })), true
}

// saveBodyNow writes the open description without waiting.
func (m *Model) saveBodyNow() tea.Cmd {
	b := m.body
	if b == nil || b.box == nil {
		return nil
	}
	key := saveKey{b.src, b.id}
	s := m.saves[key]
	if s == nil {
		return nil
	}
	if s.dirty {
		s.text = plain(b.box.Text())
		s.dirty = s.text != s.written
	}
	if !s.dirty {
		m.notice = "The description of " + s.key + " is saved."
		return nil
	}
	return m.writeBody(key)
}

// writeDue writes every description that is to be written without waiting.
func (m *Model) writeDue() tea.Cmd {
	var cmds []tea.Cmd
	for key, s := range m.saves {
		if s.due {
			s.due = false
			cmds = append(cmds, m.writeBody(key))
		}
	}
	return tea.Batch(cmds...)
}

// writeBody writes the description of a ticket as the user last had it.
// One write of a ticket runs at a time: a change made while it runs is
// written when it ends. Nothing is read back, and no queue is read again.
func (m *Model) writeBody(key saveKey) tea.Cmd {
	s := m.saves[key]
	if s == nil || s.writing || !s.dirty {
		return nil
	}
	s.writing = true
	text := s.text
	return m.start("Saving the description of "+s.key, ops.Background, func(ctx context.Context) (tea.Msg, error) {
		err := key.src.prov.UpdateField(ctx, key.id, ticket.FieldBody, ticket.Text(text))
		// A write that failed is told to the user where the text is kept.
		return bodySavedMsg{key: key, text: text, err: err}, nil
	})
}

// bodySaved takes the end of a write.
func (m *Model) bodySaved(msg bodySavedMsg) tea.Cmd {
	s := m.saves[msg.key]
	if s == nil {
		return nil
	}
	s.writing = false
	if msg.err != nil {
		s.failed = true
		m.notice = fmt.Sprintf("The description of %s was not saved: %v. It is kept here, and is written with the next change or when tq exits.", s.key, msg.err)
		return nil
	}
	s.failed = false
	s.wrote(msg.text, time.Now())
	s.dirty = s.text != s.written
	for _, tab := range m.tabs {
		if tab.is(msg.key.src, msg.key.id) && tab.t.Body != msg.text {
			tab.t.Body = msg.text
			tab.main = nil
		}
	}
	s.seen = msg.text
	if s.dirty {
		return m.writeBody(msg.key)
	}
	return nil
}

// bodiesRead looks at the description each open ticket has now. One that
// differs from what was there the last time was brought by a read.
func (m *Model) bodiesRead() tea.Cmd {
	if len(m.saves) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	for _, tab := range m.tabs {
		s := m.saves[saveKey{tab.src, tab.t.ID}]
		if s == nil || tab.loading || tab.t.Body == s.seen {
			continue
		}
		s.seen = tab.t.Body
		cmds = append(cmds, m.bodyRead(tab, s))
	}
	return tea.Batch(cmds...)
}

// bodyRead takes a description that a read brought.
//
// The text tq last wrote is no news. Nor is one it wrote just before: the
// read began before the last write ended, and the ticket is given the
// newer text back. Any other text was written outside tq. An editor with
// nothing unsaved in it takes the text, as one step of undo with the
// cursor kept. Where the user has text that is not written yet, theirs is
// kept and written over the other, and the status bar says so.
func (m *Model) bodyRead(tab *ticketTab, s *bodySave) tea.Cmd {
	text := plain(tab.t.Body)
	if text == s.written {
		return nil
	}
	if s.late(text, time.Now()) {
		tab.t.Body, tab.main, s.seen = s.written, nil, s.written
		return nil
	}
	if s.dirty || s.writing {
		s.written, s.own = text, nil
		s.dirty = s.text != text
		m.notice = "The description of " + s.key + " changed outside tq while it was being written here. The text here is kept and replaces the other."
		return nil
	}
	s.text, s.written, s.own = text, text, nil
	b := m.body
	if b == nil || b.box == nil || !b.of(tab.src, tab.t.ID) {
		return nil
	}
	box, key := b.box, s.key
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), bodyWriteTimeout)
		defer cancel()
		return bodySetMsg{key: key, err: box.SetText(ctx, text)}
	}
}

// saveBodies writes every description that is not written yet, and waits
// for each. The program calls it as it ends.
func (m *Model) saveBodies() error {
	if b := m.body; b != nil && b.box != nil {
		if s := m.saves[saveKey{b.src, b.id}]; s != nil && s.dirty {
			s.text = plain(b.box.Text())
			s.dirty = s.text != s.written
		}
	}
	var errs []error
	for key, s := range m.saves {
		// A write that was running may not have ended, so it is made again.
		if !s.dirty && !s.writing {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), bodyWriteTimeout)
		err := key.src.prov.UpdateField(ctx, key.id, ticket.FieldBody, ticket.Text(s.text))
		cancel()
		if err != nil {
			errs = append(errs, fmt.Errorf("the description of %s was not saved: %w", s.key, err))
			continue
		}
		s.written, s.dirty, s.writing = s.text, false, false
	}
	return errors.Join(errs...)
}
