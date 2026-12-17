package local

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/ticket"
)

func TestPicturesATicketNames(t *testing.T) {
	body := "Look.\n\n![map](../../shown/the%20map.png)\n\n![far](https://example.com/far.png) ![gone](gone.png) ![notes](../config.toml)\n"
	dir := folder(t, "demo", map[string]string{
		"config.toml":       "prefix = \"DEMO\"\n",
		"tickets/DEMO-1.md": "+++\ntitle = \"x\"\n\n[[comment]]\nat = 2026-03-02T10:30:00Z\nbody = \"![again](<../../shown/the map.png>)\"\n+++\n\n" + body,
	})
	put(t, dir, "../shown/the map.png", "png")
	p := open(dir)
	got := load(t, p, "demo/DEMO-1")

	if len(got.Attachments) != 2 || !got.Attachments[0].Image() || got.Attachments[0].Name != "the map.png" {
		t.Fatalf("attachments = %+v", got.Attachments)
	}
	if strings.TrimSpace(got.Body) != strings.TrimSpace(body) {
		t.Errorf("the body is not as the file has it: %q", got.Body)
	}
	if refs := ticket.Refs(ticket.NameFiles(got.Body, got.Attachments)); len(refs) != 1 || refs[0].ID != got.Attachments[0].ID {
		t.Errorf("refs in the body = %+v", refs)
	}
	if refs := ticket.Refs(got.Comments[0].Body); len(refs) != 1 {
		t.Errorf("refs in the comment = %+v", refs)
	}
	r, err := p.ReadAttachment(ctx, got.Attachments[0])
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if data, _ := io.ReadAll(r); string(data) != "png" {
		t.Errorf("read %q", data)
	}
}

func TestPicturesOfACommentAreCopiedIntoTheProject(t *testing.T) {
	from := filepath.Join(t.TempDir(), "draft.png")
	if err := os.WriteFile(from, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	pics := []provider.NewPicture{{Name: "shot.png", MIME: "image/png", Path: from}}
	dir := folder(t, "demo", map[string]string{
		listFile:            "[[ticket]]\nkey = \"DEMO-1\"\ntitle = \"One\"\n",
		"tickets/DEMO-2.md": "+++\ntitle = \"Two\"\n+++\n",
		// A picture that is there already keeps its file.
		"pictures/shot.png": "old",
	})
	p := open(dir)
	for id, want := range map[string]string{
		"demo/DEMO-1": "See:\n![](pictures/shot",
		"demo/DEMO-2": "See:\n![](../pictures/shot",
	} {
		if err := p.AddPictureComment(ctx, func(string) {}, id, "", "See:\n![](shot.png)", pics); err != nil {
			t.Fatal(err)
		}
		snap := p.stores[0].load().find(strings.TrimPrefix(id, "demo/"))
		if got := snap.comments[0].Body; !strings.HasPrefix(got, want) {
			t.Errorf("%s: the file has %q, want %q", id, got, want)
		}
		got := load(t, p, id)
		if len(got.Attachments) != 1 || len(ticket.Refs(got.Comments[0].Body)) != 1 {
			t.Fatalf("%s: attachments %+v in %q", id, got.Attachments, got.Comments[0].Body)
		}
		r, err := p.ReadAttachment(ctx, got.Attachments[0])
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(r)
		r.Close()
		if string(data) != "new" {
			t.Errorf("%s shows %q", id, data)
		}
	}
	if got := get(t, dir, "pictures/shot.png"); got != "old" {
		t.Errorf("the picture that was there holds %q", got)
	}

	// A comment that is not written leaves no picture behind.
	before, _ := os.ReadDir(filepath.Join(dir, storeDir, picturesDir))
	if err := p.AddPictureComment(ctx, func(string) {}, "demo/DEMO-9", "", "![](shot.png)", pics); err == nil {
		t.Error("a comment was added to a ticket that is not there")
	}
	p.beforeWrite = func(path string) {
		when := time.Now().Add(time.Hour)
		for range 2 { // another program writes to the file each time
			when = when.Add(time.Duration(time.Now().UnixNano() % 1e9))
			_ = os.Chtimes(path, when, when)
		}
	}
	if err := p.AddPictureComment(ctx, func(string) {}, "demo/DEMO-1", "", "![](shot.png)", pics); err == nil {
		t.Error("a comment was written over another program's change")
	}
	after, _ := os.ReadDir(filepath.Join(dir, storeDir, picturesDir))
	if len(after) != len(before) {
		t.Errorf("%d pictures after comments that were not added, want %d", len(after), len(before))
	}
}
