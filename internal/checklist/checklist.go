// Package checklist keeps the items of a checklist queue in a JSON file on
// this machine. The items belong to no platform. The file can live in a
// folder that another program syncs, so every change reads the file again,
// makes the change and writes the whole file back.
package checklist

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Orders of the items in a bucket.
const (
	// ByCreated puts the item added first at the top.
	ByCreated = "created"
	// ByUpdated puts the item changed last at the top.
	ByUpdated = "updated"
)

// List is the whole file: the buckets from top to bottom.
type List struct {
	Buckets []Bucket `json:"buckets"`
}

// Bucket is a titled group of items.
type Bucket struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ShowDone draws the items that are checked off under the open ones.
	ShowDone bool `json:"showDone,omitempty"`
	// Sort is ByCreated or ByUpdated. Empty means ByCreated.
	Sort  string `json:"sort,omitempty"`
	Items []Item `json:"items"`
}

// Item is one line of a checklist.
type Item struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done,omitempty"`
	// Created is when the item was added, and Updated when its title, its
	// attributes, its bucket or its check mark last changed.
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	// DoneAt is when the item was checked off, or zero while it is open.
	DoneAt time.Time `json:"doneAt,omitzero"`
	// Notes are lines of text under the item, drawn as a bulleted list.
	Notes []string `json:"notes,omitempty"`
	// Attrs holds further values of the item by name, such as a priority.
	Attrs map[string]string `json:"attrs,omitempty"`
}

// Open counts the items of the bucket not yet checked off.
func (b *Bucket) Open() int {
	n := 0
	for _, it := range b.Items {
		if !it.Done {
			n++
		}
	}
	return n
}

// Order is the bucket's Sort, with ByCreated for an empty or unknown one.
func (b *Bucket) Order() string {
	if b.Sort == ByUpdated {
		return ByUpdated
	}
	return ByCreated
}

// Shown returns the items drawn for the bucket: the open ones, then the
// ones checked off when ShowDone is set, each group in the bucket's order.
func (b *Bucket) Shown() []Item {
	var open, done []Item
	for _, it := range b.Items {
		if it.Done {
			done = append(done, it)
		} else {
			open = append(open, it)
		}
	}
	by := func(x, y Item) int { return x.Created.Compare(y.Created) }
	if b.Order() == ByUpdated {
		by = func(x, y Item) int { return y.Updated.Compare(x.Updated) }
	}
	slices.SortStableFunc(open, by)
	if !b.ShowDone {
		return open
	}
	slices.SortStableFunc(done, by)
	return append(open, done...)
}

// Open counts the items of the list not yet checked off.
func (l *List) Open() int {
	n := 0
	for i := range l.Buckets {
		n += l.Buckets[i].Open()
	}
	return n
}

// Bucket returns the bucket with the ID, or nil.
func (l *List) Bucket(id string) *Bucket {
	for i := range l.Buckets {
		if l.Buckets[i].ID == id {
			return &l.Buckets[i]
		}
	}
	return nil
}

// Item returns the item with the ID and the bucket that holds it, or nils.
func (l *List) Item(id string) (*Bucket, *Item) {
	for i := range l.Buckets {
		b := &l.Buckets[i]
		for j := range b.Items {
			if b.Items[j].ID == id {
				return b, &b.Items[j]
			}
		}
	}
	return nil, nil
}

// ErrGone is returned for a bucket or item that is no longer in the file,
// as happens when another copy of the file removed it.
var ErrGone = errors.New("no longer in the checklist")

// AddBucket adds a bucket at the bottom and returns its ID.
func (l *List) AddBucket(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("a bucket needs a name")
	}
	id := newID()
	l.Buckets = append(l.Buckets, Bucket{ID: id, Name: name, Sort: ByCreated})
	return id, nil
}

// RenameBucket changes the name of a bucket.
func (l *List) RenameBucket(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("a bucket needs a name")
	}
	b := l.Bucket(id)
	if b == nil {
		return ErrGone
	}
	b.Name = name
	return nil
}

// DeleteBucket removes a bucket and its items.
func (l *List) DeleteBucket(id string) error {
	i := slices.IndexFunc(l.Buckets, func(b Bucket) bool { return b.ID == id })
	if i < 0 {
		return ErrGone
	}
	l.Buckets = slices.Delete(l.Buckets, i, i+1)
	return nil
}

