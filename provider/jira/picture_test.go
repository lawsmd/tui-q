package jira

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lawsmd/tui-q/provider"
)

const shotMedia = "0a1b2c3d-1111-2222-3333-444455556666"

// uploads is a site that takes files and answers a comment with a status.
type uploads struct {
	requests []string
	comment  string
	status   int
	noMedia  bool
}

func (u *uploads) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u.requests = append(u.requests, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/rest/api/3"))
	switch {
	case strings.HasSuffix(r.URL.Path, "/attachments"):
		f, head, err := r.FormFile("file")
		if err != nil || r.Header.Get("X-Atlassian-Token") != "no-check" || r.ContentLength <= 0 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if _, err := png.Decode(f); err != nil || head.Header.Get("Content-Type") != "image/png" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		io.WriteString(w, `[{"id":"10001","filename":"`+head.Filename+`"}]`)
	case strings.Contains(r.URL.Path, "/attachment/content/"):
		if u.noMedia {
			io.WriteString(w, "the file itself")
			return
		}
		http.Redirect(w, r, "/file/"+shotMedia+"/binary", http.StatusSeeOther)
	case strings.HasSuffix(r.URL.Path, "/comment"):
		body, _ := io.ReadAll(r.Body)
		u.comment = string(body)
		w.WriteHeader(u.status)
		io.WriteString(w, `{}`)
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// shot is a picture three pixels wide and two high, in a file.
func shot(t *testing.T) provider.NewPicture {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "kept")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return provider.NewPicture{Name: "shot.png", MIME: "image/png", Path: path}
}

const shotDoc = `{"version":1,"type":"doc","content":[
	{"type":"paragraph","content":[{"type":"text","text":"See"},{"type":"text","text":"shot.png","marks":[{"type":"link","attrs":{"href":"shot.png"}}]}]},
	{"type":"mediaSingle","attrs":{"layout":"center"},"content":[{"type":"media","attrs":{"type":"file","id":"shot.png","collection":""}}]}]}`

func TestPictureCommentAttachesThenShowsTheFile(t *testing.T) {
	u := &uploads{status: http.StatusCreated}
	srv := httptest.NewServer(u)
	defer srv.Close()
	p := NewProvider(NewClient(srv.URL, "sam@example.com", "token"), nil)

	var steps []string
	err := p.AddPictureComment(context.Background(), func(s string) { steps = append(steps, s) },
		"DEMO-7", provider.KindInternal, shotDoc, []provider.NewPicture{shot(t)})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /issue/DEMO-7/attachments", "GET /attachment/content/10001", "POST /issue/DEMO-7/comment"}
	if !slices.Equal(u.requests, want) {
		t.Errorf("requests %v, want %v", u.requests, want)
	}
	if !slices.Equal(steps, []string{"attaching shot.png", "sending it"}) {
		t.Errorf("steps %v", steps)
	}
	var sent struct {
		Body struct {
			Content []struct {
				Content []map[string]any `json:"content"`
			} `json:"content"`
		} `json:"body"`
		Properties []any `json:"properties"`
	}
	if err := json.Unmarshal([]byte(u.comment), &sent); err != nil || len(sent.Properties) != 1 {
		t.Fatalf("%v in %s", err, u.comment)
	}
	attrs := sent.Body.Content[1].Content[0]["attrs"].(map[string]any)
	if attrs["id"] != shotMedia || attrs["collection"] != "" || attrs["alt"] != "shot.png" || attrs["width"] != 3.0 || attrs["height"] != 2.0 {
		t.Errorf("the media node has %v", attrs)
	}
	if strings.Contains(u.comment, "href") {
		t.Errorf("a link to the name of the file was sent: %s", u.comment)
	}
}

func TestPicturesOfACommentNotAddedAreRemoved(t *testing.T) {
	const gone = "DELETE /attachment/10001"
	for _, c := range []struct {
		name    string
		status  int
		noMedia bool
		removed bool
	}{
		{"refused", http.StatusBadRequest, false, true},
		{"no clear answer", http.StatusBadGateway, false, false},
		{"no media ID", http.StatusCreated, true, true},
	} {
		u := &uploads{status: c.status, noMedia: c.noMedia}
		srv := httptest.NewServer(u)
		p := NewProvider(NewClient(srv.URL, "sam@example.com", "token"), nil)
		err := p.AddPictureComment(context.Background(), func(string) {}, "DEMO-7", "", shotDoc, []provider.NewPicture{shot(t)})
		srv.Close()
		if err == nil {
			t.Errorf("%s: no error", c.name)
		}
		if slices.Contains(u.requests, gone) != c.removed {
			t.Errorf("%s: requests %v, want the file removed: %v", c.name, u.requests, c.removed)
		}
		if c.noMedia && u.comment != "" {
			t.Errorf("%s: a comment was sent", c.name)
		}
	}
}

func TestPictureCommentRefusesAPictureItWasNotGiven(t *testing.T) {
	u := &uploads{status: http.StatusCreated}
	srv := httptest.NewServer(u)
	defer srv.Close()
	p := NewProvider(NewClient(srv.URL, "sam@example.com", "token"), nil)
	err := p.AddPictureComment(context.Background(), func(string) {}, "DEMO-7", "", shotDoc, nil)
	if err == nil || !strings.Contains(err.Error(), "shot.png") || len(u.requests) != 0 {
		t.Errorf("err %v, requests %v", err, u.requests)
	}
	// A comment with no picture is sent as it is.
	doc := `{"type":"doc","version":1,"content":[]}`
	if err := p.AddPictureComment(context.Background(), func(string) {}, "DEMO-7", "", doc, nil); err != nil || u.comment != `{"body":`+doc+`}` {
		t.Errorf("sent %s, %v", u.comment, err)
	}
}
