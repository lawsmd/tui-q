// Package editor is the box a comment is written in, and the one the
// description of a ticket is edited in. It wraps the slate editor
// (github.com/lawsmd/slate), which draws a rich-text editor as an image
// over a rectangle of the terminal, and is the only package that imports
// it. The interface holds a Box, so its tests run with a stand-in and need
// no browser.
package editor

import (
	"context"
	"fmt"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/lawsmd/slate"
	"github.com/lawsmd/slate/bubble"
	"github.com/lawsmd/slate/obsidian"

	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/ticket"
)

// Markdown is the Format of a text that is kept as Markdown, such as the
// description of a ticket that is a file.
const Markdown = provider.CommentMarkdown

// Who made a change, in Changed.Origin. Any other value is the name of
// another program, which changed the text through slate's link.
const (
	// OriginUser is the keyboard and the mouse.
	OriginUser = "user"
	// OriginFile is SetText: the text changed where it is kept.
	OriginFile = "file"
)

// Config describes the box that Open makes.
type Config struct {
	// Format is the form Export gives the text in: one of the provider's
	// Comment constants, or Markdown.
	Format string
	// Markdown is the text the box starts with, such as a draft.
	Markdown string
	// Title and Meta say what the text is to another program that reads
	// it through slate's link, such as "comment on DEMO-104".
	Title string
	Meta  map[string]string
	// Mentions finds the users offered after "@". Nil turns that off.
	Mentions func(ctx context.Context, query string) ([]ticket.User, error)
	// KeepPicture keeps a picture the user pastes and returns the name the
	// text has for it. The editor calls it from a goroutine of its own. Nil
	// turns the pasting of pictures off.
	KeepPicture func(mime string, data []byte) (name string, err error)
	// PictureFile returns the file of a picture the text names, or false for
	// a name that is none of the pictures kept. Another program can write
	// any name into the text.
	PictureFile func(name string) (path string, ok bool)
	// Background is the colour the box is drawn on, as "#rrggbb". Empty
	// means the terminal's own.
	Background string
}

// OpPaste is the Op of Failed when a picture could not be pasted, as when
// the clipboard holds none.
const OpPaste = "PasteImage"

// Changed is the message Changes gives when the text of a box changed.
type Changed struct {
	Box Box
	// Origin is who made the change: OriginUser, OriginFile, or the name
	// of another program.
	Origin string
}

// Failed is the message Changes gives when the editor of a box could not
// carry out the call named by Op.
type Failed struct {
	Box Box
	Op  string
	Err error
}

// Unshown is the message Update gives, once, for a box the terminal cannot
// show: the terminal, or the pane of a multiplexer, reports that it shows
// no image the editor can draw. Why says so in words for the user. The
// model closes the box and shows the text another way.
type Unshown struct {
	Box Box
	Why string
}

// Box is an open editor. The model that holds it decides where it is, which
// keys and mouse events it gets, and when its text is saved or sent.
type Box interface {
	// Init starts the box. Its command is returned from the model's Update.
	Init() tea.Cmd
	// Update takes every message the model does not use itself, including
	// ones the model does not know: the box's own messages arrive that way.
	Update(tea.Msg) tea.Cmd
	// SetRect places the box at a cell of the window, counted from 0. The
	// model draws nothing else in those cells.
	SetRect(x, y, w, h int) tea.Cmd
	// Cover stops the box drawing while the model shows something over it.
	Cover(on bool) tea.Cmd
	// Contains reports whether a cell of the window is inside the box.
	Contains(x, y int) bool
	// Focus shows or hides the cursor.
	Focus(on bool)
	// Text is the Markdown as the editor last reported it. It does not
	// wait, so a key pressed a moment ago may be missing from it.
	Text() string
	// SetText makes the text markdown, as another writer than the user
	// would: the change is one step of undo, and the cursor keeps its
	// place in the text around it. The change is reported as a Changed
	// with OriginFile.
	SetText(ctx context.Context, markdown string) error
	// Background is the colour behind the text, as "#rrggbb", or "" while
	// it is not known. The model draws the cells of the box in it.
	Background() string
	// Export returns the text in the Format of the Config.
	Export(ctx context.Context) (string, error)
	// Changes waits for the next thing the editor reports and returns it
	// as a Changed or a Failed that names the box. It returns nil once
	// the box is closed.
	Changes() tea.Cmd
	// Close removes the box. The text is lost unless the model kept it.
	Close()
}

// Warm starts the browser behind the editor ahead of the first Open, which
// then takes no time to speak of.
func Warm() { slate.Warm() }

// Shutdown stops what Warm started.
func Shutdown() { _ = slate.Shutdown() }

