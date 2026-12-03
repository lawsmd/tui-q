package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/lawsmd/tui-q/internal/editor"
	"github.com/lawsmd/tui-q/internal/ops"
	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/provider/fake"
	"github.com/lawsmd/tui-q/ticket"
)

// newEditing builds a model whose profile has descriptions edited in
// place, on a fake provider the test keeps, and opens the first ticket of
// the queue. The wait before a description is written is cut short.
func newEditing(t *testing.T, w, h int) (*Model, *editors, *fake.Provider) {
	t.Helper()
	delay := bodyDelay
	bodyDelay = time.Millisecond
	t.Cleanup(func() { bodyDelay = delay })

	prof, err := profile.Parse(testProfile + "body = \"slate\"\n")
	if err != nil {
		t.Fatal(err)
	}
	prov := fake.New(0)
	eds := &editors{}
	m := New(one(prof, prov), Options{OpenEditor: eds.open})
	send(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	drain(t, m, m.Init())
	send(t, m, pollMsg{})
	clickLayer(t, m, layerID(idRow, 0))
	return m, eds, prov
}

// typed puts text in a box as the user would, and tells the model.
func typed(t *testing.T, m *Model, b *fakeBox, text string) {
	t.Helper()
	b.text = text
	send(t, m, editor.Changed{Box: b, Origin: editor.OriginUser})
}

// bodyOf is the description the provider holds for the open ticket.
func bodyOf(t *testing.T, m *Model) string {
	t.Helper()
	return stored(t, m, m.tabs[0].t.ID).Body
}

func TestDescriptionIsEditedInPlace(t *testing.T) {
	m, eds, _ := newEditing(t, 130, 40)
	tab := m.tabs[0]
	b := eds.box(t)
	if m.body == nil || m.body.box != b || m.composer != nil || eds.tries != 1 {
		t.Fatalf("body=%v composer=%v tries=%d", m.body, m.composer, eds.tries)
	}
	if b.cfg.Format != editor.Markdown || b.cfg.Markdown != plain(tab.t.Body) || b.cfg.Background != "" {
		t.Errorf("the editor was opened with %+v", b.cfg)
	}
	if b.cfg.Title != "body of "+tab.t.Key || b.cfg.Meta["ticket"] != tab.t.Key {
		t.Errorf("the editor is described as %q, %v", b.cfg.Title, b.cfg.Meta)
	}
	out := screen(m)
	for _, want := range []string{m.sources[0].label(ticket.FieldBody), "Comments (", tab.t.Title, "Status"} {
		if !strings.Contains(out, want) {
			t.Errorf("screen lacks %q\n%s", want, out)
		}
	}
	// The editor fills the main column, and its cells hold no text.
	_, rect, ok := m.bodyPlace()
	if !ok || b.rect != rect || rect.h < 20 || rect.w < 60 {
		t.Fatalf("the editor is at %+v, and the column at %+v", b.rect, rect)
	}
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	for y := rect.y; y < rect.y+rect.h; y++ {
		if cells := ansi.Cut(lines[y], rect.x, rect.x+rect.w); strings.TrimSpace(cells) != "" {
			t.Fatalf("row %d under the editor holds %q", y, cells)
		}
	}
	if strings.Contains(out, composerName) {
		t.Error("the comment box is drawn beside the description")
	}
}

func TestSwitchChangesThePartAndTheEditor(t *testing.T) {
	m, eds, _ := newEditing(t, 130, 40)
	body := eds.box(t)
	clickLayer(t, m, layerID(idPart, partRest))
	m.settle()
	if !body.closed || m.body != nil {
		t.Fatalf("the editor of the description is still open: closed=%v", body.closed)
	}
	comment := eds.box(t)
	if comment == body || m.composer == nil || m.composer.box != comment || comment.cfg.Title != "comment on "+m.tabs[0].t.Key {
		t.Fatalf("no comment box after the switch: %+v", comment.cfg)
	}
	out := screen(m)
	if !strings.Contains(out, composerName) || !strings.Contains(out, "Looking into it.") {
		t.Errorf("the other part shows no comments\n%s", out)
	}
	// The description is not drawn twice: it has its own part.
	if n := strings.Count(out, m.sources[0].label(ticket.FieldBody)); n != 1 {
		t.Errorf("the description is named %d times\n%s", n, out)
	}

	clickLayer(t, m, layerID(idPart, partBody))
	m.settle()
	if !comment.closed || m.composer != nil || m.body == nil || eds.box(t) == comment {
		t.Fatalf("the description did not come back: closed=%v body=%v", comment.closed, m.body)
	}
	if eds.tries != 3 {
		t.Errorf("%d editors were opened for three parts shown", eds.tries)
	}

	// The c key goes to the comment box, and e back to the description.
	send(t, m, key('c'))
	m.settle()
	if m.tabs[0].part != partRest || m.composer == nil || !eds.box(t).focused {
		t.Fatalf("c did not give the keyboard to the comment box: part=%d", m.tabs[0].part)
	}
	send(t, m, esc)
	send(t, m, key('e'))
	m.settle()
	if m.tabs[0].part != partBody || m.body == nil || !eds.box(t).focused {
		t.Fatalf("e did not give the keyboard to the description: part=%d", m.tabs[0].part)
	}
}

func TestDescriptionIsWrittenAMomentAfterTyping(t *testing.T) {
	m, eds, _ := newEditing(t, 130, 40)
	b := eds.box(t)
	before := bodyOf(t, m)
	// What tq does to the text itself is not written.
	b.text = "Shown from the file"
	send(t, m, editor.Changed{Box: b, Origin: editor.OriginFile})
	if got := bodyOf(t, m); got != before {
		t.Fatalf("a change tq made was written: %q", got)
	}

	typed(t, m, b, "Typed **here**.\n")
	if got := bodyOf(t, m); got != "Typed **here**." {
		t.Fatalf("the provider holds %q", got)
	}
	if got := m.tabs[0].t.Body; got != "Typed **here**." {
		t.Errorf("the open ticket holds %q", got)
	}
	if _, failed := m.ops.Failed(); failed || m.notice != "" {
		t.Errorf("notice %q", m.notice)
	}
	// The write changed the provider's stamp, and the read that follows
	// brings tq's own text back: the editor is left alone.
	send(t, m, pollMsg{})
	if len(b.set) != 0 || m.notice != "" {
		t.Errorf("the editor was given %q after its own write; notice %q", b.set, m.notice)
	}
	// Another program that writes through the editor is saved as well.
	b.text = "Typed **here**.\n\nAdded by an agent."
	send(t, m, editor.Changed{Box: b, Origin: "agent"})
	if got := bodyOf(t, m); got != "Typed **here**.\n\nAdded by an agent." {
		t.Fatalf("the provider holds %q", got)
	}
}

func TestOnlyTheNewestChangeIsWaitedOn(t *testing.T) {
	m, eds, _ := newEditing(t, 130, 40)
	b := eds.box(t)
	key := saveKey{m.sources[0], m.tabs[0].t.ID}
	b.text = "one"
	m.Update(editor.Changed{Box: b, Origin: editor.OriginUser})
	b.text = "one two"
	m.Update(editor.Changed{Box: b, Origin: editor.OriginUser})
	// The wait of the first change ends, and writes nothing.
	if _, cmd := m.Update(bodySaveMsg{key: key, n: 1}); cmd != nil {
		t.Fatal("a change that was typed over was written")
	}
	send(t, m, bodySaveMsg{key: key, n: 2})
	if got := bodyOf(t, m); got != "one two" {
		t.Fatalf("the provider holds %q", got)
	}
}

func TestDescriptionIsWrittenWhenItLeavesTheScreen(t *testing.T) {
	m, eds, _ := newEditing(t, 130, 40)
	b := eds.box(t)
	b.text = "Typed and left"
	// The wait has not ended when the user goes back to the queue.
	m.Update(editor.Changed{Box: b, Origin: editor.OriginUser})
	m.activeTab = -1
	send(t, m, odd{})
	m.settle()
	if !b.closed {
		t.Fatal("the editor stayed open behind the queue")
	}
	if got := bodyOf(t, m); got != "Typed and left" {
		t.Fatalf("the provider holds %q", got)
	}
	// Shown again, the description is the one typed.
	m.activeTab = 0
	send(t, m, odd{})
	if again := eds.box(t); again == b || again.cfg.Markdown != "Typed and left" {
		t.Fatalf("the editor came back with %q", again.cfg.Markdown)
	}
}

func TestQuitWritesWhatIsNotWritten(t *testing.T) {
	m, eds, prov := newEditing(t, 130, 40)
	b := eds.box(t)
	b.text = "Typed just before quitting"
	m.Update(editor.Changed{Box: b, Origin: editor.OriginUser})
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if got := bodyOf(t, m); got != "Typed just before quitting" {
		t.Fatalf("the provider holds %q", got)
	}
	if !b.closed {
		t.Error("the editor was left open")
	}

	// A write that fails at the end is reported, by ticket.
	m, eds, prov = newEditing(t, 130, 40)
	b = eds.box(t)
	b.text = "Never written"
	m.Update(editor.Changed{Box: b, Origin: editor.OriginUser})
	prov.FailWrites = errors.New("the disk is full")
	err := m.Close()
	if err == nil || !strings.Contains(err.Error(), m.tabs[0].t.Key) || !strings.Contains(err.Error(), "the disk is full") {
		t.Fatalf("Close = %v", err)
	}
	// Nothing typed means nothing written.
	m, _, prov = newEditing(t, 130, 40)
	prov.FailWrites = errors.New("no write is expected")
	if err := m.Close(); err != nil {
		t.Fatalf("Close with nothing typed = %v", err)
	}
}

func TestFailedWriteKeepsTheTextAndIsTriedAgain(t *testing.T) {
	m, eds, prov := newEditing(t, 130, 40)
	b := eds.box(t)
	before := bodyOf(t, m)
	prov.FailWrites = errors.New("the disk is full")
	typed(t, m, b, "Kept through a failure")
	if !strings.Contains(m.notice, "was not saved") || !strings.Contains(m.notice, "the disk is full") {
		t.Fatalf("notice %q", m.notice)
	}
	if got := bodyOf(t, m); got != before {
		t.Fatalf("the provider holds %q", got)
	}
	s := m.saves[saveKey{m.sources[0], m.tabs[0].t.ID}]
	if s == nil || !s.dirty || s.writing || s.text != "Kept through a failure" {
		t.Fatalf("kept: %+v", s)
	}
	// A pane with no room for the editor closes it, and one with room opens
	// it again on the text that was kept.
	checkFrames(t, m, "description after a write that failed")
	send(t, m, tea.WindowSizeMsg{Width: 130, Height: 40})
	if again := eds.box(t); again == b || again.cfg.Markdown != "Kept through a failure" {
		t.Fatalf("the editor came back with %q", again.cfg.Markdown)
	}
	b = eds.box(t)

	prov.FailWrites = nil
	typed(t, m, b, "Kept through a failure, and more")
	if got := bodyOf(t, m); got != "Kept through a failure, and more" {
		t.Fatalf("the provider holds %q", got)
	}
}

func TestSaveNowKey(t *testing.T) {
	m, eds, _ := newEditing(t, 130, 40)
	b := eds.box(t)
	send(t, m, key('e'))
	if !b.focused {
		t.Fatal("e did not give the keyboard to the editor")
	}
	// A key goes to the editor, and not to the ticket view.
	send(t, m, key('c'))
	if m.tabs[0].part != partBody || b.last() != key('c') {
		t.Fatalf("a key typed in the description was taken as a shortcut: part=%d", m.tabs[0].part)
	}
	b.text = "Saved with a key"
	m.Update(editor.Changed{Box: b, Origin: editor.OriginUser})
	send(t, m, ctrlS)
	if got := bodyOf(t, m); got != "Saved with a key" {
		t.Fatalf("the provider holds %q", got)
	}
	send(t, m, esc)
	if b.focused {
		t.Error("esc left the keyboard in the editor")
	}
	// A click on the editor gives the keyboard back, and one elsewhere
	// takes it away.
	send(t, m, tea.MouseClickMsg{X: b.rect.x + 2, Y: b.rect.y + 2, Button: tea.MouseLeft})
	send(t, m, tea.MouseReleaseMsg{X: b.rect.x + 2, Y: b.rect.y + 2, Button: tea.MouseLeft})
	if !b.focused {
		t.Error("a click on the editor did not give it the keyboard")
	}
	send(t, m, tea.MouseClickMsg{X: 1, Y: b.rect.y - 3, Button: tea.MouseLeft})
	send(t, m, tea.MouseReleaseMsg{X: 1, Y: b.rect.y - 3, Button: tea.MouseLeft})
	if b.focused {
		t.Error("a click outside the editor left it the keyboard")
	}
	// The wheel scrolls the editor's own text, with or without the keyboard.
	wheel := tea.MouseWheelMsg{X: b.rect.x + 2, Y: b.rect.y + 2, Button: tea.MouseWheelDown}
	send(t, m, wheel)
	if b.last() != wheel {
		t.Errorf("the wheel over the editor went elsewhere: the editor last got %T", b.last())
	}
}

func TestChangeMadeOutsideReachesACleanEditor(t *testing.T) {
	m, eds, prov := newEditing(t, 130, 40)
	b := eds.box(t)
	id := m.tabs[0].t.ID
	if err := prov.Edit(id, func(tk *ticket.Ticket) { tk.Body = "Written by an agent.\n" }); err != nil {
		t.Fatal(err)
	}
	send(t, m, pollMsg{})
	if len(b.set) != 1 || b.set[0] != "Written by an agent." {
		t.Fatalf("the editor was given %q", b.set)
	}
	if m.notice != "" {
		t.Errorf("notice %q", m.notice)
	}
	// The editor reports the change as the file's, and nothing is written.
	prov.FailWrites = errors.New("no write is expected")
	send(t, m, editor.Changed{Box: b, Origin: editor.OriginFile})
	if _, failed := m.ops.Failed(); failed || m.notice != "" {
		t.Errorf("tq wrote back what it read: %q", m.notice)
	}
	// The same text read again changes nothing.
	prov.Touch()
	send(t, m, pollMsg{})
	if len(b.set) != 1 {
		t.Errorf("the editor was given the same text again: %q", b.set)
	}
}

func TestChangeMadeOutsideDoesNotTakeUnsavedText(t *testing.T) {
	m, eds, prov := newEditing(t, 130, 40)
	b := eds.box(t)
	id := m.tabs[0].t.ID
	key := saveKey{m.sources[0], id}
	b.text = "Mine, not written yet"
	m.Update(editor.Changed{Box: b, Origin: editor.OriginUser})
	if err := prov.Edit(id, func(tk *ticket.Ticket) { tk.Body = "Theirs" }); err != nil {
		t.Fatal(err)
	}
	send(t, m, pollMsg{})
	if len(b.set) != 0 {
		t.Fatalf("the editor was given %q over text that was not written", b.set)
	}
	if !strings.Contains(m.notice, "changed outside tq") || !strings.Contains(m.notice, m.tabs[0].t.Key) {
		t.Fatalf("notice %q", m.notice)
	}
	send(t, m, bodySaveMsg{key: key, n: m.saves[key].n})
	if got := bodyOf(t, m); got != "Mine, not written yet" {
		t.Fatalf("the provider holds %q", got)
	}
}

func TestReadThatBeganBeforeAWriteDoesNotBringTheOldTextBack(t *testing.T) {
	m, eds, _ := newEditing(t, 130, 40)
	b := eds.box(t)
	tab := m.tabs[0]
	old := tab.t
	typed(t, m, b, "Newer than the read")
	// A read that began before the write ended returns now.
	send(t, m, ticketLoadedMsg{src: m.sources[0], t: old, trs: tab.transitions, quiet: true})
	if len(b.set) != 0 {
		t.Fatalf("the editor was given the old text back: %q", b.set)
	}
	if got := tab.t.Body; got != "Newer than the read" {
		t.Errorf("the open ticket holds %q", got)
	}
	if m.notice != "" {
		t.Errorf("notice %q", m.notice)
	}
}

func TestEditorIsCoveredUnderAMenuAndWhileInputIsRefused(t *testing.T) {
	m, eds, _ := newEditing(t, 130, 40)
	b := eds.box(t)
	m.menu = &menu{}
	send(t, m, odd{})
	if !b.covered {
		t.Error("the editor draws under a menu")
	}
	m.menu = nil
	send(t, m, odd{})
	if b.covered {
		t.Error("the editor stays covered after the menu closed")
	}
	if b.last() != (odd{}) {
		t.Errorf("the editor was not passed a message of its own: last got %T", b.last())
	}
	// A grey frame writes every cell, which would wipe the image.
	wait := m.start("Waiting", ops.Wait, func(context.Context) (tea.Msg, error) { return odd{}, nil })
	send(t, m, tea.WindowSizeMsg{Width: 130, Height: 40})
	if !m.blocked() || !b.covered {
		t.Errorf("blocked=%v covered=%v while a request locks input", m.blocked(), b.covered)
	}
	drain(t, m, wait)
	send(t, m, odd{})
	if m.blocked() || b.covered {
		t.Errorf("blocked=%v covered=%v after the request", m.blocked(), b.covered)
	}
}

func TestEditorThatCannotOpenShowsTheDescriptionAsText(t *testing.T) {
	delay := bodyDelay
	bodyDelay = time.Millisecond
	defer func() { bodyDelay = delay }()
	prof, err := profile.Parse(testProfile + "body = \"slate\"\n")
	if err != nil {
		t.Fatal(err)
	}
	eds := &editors{err: errors.New("no terminal picture here")}
	m := New(one(prof, fake.New(0)), Options{OpenEditor: eds.open})
	send(t, m, tea.WindowSizeMsg{Width: 130, Height: 40})
	drain(t, m, m.Init())
	clickLayer(t, m, layerID(idRow, 0))
	if m.body != nil || !strings.Contains(m.notice, "no terminal picture here") {
		t.Fatalf("body=%v notice=%q", m.body, m.notice)
	}
	// The ticket is drawn as one of a profile that edits nothing in place.
	out := screen(m)
	if !strings.Contains(out, "Comments (") || strings.Contains(out, m.styles.Part.Render("Comments")) {
		t.Errorf("the ticket is not drawn as text\n%s", out)
	}
	m.View()
	if m.comp.GetLayer(layerID(idPart, 0)) != nil {
		t.Error("the switches are drawn with no editor to switch to")
	}
	tries := eds.tries
	send(t, m, odd{})
	send(t, m, key('r'))
	if eds.tries != tries {
		t.Fatalf("the editor was tried again unasked: %d tries, then %d", tries, eds.tries)
	}
	checkFrames(t, m, "ticket whose description editor did not open")
	send(t, m, tea.WindowSizeMsg{Width: 130, Height: 40})

	// Asked for, it is tried again.
	eds.err = nil
	send(t, m, key('e'))
	if m.body == nil || m.body.box == nil || !eds.box(t).focused {
		t.Fatalf("e did not open the editor: body=%v", m.body)
	}
}

func TestEditorTheTerminalCannotShowGivesWayToText(t *testing.T) {
	m, eds, _ := newEditing(t, 130, 40)
	b := eds.box(t)
	typed(t, m, b, "Typed before the terminal said no")
	send(t, m, editor.Unshown{Box: b, Why: "this pane shows no images"})
	m.settle()
	if !b.closed || m.body != nil || !strings.Contains(m.notice, "this pane shows no images") {
		t.Fatalf("closed=%v body=%v notice=%q", b.closed, m.body, m.notice)
	}
	if out := screen(m); !strings.Contains(out, "Typed before the terminal said no") {
		t.Errorf("the description is not shown as text\n%s", out)
	}
}

func TestBodyEditorFitsEveryPane(t *testing.T) {
	m, eds, _ := newEditing(t, 130, 40)
	for w := minWidth; w <= 160; w += 11 {
		for h := minHeight; h <= 44; h++ {
			send(t, m, tea.WindowSizeMsg{Width: w, Height: h})
			send(t, m, odd{})
			m.settle()
			out := m.View().Content
			lines := strings.Split(ansi.Strip(out), "\n")
			if len(lines) != h {
				t.Fatalf("pane %dx%d drew %d rows", w, h, len(lines))
			}
			_, rect, ok := m.bodyPlace()
			if !ok {
				// A pane too short for the column shows the ticket as text,
				// with the comment box and no editor of the description.
				if m.body != nil {
					t.Fatalf("pane %dx%d has no room for the editor, and it is open", w, h)
				}
				continue
			}
			b := eds.box(t)
			if m.body == nil || m.body.box != b || m.composer != nil {
				t.Fatalf("pane %dx%d: body=%v composer=%v", w, h, m.body, m.composer)
			}
			if b.rect != rect || b.covered {
				t.Fatalf("pane %dx%d: the editor is at %+v covered=%v, and the column at %+v", w, h, b.rect, b.covered, rect)
			}
			if rect.x < 0 || rect.y < 2 || rect.w < 1 || rect.h < minColumnRows || rect.x+rect.w > w || rect.y+rect.h > h-statusRows {
				t.Fatalf("pane %dx%d: the editor at %+v leaves the pane", w, h, rect)
			}
			for y := rect.y; y < rect.y+rect.h; y++ {
				if cells := ansi.Cut(lines[y], rect.x, rect.x+rect.w); strings.TrimSpace(cells) != "" {
					t.Fatalf("pane %dx%d: row %d under the editor holds %q", w, h, y, cells)
				}
			}
			// The other part has the comment box, in a place of its own.
			clickLayer(t, m, layerID(idPart, partRest))
			m.settle()
			if m.body != nil || m.composer == nil {
				t.Fatalf("pane %dx%d: after the switch body=%v composer=%v", w, h, m.body, m.composer)
			}
			if got := m.View().Content; len(strings.Split(got, "\n")) != h {
				t.Fatalf("pane %dx%d: the other part drew %d rows", w, h, len(strings.Split(got, "\n")))
			}
			clickLayer(t, m, layerID(idPart, partBody))
			m.settle()
		}
	}
}

func TestNarrowPaneHasTheSidebarInTheOtherPart(t *testing.T) {
	m, _, _ := newEditing(t, 70, 40)
	if out := screen(m); strings.Contains(out, "Assignee") {
		t.Fatalf("the sidebar is drawn beside the description in a narrow pane\n%s", out)
	}
	clickLayer(t, m, layerID(idPart, partRest))
	out := screen(m)
	for _, want := range []string{"Assignee", "Comments (", composerName} {
		if !strings.Contains(out, want) {
			t.Errorf("the other part lacks %q\n%s", want, out)
		}
	}
	checkFrames(t, m, "the other part of a ticket whose description is edited in place")
}

func TestFrameMatchesPaneWithTheDescriptionEditor(t *testing.T) {
	m, _, _ := newEditing(t, 130, 40)
	checkFrames(t, m, "description in its editor")
	m.openMenu(m.sources[0], m.tabs[0].t, 20, 10)
	checkFrames(t, m, "menu over the description")
	m.menu = nil
	m.tabs[0].loading = true
	checkFrames(t, m, "description of a ticket being read again")
}