// MoveBucket moves a bucket by places up (negative) or down, as far as the
// ends of the list allow.
func (l *List) MoveBucket(id string, by int) error {
	i := slices.IndexFunc(l.Buckets, func(b Bucket) bool { return b.ID == id })
	if i < 0 {
		return ErrGone
	}
	to := min(max(i+by, 0), len(l.Buckets)-1)
	b := l.Buckets[i]
	l.Buckets = slices.Insert(slices.Delete(l.Buckets, i, i+1), to, b)
	return nil
}

// SetShowDone says whether a bucket draws the items checked off.
func (l *List) SetShowDone(id string, show bool) error {
	b := l.Bucket(id)
	if b == nil {
		return ErrGone
	}
	b.ShowDone = show
	return nil
}

// SetSort sets the order of a bucket's items: ByCreated or ByUpdated.
func (l *List) SetSort(id, order string) error {
	if order != ByCreated && order != ByUpdated {
		return fmt.Errorf("no order named %q", order)
	}
	b := l.Bucket(id)
	if b == nil {
		return ErrGone
	}
	b.Sort = order
	return nil
}

// AddItem adds an open item to a bucket and returns its ID.
func (l *List) AddItem(bucket, title string, now time.Time) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", errors.New("an item needs a title")
	}
	b := l.Bucket(bucket)
	if b == nil {
		return "", ErrGone
	}
	id := newID()
	b.Items = append(b.Items, Item{ID: id, Title: title, Created: now, Updated: now})
	return id, nil
}

// RenameItem changes the title of an item.
func (l *List) RenameItem(id, title string, now time.Time) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.New("an item needs a title")
	}
	_, it := l.Item(id)
	if it == nil {
		return ErrGone
	}
	if it.Title != title {
		it.Title, it.Updated = title, now
	}
	return nil
}

// SetDone checks an item off, or opens it again.
func (l *List) SetDone(id string, done bool, now time.Time) error {
	_, it := l.Item(id)
	if it == nil {
		return ErrGone
	}
	if it.Done == done {
		return nil
	}
	it.Done, it.Updated = done, now
	it.DoneAt = time.Time{}
	if done {
		it.DoneAt = now
	}
	return nil
}

// SetAttr sets one attribute of an item. An empty value removes it.
func (l *List) SetAttr(id, name, value string, now time.Time) error {
	_, it := l.Item(id)
	if it == nil {
		return ErrGone
	}
	if it.Attrs[name] == value {
		return nil
	}
	if value == "" {
		delete(it.Attrs, name)
	} else {
		if it.Attrs == nil {
			it.Attrs = map[string]string{}
		}
		it.Attrs[name] = value
	}
	it.Updated = now
	return nil
}

// note returns the item and checks that it has a note at index n.
func (l *List) note(id string, n int) (*Item, error) {
	_, it := l.Item(id)
	if it == nil || n < 0 || n >= len(it.Notes) {
		return nil, ErrGone
	}
	return it, nil
}

// AddNote adds a note at the end of an item's notes.
func (l *List) AddNote(id, text string, now time.Time) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("a note needs some text")
	}
	_, it := l.Item(id)
	if it == nil {
		return ErrGone
	}
	it.Notes = append(it.Notes, text)
	it.Updated = now
	return nil
}

// EditNote changes the text of note n of an item.
func (l *List) EditNote(id string, n int, text string, now time.Time) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("a note needs some text")
	}
	it, err := l.note(id, n)
	if err != nil {
		return err
	}
	if it.Notes[n] != text {
		it.Notes[n], it.Updated = text, now
	}
	return nil
}

// DeleteNote removes note n of an item.
func (l *List) DeleteNote(id string, n int, now time.Time) error {
	it, err := l.note(id, n)
	if err != nil {
		return err
	}
	it.Notes = slices.Delete(it.Notes, n, n+1)
	it.Updated = now
	return nil
}

