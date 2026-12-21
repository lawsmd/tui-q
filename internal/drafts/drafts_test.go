package drafts

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDraftsAreKeptPerTicketAndRemovedWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	if got := s.Get("DEMO-101"); got != "" {
		t.Fatalf("a ticket with no draft gave %q", got)
	}
	if err := s.Set("DEMO-101", "First **draft**"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("DEMO-102", "Another"); err != nil {
		t.Fatal(err)
	}

	// A new store reads what the first one wrote.
	again := Open(dir)
	if got := again.Get("DEMO-101"); got != "First **draft**" {
		t.Fatalf("draft read back = %q", got)
	}
	if got := again.Get("DEMO-102"); got != "Another" {
		t.Fatalf("second draft read back = %q", got)
	}

	if err := again.Set("DEMO-101", " \n"); err != nil {
		t.Fatal(err)
	}
	if got := Open(dir).Get("DEMO-101"); got != "" {
		t.Fatalf("a removed draft gave %q", got)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Fatalf("%d files left, want the one draft that remains", len(files))
	}
	// Removing a draft that was never written is not an error.
	if err := again.Set("DEMO-103", ""); err != nil {
		t.Fatal(err)
	}
}

func TestDraftsWithNoDirectoryStayInMemory(t *testing.T) {
	s := Open("")
	if err := s.Set("DEMO-101", "text"); err != nil {
		t.Fatal(err)
	}
	if got := s.Get("DEMO-101"); got != "text" {
		t.Fatalf("draft = %q", got)
	}
}

func TestPicturesAreKeptWithTheirDraft(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	one, err := s.AddPicture("DEMO-101", "image/png", []byte("one"))
	if err != nil {
		t.Fatal(err)
	}
	two, err := s.AddPicture("DEMO-101", "image/jpeg", []byte("two"))
	if err != nil {
		t.Fatal(err)
	}
	three, err := s.AddPicture("DEMO-101", "image/png", []byte("three"))
	if err != nil || one == three || filepath.Ext(one) != ".png" || filepath.Ext(two) != ".jpg" {
		t.Fatalf("names %q, %q and %q, %v", one, two, three, err)
	}
	path, ok := s.Picture("DEMO-101", one)
	if data, err := os.ReadFile(path); !ok || err != nil || string(data) != "one" {
		t.Fatalf("read back %q, %v, %v", data, ok, err)
	}
	if got := s.PicturesIn("DEMO-101", "![]("+three+") and ![]("+one+")"); len(got) != 2 {
		t.Errorf("pictures in the text: %v", got)
	}

	// No other name reaches a file, and no other ticket sees the picture.
	if err := s.Set("DEMO-101", "text"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", ".", "..", "gone.png", path, "../" + one, "../" + hash("DEMO-101") + ".md", "x/" + one} {
		if got, ok := s.Picture("DEMO-101", name); ok {
			t.Errorf("%q gives %s", name, got)
		}
	}
	if _, ok := s.Picture("DEMO-102", one); ok {
		t.Error("another ticket has the picture")
	}
	if _, err := s.AddPicture("DEMO-101", "application/pdf", []byte("no")); err == nil {
		t.Error("a file that is no picture was kept")
	}
	if _, err := Open("").AddPicture("DEMO-101", "image/png", []byte("one")); err == nil {
		t.Error("a store with no folder kept a picture")
	}

	// An emptied draft keeps its pictures, and a cleared one does not.
	if err := s.Set("DEMO-101", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Picture("DEMO-101", one); !ok {
		t.Error("emptying the draft removed its picture")
	}
	if err := s.Clear("DEMO-101"); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("%d files left of a cleared draft", len(left))
	}
}

func TestPruneRemovesOldPicturesTheDraftDoesNotName(t *testing.T) {
	s := Open(t.TempDir())
	add := func(age time.Duration) string {
		name, err := s.AddPicture("DEMO-101", "image/png", []byte("x"))
		if err != nil {
			t.Fatal(err)
		}
		path, _ := s.Picture("DEMO-101", name)
		when := time.Now().Add(-age)
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
		return name
	}
	named, old, fresh := add(48*time.Hour), add(48*time.Hour), add(time.Hour)
	if err := s.Set("DEMO-101", "![]("+named+")"); err != nil {
		t.Fatal(err)
	}
	s.Prune("DEMO-101")
	for name, want := range map[string]bool{named: true, old: false, fresh: true} {
		if _, ok := s.Picture("DEMO-101", name); ok != want {
			t.Errorf("%s is kept: %v, want %v", name, ok, want)
		}
	}
}
