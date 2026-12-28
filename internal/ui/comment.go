package ui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/lawsmd/tui-q/internal/editor"
	"github.com/lawsmd/tui-q/internal/ops"
	"github.com/lawsmd/tui-q/internal/people"
	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/ticket"
)

// The comment box is part of every ticket view, under the heading of the
// comments and beside the newest one, and scrolls with them: one line
// that names it and holds its buttons, and the rows of the editor under
// that line. It is short while it is empty and the keyboard is elsewhere,
// and grows when it is written in or holds text, whoever put the text there.
// The editor is placed over the rows that are in view.
//
// A box that is written in or holds text stays in view wherever the ticket
// is scrolled to. Scrolled away from, it shrinks to a smaller size and is
// pinned at that size to the bottom of the column or to the top, whichever
// its place has gone past, and the ticket scrolls in the rest of the column.
// It keeps its lines among those of the column all the while.
const (
	// composerIdleRows is the most rows an empty editor has while the
	// keyboard is elsewhere, and composerRows the most it has otherwise.
	composerIdleRows = 3
	composerRows     = 21
	// composerSmallRows is the fewest rows a box being written in has,
	// where the pane has that many.
	composerSmallRows = 4
	// composerPinnedRows is the most rows the editor keeps when its place
	// has scrolled out of view, and pinnedFree the rows of the column left
	// to the ticket then, where the column has room for both.
	composerPinnedRows = 10
	pinnedFree         = 3
)

// draftDelay is how long after a change the draft is written, so that
// typing does not write a file for every key.
const draftDelay = 500 * time.Millisecond

// pictureTimeout bounds the sending of a comment with pictures.
const pictureTimeout = 3 * time.Minute

// composer is the comment box of the ticket on screen. There is one at
// most: showing another ticket or a queue closes it and keeps its text as
// a draft.
type composer struct {
	// src is the source of the ticket, and id and key name it.
	src     *source
	id, key string
	// box is the editor, or nil until it has opened.
	box editor.Box
	// crowd is the people of the ticket, offered first after "@".
	crowd *crowd
	// rect is where the box was last placed and covered whether it was
	// last told that it cannot draw.
	rect    area
	covered bool
	// writing says the box has the keyboard, or gets it once it has opened.
	writing bool
	// filled says the box holds text other than spaces: a draft it opened
	// with, or text typed or put there by another program since.
	filled bool
	// dragging says a mouse button went down inside the box and has not
	// come up, so the pointer's moves are the box's.
	dragging bool
	// changed says the text changed since the box opened, and saves counts
	// the changes so that only the newest one writes the draft.
	changed bool
	saves   int
	// reveal says the box has just been given the keyboard. The next time
	// it is placed, the ticket is scrolled until the whole box is in view if
	// the box was empty and in view already.
	reveal bool
}

// composerOpenedMsg carries the editor for the comment on one ticket, or
// why it could not be opened.
type composerOpenedMsg struct {
	src *source
	id  string
	box editor.Box
	err error
}

// draftSaveMsg says it is time to write the draft, unless a later change
// has taken its place.
type draftSaveMsg struct{ n int }

// commentedMsg reports a comment that was sent. changed is what the read
// back of the ticket gave.
type commentedMsg struct {
	src *source
	id  string
	// mentioned is the people the comment mentions.
	mentioned []ticket.User
	changed   tea.Msg
}

// of reports whether the box is for the ticket of a source with this ID.
func (c *composer) of(src *source, id string) bool { return c.src == src && c.id == id }

// commenter returns the way a source's provider adds a comment, or nil
// when the provider or this build has none.
func (m *Model) commenter(src *source) provider.Commenter {
	if m.openEditor == nil {
		return nil
	}
	c, _ := src.prov.(provider.Commenter)
	return c
}

