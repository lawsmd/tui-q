// Package drafts keeps the comments a user has started and not sent. Each
// is Markdown in a file of its own, stored per machine in the user's
// configuration directory, beside the settings of package prefs. The
// pictures pasted into a draft are in a folder beside it.
package drafts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lawsmd/tui-q/ticket"
)

// Store is the drafts of one site, by ticket ID. A Store with no directory
// keeps them in memory only.
type Store struct {
	dir string
	// held is every draft read or written so far. An empty text says the
	// ticket has none.
	held map[string]string
}

// Dir is the directory for the drafts of a site, named by a hash of key so
// that the name says nothing about the site.
func Dir(key string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tui-q", "drafts", hash(key)), nil
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:6])
}

// Open returns the drafts kept in dir. An empty dir gives drafts that last
// until the program exits.
func Open(dir string) *Store {
	return &Store{dir: dir, held: map[string]string{}}
}

func (s *Store) path(id string) string {
	return filepath.Join(s.dir, hash(id)+".md")
}

// Get returns the draft for a ticket, or an empty text when it has none.
func (s *Store) Get(id string) string {
	if text, ok := s.held[id]; ok {
		return text
	}
	text := ""
	if s.dir != "" {
		if data, err := os.ReadFile(s.path(id)); err == nil {
			text = string(data)
		}
	}
	s.held[id] = text
	return text
}

// Set keeps text as the draft for a ticket. Text that is empty or all
// spaces removes the draft.
func (s *Store) Set(id, text string) error {
	if strings.TrimSpace(text) == "" {
		text = ""
	}
	s.held[id] = text
	if s.dir == "" {
		return nil
	}
	if text == "" {
		if err := os.Remove(s.path(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.path(id), []byte(text), 0o600)
}

// Clear removes the draft for a ticket and its pictures. Set with an empty
// text leaves the pictures, since undo can bring back the text that names
// them.
func (s *Store) Clear(id string) error {
	err := s.Set(id, "")
	if s.dir == "" {
		return err
	}
	return errors.Join(err, os.RemoveAll(s.pictures(id)))
}

// unnamedFor is how long Prune leaves a picture that the draft does not
// name. Another tq may have the draft open and not have saved it yet.
const unnamedFor = 24 * time.Hour

// pictures is the folder of the pictures of a draft.
func (s *Store) pictures(id string) string {
	return filepath.Join(s.dir, hash(id)+"-pictures")
}

// AddPicture keeps a picture pasted into the draft for a ticket and returns
// the name of its file, which the draft shows it by. It may be called from
// any goroutine, as Picture may.
func (s *Store) AddPicture(id, mime string, data []byte) (string, error) {
	ext := ticket.Attachment{MIME: mime}.Ext()
	if ext == "" {
		return "", fmt.Errorf("%q is not a kind of picture tui-q takes", mime)
	}
	if s.dir == "" {
		return "", errors.New("there is no folder to keep pictures in")
	}
	dir := s.pictures(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	base := "image-" + time.Now().Format("20060102-150405")
	for n := 1; ; n++ {
		name := base + ext
		if n > 1 {
			name = fmt.Sprintf("%s-%d%s", base, n, ext)
		}
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		if err = errors.Join(err, f.Close()); err != nil {
			os.Remove(f.Name())
			return "", err
		}
		return name, nil
	}
}

// Picture returns the file of a picture of the draft for a ticket. Any name
// but that of a file AddPicture made gives false.
func (s *Store) Picture(id, name string) (string, bool) {
	if s.dir == "" || name != filepath.Base(name) || !filepath.IsLocal(name) || ticket.ImageType(name) == "" {
		return "", false
	}
	path := filepath.Join(s.pictures(id), name)
	info, err := os.Lstat(path)
	return path, err == nil && info.Mode().IsRegular()
}

// PicturesIn returns the names of the pictures of the draft for a ticket
// that occur in text, in the order they were pasted.
func (s *Store) PicturesIn(id, text string) []string {
	if s.dir == "" {
		return nil
	}
	entries, _ := os.ReadDir(s.pictures(id))
	var out []string
	for _, e := range entries {
		if _, ok := s.Picture(id, e.Name()); ok && strings.Contains(text, e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// Prune removes the pictures that the draft for a ticket no longer names
// and that are more than a day old. It is called as a draft is opened, when
// there is no undo that could bring one back.
func (s *Store) Prune(id string) {
	if s.dir == "" {
		return
	}
	dir, text := s.pictures(id), s.Get(id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && !strings.Contains(text, e.Name()) && time.Since(info.ModTime()) > unnamedFor {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	// This fails for a folder that still holds one.
	os.Remove(dir)
}
