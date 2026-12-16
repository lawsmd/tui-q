package local

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/ticket"
)

// A ticket shows a picture by naming its file in Markdown, with a path from
// the folder of the ticket's own file: ![map](../../pictures/map.png).

// picturePattern finds a picture in Markdown: its path, bare or between
// angle brackets, and a title that is not used.
var picturePattern = regexp.MustCompile(`!\[[^\]\n]*\]\((?:<([^>\n]+)>|([^()\s<>]+))(?:\s+"[^"\n]*")?\)`)

// The provider reads the pictures its tickets name.
var _ provider.AttachmentReader = (*Provider)(nil)

// addPictures adds to files the pictures that text names and that are on
// the disk. folder is where relative paths start.
func addPictures(files []ticket.Attachment, text, folder string) []ticket.Attachment {
	for _, m := range picturePattern.FindAllStringSubmatch(text, -1) {
		shown := m[0]
		if slices.ContainsFunc(files, func(a ticket.Attachment) bool { return a.InText == shown }) {
			continue
		}
		path := m[1]
		if path == "" {
			path = m[2]
			if plain, err := url.PathUnescape(path); err == nil {
				path = plain
			}
		}
		if strings.Contains(path, "://") {
			continue
		}
		path = filepath.FromSlash(path)
		if !filepath.IsAbs(path) {
			path = filepath.Join(folder, path)
		}
		mime := ticket.ImageType(path)
		info, err := os.Stat(path)
		if mime == "" || err != nil || !info.Mode().IsRegular() {
			continue
		}
		// The interface keeps what it reads by ID, so the time the file
		// changed is part of it: a new picture under an old name is read.
		id := fmt.Sprintf("%d|%s", info.ModTime().UnixNano(), path)
		files = append(files, ticket.Attachment{
			ID:     base64.RawURLEncoding.EncodeToString([]byte(id)),
			Name:   filepath.Base(path),
			MIME:   mime,
			Size:   info.Size(),
			InText: shown,
		})
	}
	return files
}

// ReadAttachment opens the file of a picture.
func (p *Provider) ReadAttachment(ctx context.Context, a ticket.Attachment) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id, err := base64.RawURLEncoding.DecodeString(a.ID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", a.Name, err)
	}
	_, path, ok := strings.Cut(string(id), "|")
	if !ok || ticket.ImageType(path) == "" {
		return nil, errors.New(a.Name + " is not a picture of a local ticket")
	}
	return os.Open(path)
}