// commentKind is the kind the comment on a ticket will be posted as: the
// one picked for it, or the first the provider lists. It is empty for a
// provider with no kinds.
func (m *Model) commentKind(src *source, id string) string {
	cm := m.commenter(src)
	if cm == nil {
		return ""
	}
	kinds := cm.CommentKinds()
	if len(kinds) == 0 {
		return ""
	}
	for _, k := range kinds {
		if k.ID == src.kinds[id] {
			return k.ID
		}
	}
	return kinds[0].ID
}

// pickCommentKind sets the kind the comment on the ticket on screen will
// be posted as to the nth the provider lists, or to the one after the
// present kind when n is negative.
func (m *Model) pickCommentKind(n int) {
	t, ok := m.shownTicket()
	src := m.shownSource()
	cm := m.commenter(src)
	if !ok || cm == nil {
		return
	}
	kinds := cm.CommentKinds()
	if len(kinds) == 0 || n >= len(kinds) {
		return
	}
	if n < 0 {
		now := m.commentKind(src, t.ID)
		for i, k := range kinds {
			if k.ID == now {
				n = (i + 1) % len(kinds)
			}
		}
	}
	if src.kinds == nil {
		src.kinds = map[string]string{}
	}
	src.kinds[t.ID] = kinds[n].ID
}

// warmEditor gets the editor ready the first time a ticket is shown, and
// keeps it ready from then on, so that a box opens at once.
func (m *Model) warmEditor(src *source) {
	if m.warm != nil && m.commenter(src) != nil {
		m.warm()
		m.warm = nil
	}
}

// shownTicket returns the ticket on screen, or false when a queue is.
func (m *Model) shownTicket() (ticket.Ticket, bool) {
	if m.activeTab < 0 || m.activeTab >= len(m.tabs) {
		return ticket.Ticket{}, false
	}
	t := m.tabs[m.activeTab].t
	return t, t.ID != ""
}

// openComposer opens the comment box for a ticket with the draft kept for
// it. The keyboard stays where it is.
func (m *Model) openComposer(src *source, t ticket.Ticket) tea.Cmd {
	cm := m.commenter(src)
	if cm == nil || t.ID == "" {
		return nil
	}
	m.closeComposer(true)
	src.drafts.Prune(t.ID)
	draft := src.drafts.Get(t.ID)
	m.composer = &composer{src: src, id: t.ID, key: t.Key, filled: strings.TrimSpace(draft) != "", crowd: &crowd{}}
	m.composer.crowd.set(t.People)
	open := m.openEditor
	cfg := editor.Config{
		Format:     cm.CommentFormat(),
		Markdown:   draft,
		Title:      "comment on " + t.Key,
		Meta:       map[string]string{"ticket": src.ref(t)},
		Background: m.styles.ComposerBack,
		// The editor calls this from its own goroutine while the user
		// types a name, so it does not go through the operation runner.
		Mentions: mentions(src.prov, src.people, t.ID, m.composer.crowd),
	}
	if _, ok := cm.(provider.PictureCommenter); ok {
		cfg.KeepPicture = func(mime string, data []byte) (string, error) { return src.drafts.AddPicture(t.ID, mime, data) }
		cfg.PictureFile = func(name string) (string, bool) { return src.drafts.Picture(t.ID, name) }
	}
	// Opening starts a page in a browser, which takes too long for Update.
	// It waits for the box before it to have closed: a box that closes
	// late could wipe the image of this one.
	gone := m.retired
	return m.start("Opening the comment box", ops.Background, func(context.Context) (tea.Msg, error) {
		if gone != nil {
			<-gone
		}
		box, err := open(cfg)
		return composerOpenedMsg{src: src, id: t.ID, box: box, err: err}, nil
	})
}

