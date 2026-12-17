package jira

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // the kinds of picture whose size is sent
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/lawsmd/tui-q/provider"
)

// The provider takes pictures with a comment.
var _ provider.PictureCommenter = (*Provider)(nil)

// cleanupTimeout bounds the removal of files whose comment was not added.
const cleanupTimeout = 15 * time.Second

// sentPicture is a picture that was attached to an issue.
type sentPicture struct {
	// attachment is the ID the issue lists the file under, and media the ID
	// the media store knows it by, which a document shows it by.
	attachment, media string
	// width and height are in pixels, or zero when they could not be read.
	width, height int
}

// AddPictureComment attaches the pictures to the issue and adds a comment
// that shows them. The document has a media node for each picture, with the
// picture's name as its id.
//
// The files are removed again when the comment is refused. They stay when
// Jira gave no clear answer to it, since the comment may have been added.
func (p *Provider) AddPictureComment(ctx context.Context, report func(string), id, kind, body string, pictures []provider.NewPicture) error {
	var doc map[string]any
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		return errors.New("the comment is not a valid document")
	}
	known := map[string]bool{}
	for _, pic := range pictures {
		known[pic.Name] = true
	}
	for _, name := range mediaNames(doc) {
		if !known[name] {
			return fmt.Errorf("the comment shows %s, which is not a picture pasted into it: take it out or paste it again", name)
		}
	}
	if len(pictures) == 0 {
		report("sending it")
		return p.AddComment(ctx, id, kind, body)
	}

	sent := map[string]sentPicture{}
	remove := func() {
		// The time for the comment may have run out, and the files are to be
		// removed all the same.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer cancel()
		for _, s := range sent {
			_ = p.client.Do(ctx, http.MethodDelete, "/rest/api/3/attachment/"+url.PathEscape(s.attachment), nil, nil)
		}
	}
	for _, pic := range pictures {
		report("attaching " + pic.Name)
		s, err := p.attach(ctx, id, pic)
		if s.attachment != "" {
			sent[pic.Name] = s
		}
		if err != nil {
			remove()
			return fmt.Errorf("%s: %w", pic.Name, err)
		}
	}
	showPictures(doc, sent)
	data, err := json.Marshal(doc)
	if err != nil {
		remove()
		return err
	}
	report("sending it")
	err = p.AddComment(ctx, id, kind, string(data))
	var refused *Error
	if errors.As(err, &refused) && refused.Status >= 400 && refused.Status < 500 {
		report("removing the pictures of the comment Jira refused")
		remove()
	}
	return err
}

// attach adds a picture to the files of an issue and finds its ID in the
// media store. With an error the result names the attachment when there is
// one to remove.
func (p *Provider) attach(ctx context.Context, issue string, pic provider.NewPicture) (sentPicture, error) {
	var out sentPicture
	data, err := os.ReadFile(pic.Path)
	if err != nil {
		return out, err
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		out.width, out.height = cfg.Width, cfg.Height
	}

	var upload bytes.Buffer
	form := multipart.NewWriter(&upload)
	part, err := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {multipart.FileContentDisposition("file", pic.Name)},
		"Content-Type":        {pic.MIME},
	})
	if err != nil {
		return out, err
	}
	// A write to a buffer does not fail.
	_, _ = part.Write(data)
	_ = form.Close()
	resp, err := p.client.Raw(ctx, http.MethodPost, "/rest/api/3/issue/"+url.PathEscape(issue)+"/attachments", http.Header{
		"Accept":       {"application/json"},
		"Content-Type": {form.FormDataContentType()},
		// Jira refuses a form without this header.
		"X-Atlassian-Token": {"no-check"},
	}, &upload)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	var added []struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&added); err != nil {
		return out, fmt.Errorf("the answer to the upload could not be read: %w", err)
	}
	if len(added) != 1 || added[0].ID == "" {
		return out, errors.New("the answer to the upload names no file")
	}
	out.attachment = added[0].ID
	if out.media, err = p.findMedia(ctx, out.attachment); err != nil {
		return out, err
	}
	if out.media == "" {
		return out, errors.New("Jira gave no media ID for the file, so a comment cannot show it")
	}
	return out, nil
}

// mediaNames returns the id of every media node in a document.
func mediaNames(n map[string]any) []string {
	var out []string
	walk(n, func(n map[string]any) {
		if attrs, _ := n["attrs"].(map[string]any); n["type"] == "media" {
			id, _ := attrs["id"].(string)
			out = append(out, id)
		}
	})
	return out
}

// showPictures puts the IDs of the files in the media nodes of a document.
// A picture in a place that takes no media, such as a table, is a link to
// its name, which leads nowhere: the name stays as text.
func showPictures(doc map[string]any, sent map[string]sentPicture) {
	walk(doc, func(n map[string]any) {
		if n["type"] == "media" {
			attrs, _ := n["attrs"].(map[string]any)
			id, _ := attrs["id"].(string)
			s, ok := sent[id]
			if !ok {
				return
			}
			attrs["id"] = s.media
			if alt, _ := attrs["alt"].(string); alt == "" {
				attrs["alt"] = id
			}
			if s.width > 0 && s.height > 0 {
				attrs["width"], attrs["height"] = s.width, s.height
			}
			return
		}
		marks, _ := n["marks"].([]any)
		var keep []any
		for _, m := range marks {
			mark, _ := m.(map[string]any)
			attrs, _ := mark["attrs"].(map[string]any)
			href, _ := attrs["href"].(string)
			if _, ok := sent[strings.TrimSpace(href)]; !ok || mark["type"] != "link" {
				keep = append(keep, m)
			}
		}
		if len(keep) == 0 {
			delete(n, "marks")
		} else {
			n["marks"] = keep
		}
	})
}

// walk calls fn for a node of a document and every node under it.
func walk(n map[string]any, fn func(map[string]any)) {
	fn(n)
	content, _ := n["content"].([]any)
	for _, c := range content {
		if child, ok := c.(map[string]any); ok {
			walk(child, fn)
		}
	}
}
