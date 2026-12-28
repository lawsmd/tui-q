package checklist

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func at(min int) time.Time { return time.Date(2026, 1, 1, 9, min, 0, 0, time.UTC) }

func titles(items []Item) string {
	var out []string
	for _, it := range items {
		out = append(out, it.Title)
	}
	return strings.Join(out, ",")
}

func TestShownSortsOpenItemsThenDoneOnes(t *testing.T) {
	var l List
	b, _ := l.AddBucket("Home")
	a, _ := l.AddItem(b, "a", at(1))
	l.AddItem(b, "b", at(2))
	c, _ := l.AddItem(b, "c", at(3))
	l.AddItem(b, "d", at(4))
	l.SetDone(c, true, at(5))
	l.RenameItem(a, "a2", at(6))

	bk := l.Bucket(b)
	if got := titles(bk.Shown()); got != "a2,b,d" {
		t.Fatalf("done hidden, by created: %s", got)
	}
	l.SetShowDone(b, true)
	if got := titles(bk.Shown()); got != "a2,b,d,c" {
		t.Fatalf("done shown, by created: %s", got)
	}
	l.SetSort(b, ByUpdated)
	if got := titles(bk.Shown()); got != "a2,d,b,c" {
		t.Fatalf("done shown, by updated: %s", got)
	}
	if bk.Open() != 3 || l.Open() != 3 {
		t.Fatalf("open: %d %d", bk.Open(), l.Open())
	}
}

func TestChangesStampUpdatedAndDoneAt(t *testing.T) {
	var l List
	b, _ := l.AddBucket("Work")
	other, _ := l.AddBucket("Later")
	id, _ := l.AddItem(b, "x", at(1))

	l.SetDone(id, true, at(2))
	_, it := l.Item(id)
	if !it.Done || !it.DoneAt.Equal(at(2)) || !it.Updated.Equal(at(2)) {
		t.Fatalf("after check: %+v", it)
	}
	l.SetDone(id, false, at(3))
	_, it = l.Item(id)
	if it.Done || !it.DoneAt.IsZero() {
		t.Fatalf("after open again: %+v", it)
	}
	l.SetAttr(id, "priority", "2", at(4))
	_, it = l.Item(id)
	if it.Attrs["priority"] != "2" || !it.Updated.Equal(at(4)) {
		t.Fatalf("after attr: %+v", it)
	}
	l.MoveItem(id, other, at(5))
	from, it := l.Item(id)
	if from.ID != other || !it.Updated.Equal(at(5)) || len(l.Bucket(b).Items) != 0 {
		t.Fatalf("after move: in %s, %+v", from.Name, it)
	}
	if !it.Created.Equal(at(1)) {
		t.Fatalf("created changed: %v", it.Created)
	}
}

func TestBucketsMoveAndDelete(t *testing.T) {
	var l List
	a, _ := l.AddBucket("a")
	l.AddBucket("b")
	c, _ := l.AddBucket("c")
	l.MoveBucket(c, -5)
	l.MoveBucket(a, 1)
	names := func() string {
		var out []string
		for _, b := range l.Buckets {
			out = append(out, b.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names(); got != "c,b,a" {
		t.Fatalf("order: %s", got)
	}
	l.DeleteBucket(c)
	if got := names(); got != "b,a" {
		t.Fatalf("after delete: %s", got)
	}
	if err := l.DeleteBucket(c); err != ErrGone {
		t.Fatalf("second delete: %v", err)
	}
	if _, err := l.AddBucket("  "); err == nil {
		t.Fatal("a bucket with no name was added")
	}
}

func TestStoreKeepsChangesMadeToTheFileElsewhere(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "list.json")
	s := Open(path)
	if l, err := s.Load(); err != nil || len(l.Buckets) != 0 {
		t.Fatalf("missing file: %v %v", l, err)
	}
	if _, err := s.Change(func(l *List) error { _, err := l.AddBucket("one"); return err }); err != nil {
		t.Fatal(err)
	}
	// Another copy of tq, or a sync, adds a bucket to the file.
	other := Open(path)
	other.Change(func(l *List) error { _, err := l.AddBucket("two"); return err })

	l, err := s.Change(func(l *List) error { _, err := l.AddBucket("three"); return err })
	if err != nil || len(l.Buckets) != 3 {
		t.Fatalf("buckets: %+v %v", l.Buckets, err)
	}
	// A failed change writes nothing.
	s.Change(func(l *List) error { l.Buckets = nil; return ErrGone })
	if l, _ := s.Load(); len(l.Buckets) != 3 {
		t.Fatalf("failed change was written: %+v", l.Buckets)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("files left beside the list: %v", entries)
	}
}

func TestMemoryStoreDoesNotShareItsList(t *testing.T) {
	s := Open("")
	s.Change(func(l *List) error {
		b, _ := l.AddBucket("a")
		_, err := l.AddItem(b, "x", at(1))
		return err
	})
	l, _ := s.Load()
	l.Buckets[0].Items[0].Title = "changed"
	if again, _ := s.Load(); again.Buckets[0].Items[0].Title != "x" {
		t.Fatal("changing a loaded list changed the store")
	}
}

func TestDefaultPathAndExpand(t *testing.T) {
	p, err := DefaultPath("fake ", "My list.v2")
	if err != nil {
		t.Skip(err)
	}
	if filepath.Base(p) != "my-list-v2.json" {
		t.Fatalf("file name: %s", p)
	}
	t.Setenv("TQ_TEST_DIR", "somewhere")
	got, err := Expand("~/$TQ_TEST_DIR/list.json")
	home, _ := os.UserHomeDir()
	if err != nil || got != filepath.Join(home, "somewhere", "list.json") {
		t.Fatalf("expand: %s %v", got, err)
	}
}

func TestNotes(t *testing.T) {
	var l List
	b, _ := l.AddBucket("Home")
	id, _ := l.AddItem(b, "x", at(1))
	l.AddNote(id, "one", at(2))
	l.AddNote(id, "two", at(3))
	l.AddNote(id, "three", at(4))
	l.MoveNote(id, 2, -5, at(5))
	l.EditNote(id, 1, " uno ", at(6))
	l.DeleteNote(id, 2, at(7))
	_, it := l.Item(id)
	if got := strings.Join(it.Notes, ","); got != "three,uno" || !it.Updated.Equal(at(7)) {
		t.Fatalf("notes %s, updated %v", got, it.Updated)
	}
	if err := l.AddNote(id, " ", at(8)); err == nil {
		t.Fatal("an empty note was added")
	}
	if err := l.EditNote(id, 5, "x", at(8)); err != ErrGone {
		t.Fatalf("edit of a missing note: %v", err)
	}
}