// mentions returns what finds the people offered after "@" in a comment on
// a ticket. The people of the ticket who match what was typed come first,
// then the people mentioned in comments sent before, then whoever the
// platform finds, each listed once. The platform is asked about every query
// but a blank one, and each answer is kept for the life of the box, so
// typing a name back or again asks nothing. When the platform fails, the
// people already found are offered.
func mentions(prov provider.Provider, known *people.Store, id string, on *crowd) func(context.Context, string) ([]ticket.User, error) {
	search := func(ctx context.Context, query string) ([]ticket.User, error) {
		if mp, ok := prov.(provider.Mentioner); ok {
			return mp.Mentionable(ctx, id, query)
		}
		return prov.Users(ctx, id, query)
	}
	var mu sync.Mutex
	asked := map[string][]ticket.User{}
	return func(ctx context.Context, query string) ([]ticket.User, error) {
		query = strings.ToLower(strings.TrimSpace(query))
		var out []ticket.User
		seen := map[string]bool{}
		add := func(users ...ticket.User) {
			for _, u := range users {
				if u.ID != "" && !seen[u.ID] && len(out) < mentionLimit {
					seen[u.ID] = true
					out = append(out, u)
				}
			}
		}
		for _, u := range on.get() {
			if strings.Contains(strings.ToLower(u.Name), query) {
				add(u)
			}
		}
		add(known.Match(query)...)
		if query == "" && len(out) > 0 {
			return out, nil
		}
		mu.Lock()
		found, ok := asked[query]
		mu.Unlock()
		if !ok {
			var err error
			if found, err = search(ctx, query); err != nil {
				if len(out) > 0 {
					return out, nil
				}
				return nil, err
			}
			mu.Lock()
			asked[query] = found
			mu.Unlock()
		}
		add(found...)
		return out, nil
	}
}

// mentionLimit is the most people offered after "@".
const mentionLimit = 30

// crowd holds the people of the ticket a comment box is open on. The box
// opens before the ticket has been loaded in full and stays open when the
// ticket is read again, so syncComposer keeps it up to date, and the editor
// reads it from its own goroutine.
type crowd struct {
	mu   sync.Mutex
	list []ticket.User
}

func (c *crowd) set(list []ticket.User) {
	c.mu.Lock()
	c.list = list
	c.mu.Unlock()
}

func (c *crowd) get() []ticket.User {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.list
}

// composerOpened takes the editor that openComposer asked for.
func (m *Model) composerOpened(msg composerOpenedMsg) tea.Cmd {
	c := m.composer
	if c == nil || !c.of(msg.src, msg.id) || c.box != nil {
		// The ticket left the screen while the editor was opening.
		if msg.box != nil {
			m.retire(msg.box)
		}
		return nil
	}
	if msg.err != nil {
		// The box is not opened again until the user asks for it.
		m.composer = nil
		m.noEditor = msg.err.Error()
		m.notice = "The comment box did not open: " + m.noEditor
		return nil
	}
	c.box = msg.box
	c.box.Focus(c.writing)
	// The box needs the window's size before it can draw.
	return tea.Batch(c.box.Init(), c.box.Changes(), c.box.Update(tea.WindowSizeMsg{Width: m.w, Height: m.h}))
}

// writeComment gives the keyboard to the comment box of the ticket on
// screen. A box that failed to open is tried again.
func (m *Model) writeComment() tea.Cmd {
	t, ok := m.shownTicket()
	src := m.shownSource()
	if !ok || m.commenter(src) == nil {
		return nil
	}
	// The comment box is in the other part of a ticket whose description
	// is on screen in its editor.
	if tab := m.tabs[m.activeTab]; tab.edits(m) {
		m.showPart(tab, partRest)
	}
	var cmd tea.Cmd
	if m.composer == nil || !m.composer.of(src, t.ID) {
		m.noEditor = ""
		cmd = m.openComposer(src, t)
	}
	m.focusComposer(true)
	return cmd
}

// focusComposer gives the keyboard to the comment box or takes it away.
func (m *Model) focusComposer(on bool) {
	c := m.composer
	if c == nil || c.writing == on {
		return
	}
	c.writing, c.reveal = on, on
	if c.box != nil {
		c.box.Focus(on)
	}
	if on && m.jumping {
		m.blurJump()
	}
}

