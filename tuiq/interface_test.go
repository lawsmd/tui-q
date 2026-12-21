package tuiq

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/lawsmd/tui-q/internal/editor"
	"github.com/lawsmd/tui-q/internal/ui"
)

// paper stands in for the editor of a description.
type paper struct {
	cfg  editor.Config
	text string
	set  []string
	shut bool
}

func (p *paper) Init() tea.Cmd                  { return nil }
func (p *paper) Update(tea.Msg) tea.Cmd         { return nil }
func (p *paper) SetRect(x, y, w, h int) tea.Cmd { return nil }
func (p *paper) Cover(bool) tea.Cmd             { return nil }
func (p *paper) Contains(x, y int) bool         { return false }
func (p *paper) Focus(bool)                     {}
func (p *paper) Text() string                   { return p.text }
func (p *paper) Background() string             { return "" }
func (p *paper) Changes() tea.Cmd               { return nil }
func (p *paper) Close()                         { p.shut = true }
func (p *paper) SetText(_ context.Context, text string) error {
	p.text, p.set = text, append(p.set, text)
	return nil
}
func (p *paper) Export(context.Context) (string, error) { return p.text, nil }

// loop runs an interface as the program would, one command at a time.
type loop struct {
	m     *ui.Model
	queue []tea.Cmd
}

func (l *loop) give(msg tea.Msg) {
	_, cmd := l.m.Update(msg)
	l.queue = append(l.queue, cmd)
}

// until runs the commands that are waiting, and the ones they lead to,
// until done reports true. The check for changes made outside the
// interface comes round for ever, so the commands never run out: the test
// fails when done is still false after a few seconds.
func (l *loop) until(t *testing.T, done func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !done(); {
		if len(l.queue) == 0 || time.Now().After(end) {
			t.Fatalf("the interface did not get there\n%s", ansi.Strip(l.m.View().Content))
		}
		cmd := l.queue[0]
		l.queue = l.queue[1:]
		if cmd == nil {
			continue
		}
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			l.queue = append(l.queue, msg...)
		default:
			// The ticks that draw a spinner or a cursor lead nowhere.
			if name := fmt.Sprintf("%T", msg); strings.Contains(name, "cursor.") || strings.Contains(name, "spinner.") {
				continue
			}
			l.give(msg)
		}
	}
}

// TestLocalTicketInTheInterface takes a local ticket through the interface
// as the program builds it: the description is opened in the editor, what
// is typed is written to the file, and what another program writes to the
// file is given to the editor.
func TestLocalTicketInTheInterface(t *testing.T) {
	home(t)
	dir := project(t, "notes")
	name := newIn(t, dir, "Write the notes", "--body", "As first written.")
	newIn(t, dir, "Another ticket", "--body", "Left alone.")
	src, err := localSource(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := src.connect(); err != nil {
		t.Fatal(err)
	}
	src.keep()

	var boxes []*paper
	m := ui.New([]ui.Source{src.Source}, ui.Options{
		Ticket: name,
		Poll:   5 * time.Millisecond,
		OpenEditor: func(cfg editor.Config) (editor.Box, error) {
			p := &paper{cfg: cfg, text: cfg.Markdown}
			boxes = append(boxes, p)
			return p, nil
		},
	})
	run := &loop{m: m, queue: []tea.Cmd{m.Init()}}
	run.give(tea.WindowSizeMsg{Width: 130, Height: 40})
	run.until(t, func() bool { return len(boxes) > 0 })
	box := boxes[0]
	if box.cfg.Title != "body of NOTES-1" || box.cfg.Markdown != "As first written." || box.cfg.Meta["ticket"] != name {
		t.Fatalf("the editor was opened as %q on %q, for %v", box.cfg.Title, box.cfg.Markdown, box.cfg.Meta)
	}
	screen := ansi.Strip(m.View().Content)
	for _, want := range []string{"NOTES-1", "Write the notes", "Description", "Comments (0)", "Priority", "open file"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q\n%s", want, screen)
		}
	}

	list := filepath.Join(dir, storeFolder, "tickets.toml")
	file := func() string {
		t.Helper()
		data, err := os.ReadFile(list)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	box.text = "Typed in the editor.\n\nWith a second paragraph."
	run.give(editor.Changed{Box: box, Origin: editor.OriginUser})
	run.until(t, func() bool { return strings.Contains(file(), "With a second paragraph.") })
	if got := file(); strings.Contains(got, "As first written.") || !strings.Contains(got, "Left alone.") {
		t.Fatalf("after the write the file holds:\n%s", got)
	}

	// Another program changes the description in the file.
	changed := strings.Replace(file(), "Typed in the editor.", "Written by an agent, at more length.", 1)
	if err := os.WriteFile(list, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	run.until(t, func() bool { return len(box.set) > 0 })
	if got := box.set[0]; got != "Written by an agent, at more length.\n\nWith a second paragraph." {
		t.Fatalf("the editor was given %q", got)
	}
	if len(boxes) != 1 || box.shut {
		t.Errorf("%d editors were opened, and the first is closed: %v", len(boxes), box.shut)
	}

	// Typed just before the program ends.
	box.text = "The last words."
	m.Update(editor.Changed{Box: box, Origin: editor.OriginUser})
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if got := file(); !strings.Contains(got, "The last words.") || strings.Contains(got, "Written by an agent") {
		t.Fatalf("after the program ended the file holds:\n%s", got)
	}
	if !box.shut {
		t.Error("the editor was left open")
	}
}
