package ui

import (
	"errors"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/lawsmd/tui-q/internal/drafts"
	"github.com/lawsmd/tui-q/internal/editor"
	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/provider/fake"
	"github.com/lawsmd/tui-q/ticket"
)

// pasteShot does what the editor does with a pasted picture: it has the
// picture kept, and shows it in the text.
func pasteShot(t *testing.T, m *Model, b *fakeBox, data string) (name, path string) {
	t.Helper()
	name, err := b.cfg.KeepPicture("image/png", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	path, ok := b.cfg.PictureFile(name)
	if !ok {
		t.Fatalf("the box is not given the picture %q it had kept", name)
	}
	b.text += "![](" + name + ")\n"
	send(t, m, editor.Changed{})
	return name, path
}

func TestAPastedPictureIsSentWithTheComment(t *testing.T) {
	m, eds := newCommenting(t, 110, 40, Options{}, Source{Drafts: drafts.Open(t.TempDir())})
	b := openBox(t, m, eds)
	id := m.tabs[0].t.ID
	before := m.tabs[0].t
	clickLayer(t, m, idComment)
	send(t, m, tea.PasteMsg{})
	if p, ok := b.last().(tea.PasteMsg); !ok || p.Content != "" {
		t.Fatalf("the empty paste did not reach the box; it last got %#v", b.last())
	}
	b.text = "See:\n"
	shown, _ := pasteShot(t, m, b, "shown")
	text := b.text
	_, dropped := pasteShot(t, m, b, "taken out again")
	b.text = text
	send(t, m, editor.Changed{})

	// A send that fails keeps the pictures with the draft.
	prov := m.sources[0].prov.(*fake.Provider)
	prov.FailWrites = errors.New("the site said no")
	send(t, m, ctrlS)
	if _, ok := b.cfg.PictureFile(shown); !ok || b.closed {
		t.Fatalf("after a failed send the picture is kept: %v, the box closed: %v", ok, b.closed)
	}
	m.ops.Dismiss()
	prov.FailWrites = nil

	send(t, m, key('c'))
	send(t, m, ctrlS)
	got := m.tabs[0].t
	if len(got.Comments) != len(before.Comments)+1 || len(got.Attachments) != len(before.Attachments)+1 {
		t.Fatalf("%d comments and %d files, want one more of each than %d and %d",
			len(got.Comments), len(got.Attachments), len(before.Comments), len(before.Attachments))
	}
	refs := ticket.Refs(got.Comments[len(got.Comments)-1].Body)
	if len(refs) != 1 || refs[0].Name != shown {
		t.Errorf("the comment shows %+v, want %s", refs, shown)
	}
	for _, name := range []string{shown, dropped} {
		if _, ok := b.cfg.PictureFile(name); ok {
			t.Errorf("%s is kept after the comment was sent", name)
		}
	}
	if _, err := os.Stat(dropped); err == nil {
		t.Error("the picture that was taken out is still on the disk")
	}
	if got := m.sources[0].drafts.Get(id); got != "" {
		t.Errorf("the draft after sending is %q", got)
	}
}

func TestDiscardingACommentRemovesItsPictures(t *testing.T) {
	m, eds := newCommenting(t, 110, 40, Options{}, Source{Drafts: drafts.Open(t.TempDir())})
	b := openBox(t, m, eds)
	clickLayer(t, m, idComment)
	_, path := pasteShot(t, m, b, "shown")
	clickLayer(t, m, idCommentDiscard)
	if _, err := os.Stat(path); err == nil {
		t.Error("the picture of a discarded comment is still on the disk")
	}
}

func TestAPictureThatCannotBePastedIsANotice(t *testing.T) {
	m, eds := newCommenting(t, 110, 40, Options{})
	b := openBox(t, m, eds)
	send(t, m, editor.Failed{Box: b, Op: editor.OpPaste, Err: errors.New("there is no image on the clipboard")})
	if m.notice != "Nothing was pasted: there is no image on the clipboard" {
		t.Errorf("notice = %q", m.notice)
	}
	// The next paste clears it.
	clickLayer(t, m, idComment)
	for _, msg := range []tea.Msg{tea.PasteMsg{}, tea.KeyPressMsg{Code: 'v', Mod: tea.ModAlt}} {
		m.notice = "Nothing was pasted"
		send(t, m, msg)
		if m.notice != "" {
			t.Errorf("after %#v the notice is %q", msg, m.notice)
		}
	}
}

func TestAPlatformThatTakesNoPicturesSaysSo(t *testing.T) {
	prof, err := profile.Parse(testProfile)
	if err != nil {
		t.Fatal(err)
	}
	eds := &editors{}
	// The wrapper has the methods of a Commenter and no more.
	f := fake.New(0)
	prov := struct {
		provider.Provider
		textOnly
	}{f, textOnly{f}}
	m := New(one(prof, prov), Options{OpenEditor: eds.open})
	send(t, m, tea.WindowSizeMsg{Width: 110, Height: 40})
	drain(t, m, m.Init())
	b := openBox(t, m, eds)
	if b.cfg.KeepPicture != nil || b.cfg.PictureFile != nil {
		t.Error("the box is told to keep pictures")
	}
	clickLayer(t, m, idComment)
	for _, msg := range []tea.Msg{tea.PasteMsg{}, tea.KeyPressMsg{Code: 'v', Mod: tea.ModAlt}} {
		m.notice = ""
		n := len(b.got)
		send(t, m, msg)
		if len(b.got) != n || !strings.Contains(m.notice, "takes text only") {
			t.Errorf("%#v: the box got %#v, notice %q", msg, b.got[n:], m.notice)
		}
	}
	b.text = "words"
	send(t, m, ctrlS)
	if !strings.Contains(m.notice, "Commented on") {
		t.Errorf("a comment with no picture: notice %q", m.notice)
	}
}

// textOnly adds comments and takes no picture with one.
type textOnly struct{ provider.Commenter }