// saveDraft keeps the text of the comment box as the ticket's draft.
func (m *Model) saveDraft() {
	c := m.composer
	if c == nil || c.box == nil || !c.changed {
		return
	}
	if err := c.src.drafts.Set(c.id, c.box.Text()); err != nil {
		m.notice = "The draft is kept until tui-q exits, but saving it failed: " + err.Error()
	}
}

// closeComposer removes the comment box. With keep set its text stays as
// the ticket's draft.
func (m *Model) closeComposer(keep bool) {
	c := m.composer
	if c == nil {
		return
	}
	if keep {
		m.saveDraft()
	}
	if c.box != nil {
		m.retire(c.box)
	}
	m.composer = nil
}

// composerUnshown closes a comment box that the terminal cannot show, and
// says why where a box that failed to open does. The draft stays, and the
// box is not opened again until the user asks for it.
func (m *Model) composerUnshown(msg editor.Unshown) {
	c := m.composer
	if c == nil || c.box == nil || c.box != msg.Box {
		return
	}
	m.closeComposer(true)
	m.noEditor = msg.Why
	m.notice = "The comment box did not open: " + msg.Why
}

// retire closes a box that is no longer shown, off the UI goroutine.
// Closing ends a page in a browser, and under a multiplexer it waits before
// it wipes the image, which is too long for Update. Boxes close one at a
// time in the order they were retired. m.retired is closed once the last of
// them has gone.
func (m *Model) retire(box editor.Box) {
	before, done := m.retired, make(chan struct{})
	m.retired = done
	go func() {
		if before != nil {
			<-before
		}
		box.Close()
		close(done)
	}()
}

// settle waits until every box that was retired has closed.
func (m *Model) settle() {
	if m.retired != nil {
		<-m.retired
	}
}

// discardComment empties the comment box and removes the draft. The box
// is closed, and opens again empty.
func (m *Model) discardComment() {
	c := m.composer
	if c == nil {
		return
	}
	src, id, key := c.src, c.id, c.key
	had := src.drafts.Get(id) != "" || (c.box != nil && strings.TrimSpace(c.box.Text()) != "")
	m.closeComposer(false)
	if err := src.drafts.Clear(id); err != nil {
		m.notice = "Removing the draft failed: " + err.Error()
		return
	}
	delete(src.kinds, id)
	if had {
		m.notice = "Discarded the comment on " + key
	}
}

// Close removes the comment box, keeping its text as a draft, the editor
// of a description, the pictures of the ticket on screen, and the session
// file. The program calls it once the interface has ended: an editor or a
// picture left open would leave its image on the terminal, and the file
// would list tabs that are gone.
//
// A description the user changed is written first, when it is not written
// yet. The error says which could not be: the text is lost with the
// program, so the caller tells the user.
func (m *Model) Close() error {
	err := m.saveBodies()
	m.closeBody()
	m.closeComposer(true)
	m.settle()
	closeAll(m.openPictures())
	m.pics, m.picsOf, m.picsSrc = nil, "", nil
	if m.session != nil {
		_ = m.session.Close()
	}
	return err
}

