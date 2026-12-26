package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/lawsmd/tui-q/internal/drafts"
	"github.com/lawsmd/tui-q/internal/editor"
	"github.com/lawsmd/tui-q/internal/people"
	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/provider/fake"
	"github.com/lawsmd/tui-q/ticket"
)

// fakeBox stands in for the editor. It records what the model did with it.
type fakeBox struct {
	cfg     editor.Config
	text    string
	rect    area
	started bool
	covered bool
	focused bool
	closed  bool
	got     []tea.Msg
	// set holds the texts SetText was given.
	set []string
}

func (b *fakeBox) Init() tea.Cmd { b.started = true; return nil }
func (b *fakeBox) Update(msg tea.Msg) tea.Cmd {
	b.got = append(b.got, msg)
	return nil
}
func (b *fakeBox) SetRect(x, y, w, h int) tea.Cmd { b.rect = area{x, y, w, h}; return nil }
func (b *fakeBox) Cover(on bool) tea.Cmd          { b.covered = on; return nil }
func (b *fakeBox) Contains(x, y int) bool {
	return x >= b.rect.x && x < b.rect.x+b.rect.w && y >= b.rect.y && y < b.rect.y+b.rect.h
}
func (b *fakeBox) Focus(on bool)      { b.focused = on }
func (b *fakeBox) Text() string       { return b.text }
func (b *fakeBox) Background() string { return b.cfg.Background }
func (b *fakeBox) SetText(_ context.Context, text string) error {
	b.text = text
	b.set = append(b.set, text)
	return nil
}
func (b *fakeBox) Export(context.Context) (string, error) { return b.text, nil }
func (b *fakeBox) Changes() tea.Cmd                       { return nil }
func (b *fakeBox) Close()                                 { b.closed = true }

// last returns the newest message the box was given.
func (b *fakeBox) last() tea.Msg {
	if len(b.got) == 0 {
		return nil
	}
	return b.got[len(b.got)-1]
}

// editors hands out fake boxes and keeps them for the test to look at.
type editors struct {
	boxes  []*fakeBox
	tries  int
	warmed int
	err    error
}

func (e *editors) open(cfg editor.Config) (editor.Box, error) {
	e.tries++
	if e.err != nil {
		return nil, e.err
	}
	b := &fakeBox{cfg: cfg, text: cfg.Markdown}
	e.boxes = append(e.boxes, b)
	return b, nil
}

func (e *editors) box(t *testing.T) *fakeBox {
	t.Helper()
	if len(e.boxes) == 0 {
		t.Fatal("no comment box was opened")
	}
	return e.boxes[len(e.boxes)-1]
}

// newCommenting builds a model that can open a comment box.
func newCommenting(t *testing.T, w, h int, opts Options, kept ...Source) (*Model, *editors) {
	t.Helper()
	prof, err := profile.Parse(testProfile)
	if err != nil {
		t.Fatal(err)
	}
	eds := &editors{}
	opts.OpenEditor = eds.open
	opts.WarmEditor = func() { eds.warmed++ }
	m := New(one(prof, fake.New(0), kept...), opts)
	send(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	drain(t, m, m.Init())
	return m, eds
}

// openBox opens the first ticket of the queue, which opens its comment box.
func openBox(t *testing.T, m *Model, eds *editors) *fakeBox {
	t.Helper()
	clickLayer(t, m, layerID(idRow, 0))
	return eds.box(t)
}

// inside is where the model means the editor of the open box to be.
func inside(m *Model) area {
	return m.composerPlace().rect
}

func key(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code, Text: string(code)} }

var (
	esc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	ctrlS = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
)

func TestCommentBoxNeedsAnEditorAndACommenter(t *testing.T) {
	m := newModel(t, 110, 30)
	clickLayer(t, m, layerID(idRow, 0))
	m.View()
	if m.comp.GetLayer(idComment) != nil {
		t.Error("a model with no editor shows the comment box")
	}

	prof, err := profile.Parse(testProfile)
	if err != nil {
		t.Fatal(err)
	}
	eds := &editors{}
	// Wrapped in the interface, the fake provider can no longer comment.
	prov := struct{ provider.Provider }{fake.New(0)}
	m = New(one(prof, prov), Options{OpenEditor: eds.open, WarmEditor: func() { eds.warmed++ }})
	send(t, m, tea.WindowSizeMsg{Width: 110, Height: 30})
	drain(t, m, m.Init())
	clickLayer(t, m, layerID(idRow, 0))
	m.View()
	if m.comp.GetLayer(idComment) != nil {
		t.Error("a provider that cannot comment is shown the comment box")
	}
	send(t, m, key('c'))
	if m.composer != nil || eds.warmed != 0 || eds.tries != 0 {
		t.Errorf("composer=%v warmed=%d tries=%d, want none", m.composer, eds.warmed, eds.tries)
	}
}

