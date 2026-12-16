package local

import (
	"io"
	"strings"
	"testing"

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