// sendComment posts the text of the comment box as a comment on its
// ticket. The box and the draft stay until the platform has taken it.
func (m *Model) sendComment() tea.Cmd {
	c := m.composer
	if c == nil || c.box == nil {
		return nil
	}
	src := c.src
	cm := m.commenter(src)
	if cm == nil {
		return nil
	}
	if strings.TrimSpace(c.box.Text()) == "" {
		m.notice = "There is nothing to send: the comment is empty."
		return nil
	}
	box, id, key := c.box, c.id, c.key
	mentioned := people.Links(c.box.Text())
	kind, what := m.commentKind(src, id), "Commented on "+key
	for _, k := range cm.CommentKinds() {
		if k.ID == kind {
			what = "Commented on " + key + " (" + k.Name + ")"
		}
	}
	// A comment with pictures is given the time their upload can take.
	timeout := time.Duration(0)
	if len(src.draftPictures(id, c.box.Text())) > 0 {
		timeout = pictureTimeout
	}
	return m.writeFor("Commenting on "+key, timeout, nil, func(ctx context.Context, report func(string)) (tea.Msg, error) {
		report("reading the comment from the box")
		body, err := box.Export(ctx)
		if err != nil {
			return nil, fmt.Errorf("%s: the comment could not be read from the box: %w", key, err)
		}
		if pc, ok := cm.(provider.PictureCommenter); ok {
			err = pc.AddPictureComment(ctx, report, id, kind, body, src.draftPictures(id, body))
		} else {
			report("sending it")
			err = cm.AddComment(ctx, id, kind, body)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		return commentedMsg{src: src, id: id, mentioned: mentioned, changed: m.reloaded(src, ctx, report, id, what)}, nil
	})
}

// draftPictures are the pictures pasted into the comment on a ticket that
// its text still shows.
func (src *source) draftPictures(id, body string) []provider.NewPicture {
	var out []provider.NewPicture
	for _, name := range src.drafts.PicturesIn(id, body) {
		if path, ok := src.drafts.Picture(id, name); ok {
			out = append(out, provider.NewPicture{Name: name, MIME: ticket.ImageType(name), Path: path})
		}
	}
	return out
}

// commented clears away a comment that was sent. The box is closed, and
// opens again empty.
func (m *Model) commented(msg commentedMsg) {
	src := msg.src
	if c := m.composer; c != nil && c.of(src, msg.id) {
		m.closeComposer(false)
	}
	delete(src.kinds, msg.id)
	if err := src.drafts.Clear(msg.id); err != nil {
		m.notice = "Removing the draft failed: " + err.Error()
	}
	// The people mentioned are offered first after the next "@". Failing to
	// save them costs a search and is not worth a notice.
	_ = src.people.Note(msg.mentioned...)
}

// ticketBody is the part of a ticket view's area under its row of
// buttons, which the ticket and the comment box share.
func ticketBody(content area) area {
	return area{x: content.x + 1, y: content.y + 2, w: content.w - 2, h: content.h - 2}
}

// editorRows is how many rows the editor of the comment box has in a
// column h rows high. Written in or holding text, it has three quarters of
// the column, and never more than leaves the border above and below it in
// view with it, where the column has the three rows that takes. An editor
// that is still opening has the rows it will have once it is open, so the
// lines of the ticket stay where they are when it opens.
func editorRows(c *composer, h int) int {
	if c == nil || h < 2 {
		return 0
	}
	room := max(h-2, 1)
	if !c.writing && !c.filled {
		return min(composerIdleRows, room)
	}
	return min(clamp(h*3/4, composerSmallRows, composerRows), room)
}

// pinnedRows is how many rows the editor of a comment box keeps in a column
// h rows high when its place has scrolled out of view, or 0 for a box that
// scrolls out of view with its place: one that is empty and not written in,
// and one in a column with no row to spare for the ticket.
func pinnedRows(c *composer, h int) int {
	if c == nil || !c.writing && !c.filled || h < boxBorders+2 {
		return 0
	}
	return max(min(clamp(h/3, composerSmallRows, composerPinnedRows), h-boxBorders-pinnedFree), 1)
}

// boxBorders is how many rows the border of the comment box takes, above
// and below the editor.
const boxBorders = 2

// boxLines is how many lines of the main column the comment box takes
// besides the rows of its editor: the border above, the border below, and a
// blank line.
const boxLines = boxBorders + 1

// boxPlace is where the comment box of a ticket view is. The box has
// rows+boxLines lines among those of the main column. line is the border
// above the editor, which holds the box's name and buttons, and rect is the
// editor: everything inside the border and nothing else. Both are the parts
// in view, in cells of the window, and have no height when out of view.
//
// pinned says the box is not whole in its place: it is drawn at the top or
// the bottom of the column, over the lines that are there. all is then the
// box with its border, and view the part of the column beside it, where the
// lines of the ticket are seen. For any other box view is the whole column.
type boxPlace struct {
	on   bool
	rows int
	line area
	rect area

	pinned    bool
	all, view area
}

// placeBox finds the comment box of the ticket in the column c, which has
// n lines without it, before line at. It holds the offset of the column to
// the lines there are with the box.
//
// It also keeps the ticket still when the box changes height. A box above
// the lines in view moves them by the rows it gains or loses, and the offset
// is moved with them. An empty box in view that is given the keyboard is the
// exception: the ticket is scrolled until the whole box is in view.
func (tab *ticketTab) placeBox(m *Model, c area, n, at int) boxPlace {
	src := tab.src
	if m.commenter(src) == nil || tab.t.ID == "" || at < 0 || c.h <= 0 || c.w <= 0 {
		return boxPlace{}
	}
	cm := m.composer
	if cm != nil && !cm.of(src, tab.t.ID) {
		cm = nil
	}
	p := boxPlace{on: true, rows: editorRows(cm, c.h), view: c}
	keep, was := pinnedRows(cm, c.h), tab.boxRows
	tab.boxRows = p.rows
	reveal := false
	if cm != nil && cm.reveal {
		cm.reveal = false
		row := at - tab.offset
		reveal = keep == 0 || !cm.filled && row < c.h && row+was+boxBorders > 0
	}
	switch {
	case reveal:
		if end := at + p.rows + boxBorders; end > tab.offset+c.h {
			tab.offset = end - c.h
		}
		tab.offset = min(tab.offset, at)
	case at < tab.offset:
		tab.offset += p.rows - was
	}
	tab.offset = clamp(tab.offset, 0, n+p.rows+boxLines-c.h)

	// The rows of the column the box has in its place, the border included.
	top := at - tab.offset
	bottom := top + p.rows + boxBorders
	if keep > 0 && (top < 0 || bottom > c.h) {
		// The box is cut by the edge of the column, and keeps the rows it is
		// owed at that edge.
		keep += boxBorders
		p.pinned = true
		if top < 0 {
			top, bottom = 0, max(bottom, keep)
			p.view = area{x: c.x, y: c.y + bottom, w: c.w, h: c.h - bottom}
		} else {
			top, bottom = min(top, c.h-keep), c.h
			p.view = area{x: c.x, y: c.y, w: c.w, h: top}
		}
		p.all = area{x: c.x, y: c.y + top, w: c.w, h: bottom - top}
	}
	if top >= 0 && top < c.h {
		p.line = area{x: c.x, y: c.y + top, w: c.w, h: 1}
	}
	top, bottom = max(top+1, 0), min(bottom-1, c.h)
	if bottom > top && c.w > 2 {
		p.rect = area{x: c.x + 1, y: c.y + top, w: c.w - 2, h: bottom - top}
	}
	return p
}

// composerLines are the lines the comment box has in a column w cells wide:
// a border around rows of blank cells in the colour the editor is drawn
// on, and a blank line. The editor draws its picture over the blank cells.
// Text put there would wipe the picture out; the blank cells do not, and
// they clear what a picture leaves behind where the box was.
func (s Styles) composerLines(w, rows int) []string {
	inside := make([]string, rows)
	for i := range inside {
		inside[i] = s.Composer.Render(strings.Repeat(" ", max(w-2, 0)))
	}
	return append(frame("", inside, w, "", s.ComposerBorder), "")
}

// composerPlace is where the comment box of the ticket on screen is.
func (m *Model) composerPlace() boxPlace {
	if m.activeTab < 0 || m.activeTab >= len(m.tabs) {
		return boxPlace{}
	}
	_, box := m.tabs[m.activeTab].boxedColumn(m, m.contentArea())
	return box
}

// syncComposer brings the comment box in line with the screen after a
// message. It closes the box when its ticket is no longer shown and opens
// one for the ticket that is, moves the box when the layout changed, and
// stops it drawing while something is shown over it.
func (m *Model) syncComposer() tea.Cmd {
	t, shown := m.shownTicket()
	src := m.shownSource()
	c := m.composer
	if c != nil && (!shown || !c.of(src, t.ID)) {
		m.closeComposer(true)
		c = nil
	}
	if !shown {
		return nil
	}
	if c == nil {
		if m.noEditor != "" {
			return nil
		}
		return m.openComposer(src, t)
	}
	c.crowd.set(t.People)
	if c.box == nil {
		return nil
	}
	var cmds []tea.Cmd
	rect := m.composerPlace().rect
	ok := rect.h > 0 && rect.w > 0 && m.w >= minWidth && m.h >= minHeight
	if ok && rect != c.rect {
		c.rect = rect
		cmds = append(cmds, c.box.SetRect(rect.x, rect.y, rect.w, rect.h))
	}
	if covered := !ok || m.menu != nil || m.form != nil || m.picker != nil; covered != c.covered {
		c.covered = covered
		cmds = append(cmds, c.box.Cover(covered))
	}
	return tea.Batch(cmds...)
}

// composerKey handles a key while the comment box has the keyboard. It
// reports false for a key that is not the box's to take.
func (m *Model) composerKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	c := m.composer
	if c == nil || !c.writing || m.menu != nil || m.picker != nil {
		return nil, false
	}
	switch msg.String() {
	case "esc":
		m.focusComposer(false)
		return nil, true
	case "ctrl+s", "ctrl+enter":
		return m.sendComment(), true
	case "ctrl+k":
		if cm := m.commenter(c.src); cm != nil && len(cm.CommentKinds()) > 1 {
			m.pickCommentKind(-1)
			return nil, true
		}
	}
	if c.box == nil {
		// The box is still opening. A key typed now is dropped, not taken
		// for one of the ticket view's shortcuts.
		return nil, true
	}
	switch msg.String() {
	case "ctrl+v", "alt+v":
		// The box pastes a picture on these keys.
		if !m.takesPictures() {
			return nil, true
		}
	}
	return c.box.Update(msg), true
}