func TestEveryTicketViewHasACommentBox(t *testing.T) {
	m, eds := newCommenting(t, 110, 40, Options{})
	if eds.warmed != 0 || eds.tries != 0 {
		t.Fatal("the editor was started before any ticket was shown")
	}
	b := openBox(t, m, eds)
	key := m.tabs[0].t.Key
	if eds.warmed != 1 || eds.tries != 1 {
		t.Errorf("warmed %d times and opened %d, want once each", eds.warmed, eds.tries)
	}
	if b.cfg.Format != provider.CommentMarkdown || b.cfg.Title != "comment on "+key || b.cfg.Meta["ticket"] != key ||
		b.cfg.Background == "" || b.cfg.Background != m.styles.ComposerBack {
		t.Errorf("config = %+v", b.cfg)
	}
	// The keyboard stays with the ticket until the box is asked for.
	if !b.started || b.focused || b.covered {
		t.Errorf("started=%v focused=%v covered=%v, want a started box without the keyboard", b.started, b.focused, b.covered)
	}
	if size, ok := b.got[0].(tea.WindowSizeMsg); !ok || size.Width != 110 || size.Height != 40 {
		t.Errorf("the first message to the box was %#v, want the window's size", b.got[0])
	}
	idle := b.rect
	if idle != inside(m) || idle.h != composerIdleRows {
		t.Fatalf("idle box at %+v, want %+v", idle, inside(m))
	}
	out := screen(m)
	for _, want := range []string{composerName, "send", "discard"} {
		if !strings.Contains(out, want) {
			t.Errorf("screen lacks %q\n%s", want, out)
		}
	}
	// The box is known by its colour, with no words on how to use it.
	for _, not := range []string{"press c", "click here", "ctrl+s"} {
		if strings.Contains(out, not) {
			t.Errorf("screen says %q\n%s", not, out)
		}
	}

	// Written in, the box is taller, and it shrinks again afterwards.
	clickLayer(t, m, idComment)
	if !b.focused || b.rect != inside(m) || b.rect.h <= idle.h {
		t.Fatalf("writing: focused=%v box at %+v, idle was %+v", b.focused, b.rect, idle)
	}
	if strings.Contains(screen(m), "ctrl+s") {
		t.Errorf("the box being written in explains its keys\n%s", screen(m))
	}
	send(t, m, esc)
	if b.focused || b.rect.h != idle.h {
		t.Fatalf("after esc: focused=%v box at %+v, want the %d rows it had", b.focused, b.rect, idle.h)
	}

	// Text put in the box by another program makes it tall without the
	// keyboard, and it stays tall until it is empty again.
	b.text = "a draft from elsewhere"
	send(t, m, editor.Changed{})
	if b.focused || b.rect.h <= idle.h {
		t.Fatalf("holding text: focused=%v box at %+v, idle was %+v", b.focused, b.rect, idle)
	}
	clickLayer(t, m, idComment)
	send(t, m, esc)
	if b.rect.h <= idle.h {
		t.Fatalf("holding text after esc: box at %+v, idle was %+v", b.rect, idle)
	}
	b.text = " \n"
	send(t, m, editor.Changed{})
	if b.rect.h != idle.h {
		t.Fatalf("emptied: box at %+v, want the %d rows it had", b.rect, idle.h)
	}

	// The users offered after "@" come from the provider.
	users, err := b.cfg.Mentions(context.Background(), "al")
	if err != nil || len(users) != 1 || users[0].Name != "alex" {
		t.Errorf("mentions = %+v, %v", users, err)
	}
}

// checkBox checks the comment box against the frame on screen: the frame
// fits the pane, the editor is where the model means it to be or is told
// not to draw, and its rows hold no text.
func checkBox(t *testing.T, m *Model, b *fakeBox, w, h int, what string) boxPlace {
	t.Helper()
	lines := strings.Split(screen(m), "\n")
	if len(lines) != h {
		t.Fatalf("pane %dx%d %s: drew %d rows", w, h, what, len(lines))
	}
	p := m.composerPlace()
	if p.line.h > 0 && !strings.Contains(lines[p.line.y], "╭─ "+composerName+" ") {
		t.Fatalf("pane %dx%d %s: row %d is not the border with the box's name: %q", w, h, what, p.line.y, lines[p.line.y])
	}
	if p.rect.h == 0 {
		if !b.covered {
			t.Fatalf("pane %dx%d %s: a box with no row in view still draws, at %+v", w, h, what, b.rect)
		}
		return p
	}
	r := b.rect
	if b.covered || r != p.rect || r.x < 0 || r.x+r.w > w || r.y < 2 || r.y+r.h > h-statusRows {
		t.Fatalf("pane %dx%d %s: covered=%v box at %+v, want %+v", w, h, what, b.covered, r, p.rect)
	}
	for y := r.y; y < r.y+r.h; y++ {
		// The editor is everything between the two sides of the border.
		row := []rune(lines[y])
		if len(row) <= r.x+r.w || row[r.x-1] != '│' || row[r.x+r.w] != '│' {
			t.Fatalf("pane %dx%d %s: row %d of the box has no border at its sides: %q", w, h, what, y, lines[y])
		}
		if got := string(row[r.x : r.x+r.w]); strings.TrimSpace(got) != "" {
			t.Fatalf("pane %dx%d %s: row %d of the box holds %q", w, h, what, y, got)
		}
	}
	// The border is the row above the editor and the row below it.
	if p.line.h > 0 && (r.y != p.line.y+1 || r.x != p.line.x+1 || r.w != p.line.w-2) {
		t.Fatalf("pane %dx%d %s: editor at %+v is not inside the border at %+v", w, h, what, r, p.line)
	}
	if p.pinned && p.line.h == 0 {
		t.Fatalf("pane %dx%d %s: the pinned box has no border above it: %+v", w, h, what, p)
	}
	if (p.pinned || r.h == p.rows) && r.y+r.h < h-statusRows && p.line.h > 0 {
		if row := []rune(lines[r.y+r.h]); len(row) <= r.x+r.w || row[r.x-1] != '╰' || row[r.x+r.w] != '╯' {
			t.Fatalf("pane %dx%d %s: row %d is not the border under the box: %q", w, h, what, r.y+r.h, lines[r.y+r.h])
		}
	}
	return p
}

// checkPinned checks what checkBox does, and that a box written in or
// holding text is in view: whole in its place, or pinned to the edge of the
// column with at least the rows it is owed. Nothing that can be clicked in
// the ticket lies under it.
func checkPinned(t *testing.T, m *Model, b *fakeBox, w, h int, what string) boxPlace {
	t.Helper()
	p := checkBox(t, m, b, w, h, what)
	if !p.on {
		return p
	}
	col := m.tabs[0].mainArea
	keep := pinnedRows(m.composer, col.h)
	switch {
	case keep == 0:
		return p
	case !p.pinned && p.rect.h != p.rows:
		t.Fatalf("pane %dx%d %s: the box is cut and not pinned: %+v", w, h, what, p)
	case p.pinned && (p.rect.h < keep || p.rect.h > p.rows):
		t.Fatalf("pane %dx%d %s: the pinned box has %d rows, want %d to %d", w, h, what, p.rect.h, keep, p.rows)
	case p.pinned && p.view.h+p.all.h != col.h, p.pinned && p.view.h < 1:
		t.Fatalf("pane %dx%d %s: the box at %+v and the view at %+v do not make up the column %+v", w, h, what, p.all, p.view, col)
	case p.pinned && p.all.y != col.y && p.all.y+p.all.h != col.y+col.h:
		t.Fatalf("pane %dx%d %s: the pinned box at %+v is not at an edge of the column %+v", w, h, what, p.all, col)
	}
	// Everything that can be clicked in the column is five cells wide or more.
	for y := p.line.y; y <= p.rect.y+p.rect.h; y++ {
		for x := col.x; x < col.x+col.w; x += 5 {
			switch kind, _ := splitID(m.at(x, y)); kind {
			case "", idComment, idCommentSend, idCommentDiscard, idCommentKind:
			default:
				t.Fatalf("pane %dx%d %s: cell %d,%d of the box is %q of the ticket", w, h, what, x, y, kind)
			}
		}
	}
	return p
}