// Open makes a box for the terminal the program runs in. It fails where
// the terminal cannot show the image, and for a format the editor cannot
// write.
func Open(cfg Config) (Box, error) {
	switch cfg.Format {
	case Markdown, provider.CommentJira:
	default:
		return nil, fmt.Errorf("the editor cannot write the %q format", cfg.Format)
	}
	opts := slate.Options{Target: cfg.Format, Markdown: cfg.Markdown, Theme: slate.Theme{Background: cfg.Background}}
	if find := cfg.Mentions; find != nil {
		opts.Mentions = func(ctx context.Context, query string) ([]slate.Mention, error) {
			users, err := find(ctx, query)
			out := make([]slate.Mention, len(users))
			for i, u := range users {
				out[i] = slate.Mention{ID: u.ID, Name: u.Name}
			}
			return out, err
		}
	}
	if keep := cfg.KeepPicture; keep != nil {
		opts.StoreImage = func(_ context.Context, mime string, data []byte) (string, error) { return keep(mime, data) }
	}
	if file := cfg.PictureFile; file != nil {
		opts.Assets = func(_ context.Context, name string, maxWidth int) (string, []byte, error) {
			path, ok := file(name)
			if !ok {
				return "", nil, fmt.Errorf("there is no picture %q", name)
			}
			return obsidian.Picture(path, maxWidth)
		}
	}
	m, err := bubble.Open(bubble.Config{Options: opts, Title: cfg.Title, Meta: cfg.Meta})
	if err != nil {
		return nil, err
	}
	return &box{m: m, format: cfg.Format, done: make(chan struct{})}, nil
}

// box is a slate block.
type box struct {
	m      *bubble.Model
	format string
	done   chan struct{}
	once   sync.Once
	// unshown says the model has been told that the terminal cannot show
	// the box.
	unshown bool
}

func (b *box) Init() tea.Cmd { return b.m.Init() }

func (b *box) Update(msg tea.Msg) tea.Cmd {
	cmd := b.m.Update(msg)
	if why := b.m.Notice(); why != "" && !b.unshown {
		b.unshown = true
		return tea.Batch(cmd, func() tea.Msg { return Unshown{Box: b, Why: why} })
	}
	return cmd
}

func (b *box) SetRect(x, y, w, h int) tea.Cmd { return b.m.SetRect(x, y, w, h) }
func (b *box) Background() string             { return b.m.Background() }
func (b *box) Cover(on bool) tea.Cmd          { return b.m.Cover(on) }
func (b *box) Contains(x, y int) bool         { return b.m.Contains(x, y) }
func (b *box) Focus(on bool)                  { b.m.Editor().Focus(on) }

func (b *box) Text() string {
	text, _ := b.m.Editor().Text()
	return text
}

func (b *box) SetText(ctx context.Context, markdown string) error {
	ed := b.m.Editor()
	now, err := ed.Markdown(ctx)
	if err != nil {
		return err
	}
	old, text, same := middle(now, markdown)
	if same {
		return nil
	}
	if _, err := ed.Edit(ctx, slate.Edit{Old: old, New: text}, OriginFile); err != nil {
		return fmt.Errorf("the text could not be changed in place: %w", err)
	}
	return nil
}

// middle finds the lines that differ between two texts: old is the piece
// of from to replace with text to get to. The piece is made of whole
// lines, and it is widened by the lines around it until it occurs once in
// from, as the editor asks of a piece it is to replace. same says the
// texts do not differ.
func middle(from, to string) (old, text string, same bool) {
	if from == to {
		return "", "", true
	}
	a, b := strings.SplitAfter(from, "\n"), strings.SplitAfter(to, "\n")
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	for {
		old = strings.Join(a[head:len(a)-tail], "")
		text = strings.Join(b[head:len(b)-tail], "")
		if head == 0 && tail == 0 || old != "" && strings.Count(from, old) == 1 {
			return old, text, false
		}
		head, tail = max(head-1, 0), max(tail-1, 0)
	}
}

func (b *box) Export(ctx context.Context) (string, error) {
	out, err := b.m.Editor().Export(ctx, b.format)
	return out.Body, err
}

func (b *box) Changes() tea.Cmd {
	events := b.m.Editor().Events()
	return func() tea.Msg {
		for {
			select {
			case ev, ok := <-events:
				if !ok {
					return nil
				}
				switch ev := ev.(type) {
				case slate.Changed:
					return Changed{Box: b, Origin: ev.Origin}
				case slate.Failed:
					return Failed{Box: b, Op: ev.Op, Err: ev.Err}
				}
				// The editor restarted its page and kept the text.
			case <-b.done:
				return nil
			}
		}
	}
}

func (b *box) Close() {
	b.once.Do(func() {
		close(b.done)
		b.m.Close()
	})
}