// takesPictures says whether a picture can go with the comment in the box,
// and tells the user when it cannot. It clears what the status bar said
// about the paste before this one.
func (m *Model) takesPictures() bool {
	m.notice = ""
	if _, ok := m.commenter(m.composer.src).(provider.PictureCommenter); ok {
		return true
	}
	m.notice = "A comment on " + m.composer.key + " takes text only: a picture cannot be sent with it."
	return false
}

// composerMouse gives the comment box the mouse events that are its own.
// It reports false for one the rest of the interface should handle.
func (m *Model) composerMouse(msg tea.MouseMsg) (tea.Cmd, bool) {
	c := m.composer
	if c == nil || c.box == nil || c.covered {
		return nil, false
	}
	at := msg.Mouse()
	inside := c.box.Contains(at.X, at.Y)
	switch msg.(type) {
	case tea.MouseClickMsg:
		if !inside {
			// A click anywhere else takes the keyboard out of the box. The
			// click then runs as any other, and one on the box's own line
			// gives the keyboard back.
			if kind, _ := splitID(m.at(at.X, at.Y)); kind != idComment && kind != idCommentSend && kind != idCommentKind {
				m.focusComposer(false)
			}
			return nil, false
		}
		m.notice = ""
		m.mouse.Cancel()
		m.focusComposer(true)
		c.dragging = true
		return c.box.Update(msg), true
	case tea.MouseWheelMsg:
		// The wheel scrolls the ticket past a box that is not written in.
		if !inside || !c.writing {
			return nil, false
		}
		return c.box.Update(msg), true
	case tea.MouseReleaseMsg:
		if !c.dragging {
			return nil, false
		}
		c.dragging = false
		return c.box.Update(msg), true
	}
	if !c.dragging {
		return nil, false
	}
	return c.box.Update(msg), true
}