func TestCommentBoxFitsEveryPane(t *testing.T) {
	// Each width has a model of its own, so the widths are checked at once.
	for w := minWidth; w <= 160; w += 11 {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			t.Parallel()
			m, eds := newCommenting(t, 110, 30, Options{})
			b := openBox(t, m, eds)
			for h := minHeight; h <= 44; h++ {
				boxFitsPane(t, m, b, w, h)
			}
		})
	}
}

// boxFitsPane checks the comment box in one size of pane, idle and written
// in, at places all down the ticket.
func boxFitsPane(t *testing.T, m *Model, b *fakeBox, w, h int) {
	t.Helper()
	tab := m.tabs[0]
	send(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	// Idle, at every place the ticket can be scrolled to.
	for tab.offset = 0; ; tab.offset += 1 + h/3 {
		at := tab.offset
		send(t, m, odd{})
		// A pane with no room for the column has no box to scroll.
		if p := checkBox(t, m, b, w, h, "idle"); !p.on || tab.offset != at {
			break
		}
	}
	// Asked for, the box comes into view with a row to write in, and stays
	// there wherever the ticket is scrolled to.
	tab.offset = 0
	send(t, m, key('c'))
	if p := checkPinned(t, m, b, w, h, "asked for"); p.line.h == 0 || p.rect.h < 1 {
		t.Fatalf("pane %dx%d: the box being written in is at %+v", w, h, p)
	}
	for tab.offset = 0; ; tab.offset += 1 + h/3 {
		at := tab.offset
		send(t, m, odd{})
		if checkPinned(t, m, b, w, h, "writing"); tab.offset != at {
			break
		}
	}
	send(t, m, esc)
}

func TestCommentBoxIsUnderTheCommentsHeading(t *testing.T) {
	m, eds := newCommenting(t, 110, 60, Options{})
	b := openBox(t, m, eds)
	if len(m.tabs[0].t.Comments) == 0 {
		t.Fatal("the fixture ticket has no comments to put the box among")
	}
	lines := strings.Split(screen(m), "\n")
	row := func(text string) int {
		for y, line := range lines {
			if strings.Contains(line, text) {
				return y
			}
		}
		t.Fatalf("screen lacks %q\n%s", text, strings.Join(lines, "\n"))
		return -1
	}
	// The heading, a blank line, the box's line and its editor.
	box, comments := row(composerName), row("Comments (")
	if box != b.rect.y-1 || comments != box-2 || box < 4 {
		t.Fatalf("box line on row %d, editor at %+v, comments heading on row %d", box, b.rect, comments)
	}

	// With the oldest comment first, the box follows the comments.
	m.sources[0].prefs.CommentsOldestFirst = true
	m.tabs[0].main = nil
	send(t, m, odd{})
	lines = strings.Split(screen(m), "\n")
	if box, comments := row(composerName), row("Comments ("); box <= comments+2 || box != b.rect.y-1 {
		t.Fatalf("oldest first: box line on row %d, editor at %+v, comments heading on row %d", box, b.rect, comments)
	}
	m.sources[0].prefs.CommentsOldestFirst = false
	m.tabs[0].main = nil
	send(t, m, odd{})

	// The box scrolls with the ticket.
	was := b.rect
	send(t, m, tea.WindowSizeMsg{Width: 110, Height: 14})
	m.tabs[0].offset = 0
	send(t, m, odd{})
	top := b.rect
	send(t, m, tea.MouseWheelMsg{X: 5, Y: 6, Button: tea.MouseWheelDown})
	if b.rect == top && !b.covered {
		t.Fatalf("the box stayed at %+v when the ticket was scrolled (it was at %+v in the tall pane)", top, was)
	}
}

// ticketRows are the rows of the main column that show the lines of the
// ticket, by the row of the window each is on.
func ticketRows(m *Model) map[int]string {
	lines := strings.Split(screen(m), "\n")
	tab, p := m.tabs[0], m.composerPlace()
	rows := map[int]string{}
	for y := tab.mainView.y; y < tab.mainView.y+tab.mainView.h; y++ {
		if !p.pinned && (y >= p.rect.y-1 && y <= p.rect.y+p.rect.h) {
			continue
		}
		rows[y] = string([]rune(lines[y])[tab.mainView.x : tab.mainView.x+tab.mainView.w])
	}
	return rows
}

// sameRows checks that every row in both sets shows the same line, and that
// there are some.
func sameRows(t *testing.T, what string, before, after map[int]string) {
	t.Helper()
	n := 0
	for y, was := range before {
		if now, ok := after[y]; ok {
			if n++; now != was {
				t.Fatalf("%s: row %d showed %q and shows %q", what, y, was, now)
			}
		}
	}
	if n == 0 {
		t.Fatalf("%s: no row of the ticket is in view before and after", what)
	}
}

func TestCommentBoxStaysInViewWhileTheTicketScrolls(t *testing.T) {
	const w, h = 110, 24
	m, eds := newCommenting(t, w, h, Options{})
	b := openBox(t, m, eds)
	tab := m.tabs[0]
	at := func(offset int) boxPlace {
		t.Helper()
		tab.offset = offset
		send(t, m, odd{})
		return checkPinned(t, m, b, w, h, "scrolling")
	}
	send(t, m, key('c'))

	// Above its place the box is at the foot of the column, below it at the
	// head, and in its place it has its full size.
	top := at(0)
	col := tab.mainArea
	small := pinnedRows(m.composer, col.h)
	if !top.pinned || top.rect.h != small || top.all.y+top.all.h != col.y+col.h || top.view.y != col.y {
		t.Fatalf("at the top of the ticket the box is at %+v in %+v, want %d rows at the foot", top, col, small)
	}
	place := tab.mainBox
	if p := at(place); p.pinned || p.rect.h != p.rows || p.line.y != col.y {
		t.Fatalf("in its place the box is at %+v, want all %d rows", p, p.rows)
	}
	end := at(10000)
	if !end.pinned || end.rect.h != small || end.all.y != col.y || end.view.y+end.view.h != col.y+col.h {
		t.Fatalf("at the end of the ticket the box is at %+v in %+v, want %d rows at the head", end, col, small)
	}
	last := tab.offset

	// Pinned at its small size the box stays where it is, so its image is
	// not drawn again. The wheel leaves it the keyboard.
	send(t, m, tea.MouseWheelMsg{X: 5, Y: col.y + col.h - 1, Button: tea.MouseWheelUp})
	if m.View(); tab.offset != last-wheelStep || b.rect != end.rect || !b.focused {
		t.Fatalf("a notch up from the end: offset %d to %d, box %+v to %+v, focused=%v", last, tab.offset, end.rect, b.rect, b.focused)
	}

	// Every line of the ticket can be read past the box.
	seen := map[int]bool{}
	total := len(tab.main) + end.rows + boxLines
	for offset := 0; offset <= last; offset++ {
		p := at(offset)
		for row := p.view.y - col.y; row < p.view.y-col.y+p.view.h; row++ {
			seen[offset+row] = true
		}
	}
	for line := range total {
		if (line < place || line >= place+end.rows+boxLines) && !seen[line] {
			t.Errorf("line %d of %d is never in view", line, total)
		}
	}

	// Text keeps the box in view without the keyboard. Emptied, it goes back
	// to its place.
	b.text = "half a thought"
	send(t, m, editor.Changed{})
	send(t, m, esc)
	if p := at(0); b.focused || !p.pinned {
		t.Fatalf("holding text without the keyboard: focused=%v box at %+v", b.focused, p)
	}
	b.text = ""
	send(t, m, editor.Changed{})
	if p := checkBox(t, m, b, w, h, "emptied"); p.pinned || !b.covered {
		t.Fatalf("emptied: covered=%v box at %+v, want it out of view", b.covered, p)
	}
}

func TestAskingForTheCommentBoxLeavesTheTicketWhereItIs(t *testing.T) {
	const w, h = 110, 18
	m, eds := newCommenting(t, w, h, Options{})
	b := openBox(t, m, eds)
	tab := m.tabs[0]
	for _, from := range []struct {
		name   string
		offset int
	}{{"above the box", 0}, {"below the box", 10000}} {
		tab.offset = from.offset
		send(t, m, odd{})
		before := ticketRows(m)
		if p := m.composerPlace(); p.rect.h != 0 {
			t.Fatalf("%s: the idle box is in view at %+v", from.name, p)
		}
		send(t, m, key('c'))
		if p := checkPinned(t, m, b, w, h, from.name); !p.pinned || !b.focused {
			t.Fatalf("%s: focused=%v box at %+v, want it pinned", from.name, b.focused, p)
		}
		sameRows(t, from.name+", after c", before, ticketRows(m))
		send(t, m, esc)
		sameRows(t, from.name+", after esc", before, ticketRows(m))

		// Sent, the box is closed and opens again empty. The ticket gains a
		// comment, so only a discarded one leaves its lines as they were.
		send(t, m, key('c'))
		b.text = "never mind"
		send(t, m, editor.Changed{})
		during := ticketRows(m)
		clickLayer(t, m, idCommentDiscard)
		b = eds.box(t)
		sameRows(t, from.name+", after discard", during, ticketRows(m))
	}

	// An empty box in view comes into view whole.
	tab.offset = max(tab.mainBox-tab.mainArea.h+3, 0)
	send(t, m, odd{})
	if p := m.composerPlace(); p.line.h == 0 {
		t.Fatalf("the idle box is not in view at %+v", p)
	}
	clickLayer(t, m, idComment)
	if p := checkPinned(t, m, b, w, h, "clicked in its place"); p.pinned || p.rect.h != p.rows {
		t.Fatalf("clicked in its place the box is at %+v, want all its rows", p)
	}

	// Holding text and pinned, it takes the keyboard back where it is.
	b.text = "half a thought"
	send(t, m, editor.Changed{})
	tab.offset = max(tab.offset-4, 0)
	send(t, m, esc)
	was := m.composerPlace()
	if !was.pinned {
		t.Fatalf("scrolled up from its place the box is at %+v, want it pinned", was)
	}
	clickLayer(t, m, idComment)
	if p := m.composerPlace(); !b.focused || p != was {
		t.Fatalf("focused=%v, box from %+v to %+v", b.focused, was, p)
	}
}

func TestKeysGoToTheCommentBoxOnlyWhileItHasTheKeyboard(t *testing.T) {
	m, eds := newCommenting(t, 110, 30, Options{})
	b := openBox(t, m, eds)
	n := len(b.got)
	send(t, m, tea.PasteMsg{Content: "not for the box"})
	if len(b.got) != n {
		t.Fatalf("a paste reached a box without the keyboard: %#v", b.got[n:])
	}

	send(t, m, key('c'))
	if !b.focused || len(b.got) != n {
		t.Fatalf("after c: focused=%v, box got %#v", b.focused, b.got[n:])
	}
	// q and ctrl+c would quit, and tab would change queue.
	for _, k := range []tea.KeyPressMsg{key('q'), key('c'), {Code: 'c', Mod: tea.ModCtrl}, {Code: tea.KeyTab}} {
		_, cmd := m.Update(k)
		if got, ok := b.last().(tea.KeyPressMsg); !ok || got.String() != k.String() {
			t.Fatalf("%s did not reach the box; it last got %#v", k.String(), b.last())
		}
		if cmd != nil {
			if _, quit := cmd().(tea.QuitMsg); quit {
				t.Fatalf("%s quit the program", k.String())
			}
		}
	}
	if m.activeTab != 0 {
		t.Fatal("a key typed in the box left the ticket")
	}
	send(t, m, tea.PasteMsg{Content: "pasted"})
	if got, ok := b.last().(tea.PasteMsg); !ok || got.Content != "pasted" {
		t.Fatalf("pasted text did not reach the box; it last got %#v", b.last())
	}

	// Esc gives the keyboard back and leaves the box where it is.
	send(t, m, esc)
	if b.focused || b.closed || m.composer == nil || m.activeTab != 0 {
		t.Fatalf("after esc: focused=%v closed=%v composer=%v tab=%d", b.focused, b.closed, m.composer, m.activeTab)
	}
	n = len(b.got)
	send(t, m, key('x'))
	if len(b.got) != n {
		t.Fatalf("a key reached the box without the keyboard: %#v", b.got[n:])
	}
}

func TestMouseInsideTheCommentBoxIsTheBoxes(t *testing.T) {
	m, eds := newCommenting(t, 110, 60, Options{})
	b := openBox(t, m, eds)
	tab := m.tabs[0]
	x, y := b.rect.x+3, b.rect.y+1

	// A click inside gives the box the keyboard, and it gets the drag.
	n := len(b.got)
	send(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	send(t, m, tea.MouseMotionMsg{X: x + 4, Y: y, Button: tea.MouseLeft})
	send(t, m, tea.MouseReleaseMsg{X: x + 4, Y: 1, Button: tea.MouseLeft})
	if !b.focused || len(b.got) != n+3 {
		t.Fatalf("focused=%v, box got %d of the 3 mouse messages", b.focused, len(b.got)-n)
	}
	// Once the button is up the pointer's moves are no longer the box's.
	send(t, m, tea.MouseMotionMsg{X: x, Y: y})
	if len(b.got) != n+3 {
		t.Fatal("a move with no button down reached the box")
	}

	// The wheel is the box's while it is written in.
	send(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	send(t, m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	offset := tab.offset
	y = b.rect.y + 1
	send(t, m, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
	if _, ok := b.last().(tea.MouseWheelMsg); !ok || tab.offset != offset {
		t.Fatalf("wheel in the box: box last got %#v, ticket offset %d to %d", b.last(), offset, tab.offset)
	}
	send(t, m, tea.MouseWheelMsg{X: x, Y: 8, Button: tea.MouseWheelDown})
	m.View()
	if tab.offset == offset {
		t.Fatal("the wheel above the box did not scroll the ticket")
	}

	// A click on the ticket takes the keyboard away.
	send(t, m, tea.MouseClickMsg{X: 3, Y: 8, Button: tea.MouseLeft})
	send(t, m, tea.MouseReleaseMsg{X: 3, Y: 8, Button: tea.MouseLeft})
	if b.focused {
		t.Fatal("a click outside the box left it the keyboard")
	}
}

// odd is a message the model knows nothing about, as the editor's own are.
type odd struct{}

func TestCommentBoxGetsUnknownMessagesAndIsCoveredByPopups(t *testing.T) {
	m, eds := newCommenting(t, 110, 30, Options{})
	b := openBox(t, m, eds)
	send(t, m, odd{})
	if _, ok := b.last().(odd); !ok {
		t.Fatal("a message the model does not know did not reach the box")
	}

	// The text keeps the box in view when the click takes the keyboard.
	b.text = "half a thought"
	send(t, m, editor.Changed{})
	send(t, m, key('c'))
	clickLayer(t, m, idMove)
	if m.menu == nil || !b.covered {
		t.Fatalf("menu=%v covered=%v, want an open menu and a covered box", m.menu != nil, b.covered)
	}
	send(t, m, esc)
	if m.menu != nil || b.covered {
		t.Fatalf("menu=%v covered=%v, want both gone", m.menu != nil, b.covered)
	}

	send(t, m, key('c'))
	drain(t, m, m.askUser(m.sources[0], m.tabs[0].t, 5, 5))
	send(t, m, tea.WindowSizeMsg{Width: 110, Height: 30})
	if m.form == nil || !b.covered {
		t.Fatalf("form=%v covered=%v, want an open form and a covered box", m.form != nil, b.covered)
	}
	n := len(b.got)
	send(t, m, odd{})
	if _, ok := b.last().(odd); !ok || len(b.got) != n+1 {
		t.Fatal("with a form open, a message the model does not know did not reach the box")
	}
	// The form has the keyboard, not the box.
	send(t, m, key('a'))
	if len(b.got) != n+1 {
		t.Fatal("a key typed in the form reached the box")
	}
	send(t, m, esc)
	if m.form != nil || b.covered {
		t.Fatalf("form=%v covered=%v, want both gone", m.form != nil, b.covered)
	}
}

func TestCommentBoxFollowsTheTicketTabOnShow(t *testing.T) {
	dir := t.TempDir()
	m, eds := newCommenting(t, 110, 31, Options{}, Source{Drafts: drafts.Open(dir)})
	first := openBox(t, m, eds)
	first.text = "For the first"
	send(t, m, editor.Changed{})

	// A second ticket takes the screen: the box of the first closes with
	// its draft kept, and one opens for the second.
	send(t, m, tea.KeyPressMsg{Code: '/', Text: "/"})
	typeText(t, m, "104")
	enter(t, m)
	second := eds.box(t)
	if !first.closed || len(eds.boxes) != 2 || second.cfg.Meta["ticket"] != "DEMO-104" || second.text != "" {
		t.Fatalf("closed=%v boxes=%d second=%+v", first.closed, len(eds.boxes), second.cfg)
	}
	second.text = "For the second"
	send(t, m, editor.Changed{})

	// Each tab gets a box holding its own draft.
	for i, want := range []string{"For the first", "For the second"} {
		clickLayer(t, m, layerID(idTicketTab, i))
		b := eds.box(t)
		if len(eds.boxes) != 3+i || b.closed || b.cfg.Markdown != want || b.cfg.Meta["ticket"] != m.tabs[i].t.Key {
			t.Fatalf("tab %d: boxes=%d closed=%v box=%+v, want one open with %q", i, len(eds.boxes), b.closed, b.cfg, want)
		}
		if m.composer == nil || m.composer.id != m.tabs[i].t.ID {
			t.Fatalf("tab %d: the box on screen is not its ticket's", i)
		}
	}
	checkBox(t, m, eds.box(t), 110, 31, "second ticket tab")
}

func TestLeavingTheTicketKeepsTheDraft(t *testing.T) {
	dir := t.TempDir()
	m, eds := newCommenting(t, 110, 31, Options{}, Source{Drafts: drafts.Open(dir)})
	b := openBox(t, m, eds)
	id := m.tabs[0].t.ID

	// A box that was never typed in leaves nothing behind.
	clickLayer(t, m, layerID(idQueueTab, 0))
	if !b.closed || m.composer != nil || m.sources[0].drafts.Get(id) != "" {
		t.Fatalf("closed=%v composer=%v draft=%q", b.closed, m.composer, m.sources[0].drafts.Get(id))
	}

	clickLayer(t, m, layerID(idTicketTab, 0))
	b = eds.box(t)
	if len(eds.boxes) != 2 || b.closed {
		t.Fatalf("%d boxes opened, want a second one for the ticket shown again", len(eds.boxes))
	}
	b.text = "Half a **thought**"
	send(t, m, editor.Changed{}) // writes the draft after a moment
	if got := drafts.Open(dir).Get(id); got != b.text {
		t.Fatalf("draft on disk = %q", got)
	}
	b.text = "Half a **thought**, and more"
	_, _ = m.Update(editor.Changed{}) // the draft is not written yet
	clickLayer(t, m, layerID(idQueueTab, 0))
	if !b.closed || m.composer != nil {
		t.Fatalf("closed=%v composer=%v, want the box gone with its ticket", b.closed, m.composer)
	}
	if got := drafts.Open(dir).Get(id); got != b.text {
		t.Fatalf("draft on disk after leaving = %q", got)
	}

	clickLayer(t, m, layerID(idTicketTab, 0))
	if got := eds.box(t); got == b || got.cfg.Markdown != b.text {
		t.Fatalf("the box opened again with %q", got.cfg.Markdown)
	}

	// Discard empties the box: this one goes and an empty one takes its place.
	b = eds.box(t)
	clickLayer(t, m, idCommentDiscard)
	if got := drafts.Open(dir).Get(id); got != "" || !b.closed {
		t.Fatalf("after discard: draft=%q closed=%v", got, b.closed)
	}
	if got := eds.box(t); got == b || got.closed || got.cfg.Markdown != "" || m.composer == nil {
		t.Fatalf("after discard the box holds %q (composer=%v)", got.cfg.Markdown, m.composer)
	}
}

// mentioner is a provider with its own search for people to mention.
type mentioner struct {
	provider.Provider
	asked []string
	fail  error
}

func (p *mentioner) Mentionable(_ context.Context, _, query string) ([]ticket.User, error) {
	p.asked = append(p.asked, query)
	if p.fail != nil {
		return nil, p.fail
	}
	return []ticket.User{{ID: "u-7", Name: "Robin Reader"}, {ID: "u-1", Name: "Rowan Kept"}}, nil
}

func ids(users []ticket.User) string {
	var out []string
	for _, u := range users {
		out = append(out, u.ID)
	}
	return strings.Join(out, " ")
}

func TestMentionsOfferTheTicketThenKeptThenTheSearch(t *testing.T) {
	known := people.Open("")
	if err := known.Note(ticket.User{ID: "u-1", Name: "Rowan Kept"}); err != nil {
		t.Fatal(err)
	}
	prov := &mentioner{Provider: fake.New(0)}
	on := &crowd{}
	find := mentions(prov, known, "DEMO-101", on)
	ctx := context.Background()

	// A blank query offers who is known without a search.
	if got, err := find(ctx, ""); err != nil || ids(got) != "u-1" || len(prov.asked) != 0 {
		t.Fatalf("blank query found %q, %v after asking %v", ids(got), err, prov.asked)
	}
	// A kept person who matches does not stop the search: someone else of
	// that name may be on the ticket or the site.
	if got, _ := find(ctx, "ro"); ids(got) != "u-1 u-7" || len(prov.asked) != 1 {
		t.Fatalf("found %q after asking %v", ids(got), prov.asked)
	}
	// The same query again is answered from what the search gave.
	if got, _ := find(ctx, "RO "); ids(got) != "u-1 u-7" || len(prov.asked) != 1 {
		t.Fatalf("found %q after asking %v", ids(got), prov.asked)
	}

	// The people of the ticket come first, once the ticket has them.
	on.set([]ticket.User{{ID: "u-9", Name: "Rory Commenter"}, {ID: "u-3", Name: "Ann Other"}})
	if got, _ := find(ctx, "ro"); ids(got) != "u-9 u-1 u-7" {
		t.Fatalf("found %q", ids(got))
	}
	if got, _ := find(ctx, ""); ids(got) != "u-9 u-3 u-1" {
		t.Fatalf("blank query found %q", ids(got))
	}

	// A failed search still offers the people already found.
	prov.fail = errors.New("the site said no")
	if got, err := find(ctx, "rory"); err != nil || ids(got) != "u-9" {
		t.Fatalf("found %q, %v", ids(got), err)
	}
	if _, err := find(ctx, "zed"); err == nil {
		t.Fatal("a failed search with nobody found gave no error")
	}
}

func TestSendingACommentKeepsThePeopleItMentions(t *testing.T) {
	m, eds := newCommenting(t, 110, 31, Options{})
	b := openBox(t, m, eds)
	b.text = "over to [@Sam Sample](mention:u%3A2)"
	send(t, m, editor.Changed{})

	m.sources[0].prov.(*fake.Provider).FailWrites = errors.New("the site said no")
	clickLayer(t, m, idCommentSend)
	if got := m.sources[0].people.Match(""); len(got) != 0 {
		t.Fatalf("a failed send kept %+v", got)
	}
	m.ops.Dismiss()
	m.sources[0].prov.(*fake.Provider).FailWrites = nil

	clickLayer(t, m, idCommentSend)
	want := ticket.User{ID: "u:2", Name: "Sam Sample"}
	if got := m.sources[0].people.Match("sam"); len(got) != 1 || got[0] != want {
		t.Fatalf("kept %+v, want %+v", got, want)
	}
	// The next box offers that person without a search.
	found, err := eds.box(t).cfg.Mentions(context.Background(), "")
	if err != nil || len(found) != 1 || found[0] != want {
		t.Fatalf("offered %+v, %v", found, err)
	}
}

func TestSendingAComment(t *testing.T) {
	m, eds := newCommenting(t, 110, 31, Options{})
	b := openBox(t, m, eds)
	id := m.tabs[0].t.ID
	before := len(stored(t, m, id).Comments)

	clickLayer(t, m, idCommentSend)
	if !strings.Contains(m.notice, "empty") || len(stored(t, m, id).Comments) != before {
		t.Fatalf("an empty comment: notice=%q", m.notice)
	}

	b.text = "Shipped in **1.2**"
	send(t, m, editor.Changed{})

	// A send that fails keeps the box and the draft.
	m.sources[0].prov.(*fake.Provider).FailWrites = errors.New("the site said no")
	clickLayer(t, m, idCommentSend)
	if _, failed := m.ops.Failed(); !failed || b.closed || m.composer == nil || m.sources[0].drafts.Get(id) != b.text {
		t.Fatalf("after a failed send: failed=%v closed=%v composer=%v draft=%q", failed, b.closed, m.composer, m.sources[0].drafts.Get(id))
	}
	if len(stored(t, m, id).Comments) != before {
		t.Fatal("a failed send added a comment")
	}
	m.ops.Dismiss()
	m.sources[0].prov.(*fake.Provider).FailWrites = nil

	// ctrl+s sends from inside the box.
	send(t, m, key('c'))
	send(t, m, ctrlS)
	comments := stored(t, m, id).Comments
	if len(comments) != before+1 {
		t.Fatalf("%d comments, want %d", len(comments), before+1)
	}
	if c := comments[len(comments)-1]; c.Body != "Shipped in **1.2**" || c.Author != fake.People[0] {
		t.Fatalf("the new comment = %+v", c)
	}
	if !b.closed || m.sources[0].drafts.Get(id) != "" {
		t.Fatalf("after sending: closed=%v draft=%q", b.closed, m.sources[0].drafts.Get(id))
	}
	if got := m.sources[0].people.Match(""); len(got) != 0 {
		t.Fatalf("a comment that mentions nobody left %+v", got)
	}
	if got := len(m.tabs[0].t.Comments); got != before+1 || !strings.Contains(m.notice, "Commented on") {
		t.Fatalf("the open ticket has %d comments, notice %q", got, m.notice)
	}
	// An empty box is ready for the next comment.
	next := eds.box(t)
	if next == b || next.closed || next.cfg.Markdown != "" || next.focused {
		t.Fatalf("the box after sending holds %q (closed=%v focused=%v)", next.cfg.Markdown, next.closed, next.focused)
	}

	// ctrl+enter sends too.
	send(t, m, key('c'))
	next.text = "Released"
	send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl})
	comments = stored(t, m, id).Comments
	if len(comments) != before+2 || comments[len(comments)-1].Body != "Released" {
		t.Fatalf("after ctrl+enter: %d comments, want %d", len(comments), before+2)
	}
}

func TestCommentBoxThatDoesNotOpen(t *testing.T) {
	m, eds := newCommenting(t, 110, 30, Options{})
	eds.err = errors.New("no terminal picture here")
	clickLayer(t, m, layerID(idRow, 0))
	if m.composer != nil || !strings.Contains(m.notice, "no terminal picture here") {
		t.Fatalf("composer=%v notice=%q", m.composer, m.notice)
	}
	// It is not tried again with every message, and the line says why.
	send(t, m, odd{})
	send(t, m, key('r'))
	if eds.tries != 1 {
		t.Fatalf("the editor was tried %d times, want once", eds.tries)
	}
	if out := screen(m); !strings.Contains(out, "did not open: no terminal picture here") {
		t.Fatalf("the box's line does not say why\n%s", out)
	}
	checkFrames(t, m, "ticket with a comment box that did not open")

	eds.err = nil
	send(t, m, key('c'))
	if b := eds.box(t); eds.tries != 2 || !b.focused || !b.started {
		t.Fatalf("tries=%d focused=%v started=%v, want a box with the keyboard", eds.tries, b.focused, b.started)
	}
}

func TestCommentBoxTheTerminalCannotShowIsClosed(t *testing.T) {
	m, eds := newCommenting(t, 110, 30, Options{})
	box := openBox(t, m, eds)
	box.text = "A draft typed before"
	send(t, m, editor.Changed{Box: box})
	// The box of another ticket, closed long ago, changes nothing.
	send(t, m, editor.Unshown{Box: &fakeBox{}, Why: "another box"})
	if m.composer == nil || box.closed {
		t.Fatal("the box was closed for a message about another box")
	}
	send(t, m, editor.Unshown{Box: box, Why: "this pane shows no images"})
	m.settle()
	if m.composer != nil || !box.closed {
		t.Fatalf("composer=%v closed=%v", m.composer, box.closed)
	}
	if out := screen(m); !strings.Contains(out, "did not open: this pane shows no images") {
		t.Fatalf("the box's line does not say why\n%s", out)
	}
	if got := m.sources[0].drafts.Get(m.tabs[0].t.ID); got != "A draft typed before" {
		t.Errorf("the draft is %q", got)
	}
	send(t, m, odd{})
	if eds.tries != 1 {
		t.Fatalf("the editor was tried %d times, want once", eds.tries)
	}
	checkFrames(t, m, "ticket with a comment box the terminal cannot show")
}

func TestCommentBoxOpenedForATicketNoLongerShownIsClosed(t *testing.T) {
	m, eds := newCommenting(t, 110, 30, Options{})
	first := openBox(t, m, eds)
	cmd := m.openComposer(m.sources[0], m.tabs[0].t)
	m.settle()
	if !first.closed {
		t.Fatal("the box before it was left open")
	}
	clickLayer(t, m, layerID(idQueueTab, 0))
	drain(t, m, cmd)
	if b := eds.box(t); b == first || !b.closed || b.started || m.composer != nil {
		t.Fatalf("closed=%v started=%v composer=%v", b.closed, b.started, m.composer)
	}
}

func TestCommentBoxWithADraftOpensTall(t *testing.T) {
	m, eds := newCommenting(t, 110, 40, Options{})
	b := openBox(t, m, eds)
	idle := b.rect.h
	id := m.tabs[m.activeTab].t.ID
	if err := m.sources[0].drafts.Set(id, "left from before"); err != nil {
		t.Fatal(err)
	}
	m.closeComposer(false)
	drain(t, m, m.syncComposer())
	b = eds.box(t)
	if b.cfg.Markdown != "left from before" || b.focused || b.rect.h <= idle {
		t.Fatalf("reopened with draft %q: focused=%v box at %+v, idle was %d rows", b.cfg.Markdown, b.focused, b.rect, idle)
	}
}

func TestOneTicketHasACommentBox(t *testing.T) {
	prof, err := profile.Parse(testProfile)
	if err != nil {
		t.Fatal(err)
	}
	eds := &editors{}
	m := New(one(prof, fake.New(0)), Options{Ticket: "DEMO-104", OpenEditor: eds.open})
	send(t, m, tea.WindowSizeMsg{Width: 110, Height: 31})
	drain(t, m, m.Init())
	b := eds.box(t)
	if b.rect != inside(m) || b.rect.h == 0 {
		t.Fatalf("box at %+v, want %+v", b.rect, inside(m))
	}
	checkFrames(t, m, "one ticket with the comment box")
	// Quitting keeps what was typed.
	b.text = "to finish later"
	_, _ = m.Update(editor.Changed{})
	m.Close()
	if !b.closed || m.sources[0].drafts.Get("DEMO-104") != b.text {
		t.Fatalf("closed=%v draft=%q", b.closed, m.sources[0].drafts.Get("DEMO-104"))
	}
}

func TestCommentKindIsPickedOnTheLine(t *testing.T) {
	m, eds := newCommenting(t, 110, 30, Options{})
	p := m.sources[0].prov.(*fake.Provider)
	b := openBox(t, m, eds)
	id := m.tabs[0].t.ID
	m.View()
	if m.comp.GetLayer(layerID(idCommentKind, 0)) != nil {
		t.Fatal("a provider with no kinds of comment has a kind on the line")
	}

	p.Kinds = []provider.CommentKind{{ID: provider.KindInternal, Name: "internal"}, {ID: provider.KindPublic, Name: "public"}}
	send(t, m, odd{})
	if got := m.commentKind(m.sources[0], id); got != provider.KindInternal {
		t.Fatalf("a new comment is %q, want the first kind", got)
	}

	// A click on a kind picks it and leaves the keyboard in the box.
	send(t, m, key('c'))
	clickLayer(t, m, layerID(idCommentKind, 1))
	if got := m.commentKind(m.sources[0], id); got != provider.KindPublic || !m.composer.writing {
		t.Fatalf("after a click on the second kind: kind=%q writing=%v", got, m.composer.writing)
	}
	// ctrl+k goes to the next kind and is not the editor's.
	n := len(b.got)
	send(t, m, tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if got := m.commentKind(m.sources[0], id); got != provider.KindInternal || len(b.got) != n {
		t.Fatalf("after ctrl+k: kind=%q, the box got %d more messages", got, len(b.got)-n)
	}

	// The comment is posted as the kind picked, and the next starts as the first.
	clickLayer(t, m, layerID(idCommentKind, 1))
	b.text = "For the customer"
	send(t, m, editor.Changed{})
	send(t, m, ctrlS)
	if cs := stored(t, m, id).Comments; cs[len(cs)-1].Kind != "" || cs[len(cs)-1].Body != b.text {
		t.Fatalf("a public comment was stored as %+v", cs[len(cs)-1])
	}
	if got := m.commentKind(m.sources[0], id); got != provider.KindInternal {
		t.Fatalf("after sending, the next comment is %q", got)
	}
	b = eds.box(t)
	b.text = "Between us"
	send(t, m, editor.Changed{})
	clickLayer(t, m, idCommentSend)
	if cs := stored(t, m, id).Comments; cs[len(cs)-1].Kind != provider.KindInternal {
		t.Fatalf("an internal note was stored as %+v", cs[len(cs)-1])
	}
	if !strings.Contains(screen(m), "internal") {
		t.Fatal("the internal note is not marked in the list of comments")
	}
}

// slowBox is a box that takes a while to close, as one does under a
// multiplexer. It closes when gate is closed, and notes that it has.
type slowBox struct {
	*fakeBox
	gate chan struct{}
	note func(string)
}

func (b *slowBox) Close() {
	<-b.gate
	b.fakeBox.Close()
	b.note("closed")
}

func TestClosingTheCommentBoxDoesNotHoldTheInterface(t *testing.T) {
	var mu sync.Mutex
	var order []string
	note := func(what string) {
		mu.Lock()
		defer mu.Unlock()
		order = append(order, what)
	}
	seen := func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(order, ", ")
	}

	m, eds := newCommenting(t, 110, 31, Options{})
	openBox(t, m, eds)
	gate := make(chan struct{})
	m.composer.box = &slowBox{fakeBox: eds.box(t), gate: gate, note: note}
	m.openEditor = func(cfg editor.Config) (editor.Box, error) {
		note("opened")
		return eds.open(cfg)
	}

	// Leaving the ticket returns at once, with the box still closing.
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.composer != nil || m.activeTab != -1 {
		t.Fatalf("composer=%v tab=%d after leaving the ticket", m.composer, m.activeTab)
	}
	if got := seen(); got != "" {
		t.Fatalf("the box closed on the way out: %s", got)
	}

	// The box of the ticket shown next waits for the first to have closed.
	m.activeTab = 0
	_, cmd := m.Update(tea.FocusMsg{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		drain(t, m, cmd)
	}()
	time.Sleep(20 * time.Millisecond)
	if got := seen(); got != "" {
		t.Fatalf("a box opened while the one before it was closing: %s", got)
	}
	close(gate)
	<-done
	if got := seen(); got != "closed, opened" {
		t.Fatalf("order = %q, want the first box closed and then the next opened", got)
	}
}
