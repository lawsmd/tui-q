package local

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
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
// the folder of the ticket's own file: ![map](../../pictures/map.png). tq
// keeps the pictures pasted into a comment in the pictures folder of .tq.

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

// The provider takes pictures with a comment.
var _ provider.PictureCommenter = (*Provider)(nil)

// AddPictureComment copies the pictures into the pictures folder of the
// project and adds a comment that names each by its path from the file of
// the ticket. The copies are removed when the comment is not added.
func (p *Provider) AddPictureComment(ctx context.Context, report func(string), id, _, body string, pictures []provider.NewPicture) error {
	report("writing it")
	text := storedBody(body)
	if text == "" {
		return errNoText
	}
	s, _, ok := p.split(id)
	if !ok {
		return fmt.Errorf("%q is not the ID of a local ticket", id)
	}
	var made []string
	err := p.change(ctx, id, func(d *draft) error {
		// A write that starts over finds the pictures copied.
		for _, pic := range pictures[len(made):] {
			path, err := s.keepPicture(pic)
			if err != nil {
				return fmt.Errorf("%s: %w", pic.Name, err)
			}
			made = append(made, path)
		}
		shown := text
		for i, pic := range pictures {
			rel, err := filepath.Rel(d.folder, made[i])
			if err != nil {
				return err
			}
			shown = strings.ReplaceAll(shown, "]("+pic.Name+")", "]("+filepath.ToSlash(rel)+")")
		}
		d.comment(shown)
		return nil
	})
	if err != nil {
		for _, path := range made {
			os.Remove(path)
		}
	}
	return err
}

// keepPicture copies a picture into the pictures folder of the project,
// under its own name or the first free one after it, and returns its path.
func (s *store) keepPicture(pic provider.NewPicture) (string, error) {
	if pic.Name != filepath.Base(pic.Name) || ticket.ImageType(pic.Name) == "" {
		return "", errors.New("not the name of a picture")
	}
	data, err := os.ReadFile(pic.Path)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.path(picturesDir), 0o755); err != nil {
		return "", err
	}
	ext := filepath.Ext(pic.Name)
	base := strings.TrimSuffix(pic.Name, ext)
	for n := 1; ; n++ {
		path := s.path(picturesDir, pic.Name)
		if n > 1 {
			path = s.path(picturesDir, fmt.Sprintf("%s-%d%s", base, n, ext))
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		if err = errors.Join(err, f.Close()); err != nil {
			os.Remove(path)
			return "", err
		}
		return path, nil
	}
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