// composerPass gives the comment box a message the model has no use for.
// The box's own messages arrive this way, so none may be dropped. Pasted
// text is the box's only while it has the keyboard.
func (m *Model) composerPass(msg tea.Msg) tea.Cmd {
	c := m.composer
	if c == nil || c.box == nil {
		return nil
	}
	if p, paste := msg.(tea.PasteMsg); paste {
		if !c.writing || c.covered || m.jumping {
			return nil
		}
		// A terminal sends an empty paste when the clipboard holds a picture
		// and no text, and the box then reads the picture.
		if p.Content == "" && !m.takesPictures() {
			return nil
		}
	}
	return c.box.Update(msg)
}

// composerChanged notes a change to the text and writes the draft a moment
// later.
func (m *Model) composerChanged(msg editor.Changed) tea.Cmd {
	c := m.composer
	if c == nil || c.box == nil || msg.Box != nil && msg.Box != c.box {
		// A box that was closed since reported it.
		return nil
	}
	c.changed = true
	c.filled = strings.TrimSpace(c.box.Text()) != ""
	c.saves++
	n := c.saves
	return tea.Batch(c.box.Changes(), tea.Tick(draftDelay, func(time.Time) tea.Msg { return draftSaveMsg{n: n} }))
}

// composerName is what the border of the comment box calls it.
const composerName = "Write a comment"