// MoveNote moves note n of an item by places up (negative) or down, as far
// as the ends of its notes allow.
func (l *List) MoveNote(id string, n, by int, now time.Time) error {
	it, err := l.note(id, n)
	if err != nil {
		return err
	}
	to := min(max(n+by, 0), len(it.Notes)-1)
	if to == n {
		return nil
	}
	text := it.Notes[n]
	it.Notes = slices.Insert(slices.Delete(it.Notes, n, n+1), to, text)
	it.Updated = now
	return nil
}

// MoveItem puts an item in another bucket.
func (l *List) MoveItem(id, bucket string, now time.Time) error {
	from, it := l.Item(id)
	to := l.Bucket(bucket)
	if it == nil || to == nil {
		return ErrGone
	}
	if from == to {
		return nil
	}
	moved := *it
	moved.Updated = now
	i := slices.IndexFunc(from.Items, func(x Item) bool { return x.ID == id })
	from.Items = slices.Delete(from.Items, i, i+1)
	// from may point into l.Buckets, which the line above did not move, so
	// to is still good.
	to.Items = append(to.Items, moved)
	return nil
}

// DeleteItem removes an item.
func (l *List) DeleteItem(id string) error {
	b, it := l.Item(id)
	if it == nil {
		return ErrGone
	}
	i := slices.IndexFunc(b.Items, func(x Item) bool { return x.ID == id })
	b.Items = slices.Delete(b.Items, i, i+1)
	return nil
}

func newID() string {
	var b [6]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Store is the file of one checklist. A store with no path keeps the list
// in memory until the program exits.
type Store struct {
	path string
	mu   sync.Mutex
	mem  List
}

// Open returns the store for a file. The file is made by the first change.
func Open(path string) *Store { return &Store{path: path} }

// Path is the file the store reads and writes, or "" for one in memory.
func (s *Store) Path() string { return s.path }

// Load reads the list. A file that does not exist yet is an empty list.
func (s *Store) Load() (List, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Store) load() (List, error) {
	if s.path == "" {
		return clone(s.mem), nil
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return List{}, nil
	}
	if err != nil {
		return List{}, err
	}
	var l List
	if err := json.Unmarshal(data, &l); err != nil {
		return List{}, fmt.Errorf("%s: %w", s.path, err)
	}
	return l, nil
}

// Change reads the list, applies fn to it and writes it back, and returns
// the list as written. When fn fails nothing is written and the list comes
// back as read.
func (s *Store) Change(fn func(*List) error) (List, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, err := s.load()
	if err != nil {
		return l, err
	}
	if err := fn(&l); err != nil {
		return l, err
	}
	if s.path == "" {
		s.mem = clone(l)
		return l, nil
	}
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return l, err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return l, err
	}
	// The file is written whole beside the old one and then put in its
	// place, so a reader never sees half of it.
	tmp, err := os.CreateTemp(filepath.Dir(s.path), filepath.Base(s.path)+".*.tmp")
	if err != nil {
		return l, err
	}
	_, werr := tmp.Write(append(data, '\n'))
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), s.path)
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return l, werr
	}
	return l, nil
}

// clone copies a list deeply enough that changing the copy leaves l alone.
func clone(l List) List {
	out := List{Buckets: make([]Bucket, len(l.Buckets))}
	for i, b := range l.Buckets {
		b.Items = slices.Clone(b.Items)
		for j, it := range b.Items {
			b.Items[j].Notes = slices.Clone(it.Notes)
			if it.Attrs != nil {
				attrs := make(map[string]string, len(it.Attrs))
				for k, v := range it.Attrs {
					attrs[k] = v
				}
				b.Items[j].Attrs = attrs
			}
		}
		out.Buckets[i] = b
	}
	return out
}

// DefaultPath is where a checklist queue keeps its file when the profile
// names none: in the user's config directory, under the site and the name
// of the queue.
func DefaultPath(site, queue string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(site))
	return filepath.Join(dir, "tui-q", "checklists", hex.EncodeToString(sum[:6]), fileName(queue)+".json"), nil
}

// fileName makes the name of a queue safe to use as the name of a file.
func fileName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return "checklist"
	}
	return b.String()
}

// Expand turns a leading ~ into the home directory and replaces $NAME and
// ${NAME} with the values of environment variables, for a path a profile
// gives.
func Expand(path string) (string, error) {
	path = os.ExpandEnv(path)
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[1:])
	}
	return filepath.Clean(path), nil
}
