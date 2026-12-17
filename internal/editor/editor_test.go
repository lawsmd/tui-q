package editor

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/lawsmd/tui-q/provider"
)

func TestOpenRefusesAFormatItCannotWrite(t *testing.T) {
	if _, err := Open(Config{Format: "html"}); err == nil || !strings.Contains(err.Error(), "html") {
		t.Fatalf("err = %v", err)
	}
}

// TestRealEditor opens the real editor, which starts a browser, so it runs
// only when asked for:
//
//	TQ_EDITOR_TEST=1 go test ./internal/editor
func TestRealEditor(t *testing.T) {
	if os.Getenv("TQ_EDITOR_TEST") == "" {
		t.Skip("set TQ_EDITOR_TEST=1 to open the real editor")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const draft = "Fixed in **1.2**.\n\n- one\n- two"

	md, err := Open(Config{Format: provider.CommentMarkdown, Markdown: draft, Title: "comment on DEMO-101"})
	if err != nil {
		t.Fatal(err)
	}
	if got := md.Text(); got != draft {
		t.Errorf("text = %q", got)
	}
	out, err := md.Export(ctx)
	if err != nil || !strings.Contains(out, "**1.2**") {
		t.Errorf("markdown export = %q, %v", out, err)
	}
	md.Close()
	if msg := md.Changes()(); msg != nil {
		t.Errorf("a closed box reported %#v", msg)
	}

	jira, err := Open(Config{Format: provider.CommentJira, Markdown: draft})
	if err != nil {
		t.Fatal(err)
	}
	defer jira.Close()
	out, err = jira.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Type    string            `json:"type"`
		Content []json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc.Type != "doc" || len(doc.Content) != 2 {
		t.Errorf("jira export = %s (%v)", out, err)
	}
}

// TestRealEditorTakesAPicture puts no picture on the clipboard: it opens a
// draft that names one, and pastes whatever the clipboard holds.
func TestRealEditorTakesAPicture(t *testing.T) {
	if os.Getenv("TQ_EDITOR_TEST") == "" {
		t.Skip("set TQ_EDITOR_TEST=1 to open the real editor")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	asked := make(chan string, 8)
	box, err := Open(Config{
		Format: provider.CommentJira, Markdown: "See:\n![](kept.png)",
		KeepPicture: func(string, []byte) (string, error) { return "pasted.png", nil },
		PictureFile: func(name string) (string, bool) { asked <- name; return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer box.Close()
	select {
	case name := <-asked:
		if name != "kept.png" {
			t.Errorf("asked for %q", name)
		}
	case <-ctx.Done():
		t.Fatal("the picture of the draft was not asked for")
	}
	if out, err := box.Export(ctx); err != nil || !strings.Contains(out, `"id":"kept.png"`) {
		t.Errorf("export = %s, %v", out, err)
	}
	box.Update(tea.PasteMsg{})
	switch msg := box.Changes()().(type) {
	case Changed:
		if !strings.Contains(box.Text(), "![](pasted.png)\n") {
			t.Errorf("text = %q", box.Text())
		}
	case Failed:
		if msg.Op != OpPaste {
			t.Errorf("failed: %+v", msg)
		}
	}
}

func TestMiddleFindsThePieceThatChanged(t *testing.T) {
	for _, c := range []struct {
		name, from, to string
		old, text      string
	}{
		{"one line of several", "a\nb\nc\n", "a\nB\nc\n", "b\n", "B\n"},
		{"a line added at the end of an empty text", "", "new\n", "", "new\n"},
		{"everything", "a\n", "z\n", "a\n", "z\n"},
		{"a line added between two: the lines around it tell where", "a\nb\n", "a\nnew\nb\n", "a\nb\n", "a\nnew\nb\n"},
		{"a line that occurs twice is widened until it occurs once", "x\nsame\ny\nsame\nz\n", "x\nsame\ny\nother\nz\n", "y\nsame\nz\n", "y\nother\nz\n"},
		{"a line removed", "a\nb\nc\n", "a\nc\n", "b\n", ""},
		{"no newline at the end", "a\nb", "a\nc", "b", "c"},
	} {
		old, text, same := middle(c.from, c.to)
		if same || old != c.old || text != c.text {
			t.Errorf("%s: middle(%q, %q) = %q, %q, %v; want %q, %q", c.name, c.from, c.to, old, text, same, c.old, c.text)
		}
		// Replacing the piece gives the new text, and the piece occurs once.
		if c.from != "" && strings.Count(c.from, old) != 1 {
			t.Errorf("%s: %q occurs %d times in %q", c.name, old, strings.Count(c.from, old), c.from)
		}
		if got := strings.Replace(c.from, old, text, 1); c.from != "" && got != c.to {
			t.Errorf("%s: the replacement gives %q", c.name, got)
		}
	}
	if _, _, same := middle("a\n", "a\n"); !same {
		t.Error("the same text twice differs")
	}
}