// composerLayers draws the border above the editor of the comment box when
// it is in view: the name of the box, the kinds of comment and the buttons.
// Everything about the box that can be read or clicked is on that border.
// The rest of the box is drawn from composerLines: with the column, or on
// its own when the box is pinned.
func (m *Model) composerLayers(src *source, t ticket.Ticket, at boxPlace) []*lipgloss.Layer {
	s := m.styles
	c := m.composer
	if c != nil && !c.of(src, t.ID) {
		c = nil
	}
	var layers []*lipgloss.Layer
	panel := at.line
	if panel.h == 0 {
		return layers
	}
	open := c != nil && c.box != nil
	name := s.ComposerName.Render(composerName)
	if open && c.writing {
		name = s.ComposerFocus.Render(composerName)
	}
	// The border says why when the editor did not open, since there is then
	// no box to see.
	if c == nil && m.noEditor != "" {
		name += s.Faint.Render(" did not open: " + m.noEditor)
	}
	name = ruleTitle(name, panel.w)
	// The name ends where the border after it begins.
	used := ruleIndent + lipgloss.Width(name) + 1

	// The buttons are at the right-hand end of the border. One that does
	// not fit beside the name is left out; its key still works.
	right := panel.x + panel.w - 2
	if open {
		buttons := []struct{ id, text string }{{idCommentSend, "send"}, {idCommentDiscard, "discard"}}
		for i := len(buttons) - 1; i >= 0; i-- {
			text := s.Button.Render(buttons[i].text)
			x := right - lipgloss.Width(text)
			if x < panel.x+used {
				continue
			}
			layers = append(layers, lipgloss.NewLayer(text).ID(buttons[i].id).X(x).Y(panel.y).Z(zButton))
			right = x - 1
		}
	}

	// The kinds of comment follow the name, with the one the comment will
	// be posted as marked. A click on a kind picks it.
	if cm := m.commenter(src); open && cm != nil {
		if kinds := cm.CommentKinds(); len(kinds) > 1 {
			now, x := m.commentKind(src, t.ID), panel.x+used
			for i, k := range kinds {
				style := s.ComposerKind
				if k.ID == now {
					style = s.ComposerKindOn
				}
				text := style.Render(" " + k.Name + " ")
				if x+lipgloss.Width(text) > right {
					break
				}
				layers = append(layers, lipgloss.NewLayer(text).ID(layerID(idCommentKind, i)).X(x).Y(panel.y).Z(zButton))
				x += lipgloss.Width(text)
			}
		}
	}

	// The border itself can be clicked to write.
	top := frameTop(name, panel.w, s.ComposerBorder)
	return append(layers, lipgloss.NewLayer(top).ID(idComment).X(panel.x).Y(panel.y).Z(zItem))
}
