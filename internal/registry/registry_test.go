package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// folder makes a folder with local tickets under root and returns it.
func folder(t *testing.T, root, name string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Join(dir, tickets), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func touch(t *testing.T, path, dir, name, colour string) Project {
	t.Helper()
	p, err := Touch(path, dir, name, colour)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func read(t *testing.T, path string) []Project {
	t.Helper()
	list, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestMissingFileIsAnEmptyList(t *testing.T) {
	if list := read(t, filepath.Join(t.TempDir(), "none", "projects.toml")); len(list) != 0 {
		t.Fatalf("list = %v", list)
	}
}

func TestTouchAddsAndUpdatesAnEntry(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "config", "projects.toml")
	dir := folder(t, root, "Demo App")

	p := touch(t, path, dir, "", "")
	want := Project{ID: "demo-app", Dir: dir, Name: "Demo App", Colour: Palette[0]}
	if p != want {
		t.Fatalf("new entry = %+v, want %+v", p, want)
	}
	if list := read(t, path); len(list) != 1 || list[0] != want {
		t.Fatalf("list = %+v", list)
	}

	// The settings of the project decide the name and the colour.
	p = touch(t, path, dir, "Demo", "#123456")
	want.Name, want.Colour = "Demo", "#123456"
	if p != want {
		t.Fatalf("updated entry = %+v, want %+v", p, want)
	}
	// Nothing given keeps what the entry has.
	if p = touch(t, path, dir, "", ""); p != want {
		t.Fatalf("entry after an empty touch = %+v, want %+v", p, want)
	}
	if list := read(t, path); len(list) != 1 || list[0] != want {
		t.Fatalf("list = %+v", list)
	}
}

func TestTouchWritesOnlyWhenTheListChanged(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "projects.toml")
	dir := folder(t, root, "demo")
	touch(t, path, dir, "", "")

	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	touch(t, path, dir, "", "")
	touch(t, path, dir, "demo", Palette[0])
	after, _ := os.ReadFile(path)
	now, _ := os.Stat(path)
	if string(before) != string(after) || !info.ModTime().Equal(now.ModTime()) {
		t.Fatal("a touch that changed nothing wrote the file")
	}
}

func TestIDsAreUniqueAndStay(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "projects.toml")
	a := touch(t, path, folder(t, root, filepath.Join("one", "demo")), "", "")
	b := touch(t, path, folder(t, root, filepath.Join("two", "Demo")), "", "")
	c := touch(t, path, folder(t, root, filepath.Join("three", "demo")), "", "")
	if a.ID != "demo" || b.ID != "demo-2" || c.ID != "demo-3" {
		t.Fatalf("ids = %q, %q, %q", a.ID, b.ID, c.ID)
	}
	// A new name does not change an ID.
	if again := touch(t, path, b.Dir, "Other", ""); again.ID != "demo-2" || again.Name != "Other" {
		t.Fatalf("entry after a rename = %+v", again)
	}
}

func TestSlug(t *testing.T) {
	for name, want := range map[string]string{
		"demo":         "demo",
		"Demo App":     "demo-app",
		"  my_app.v2 ": "my-app-v2",
		"---":          "project",
		"":             "project",
	} {
		if got := slug(name); got != want {
			t.Errorf("slug(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestFoldersCompareAfterClean(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "projects.toml")
	dir := folder(t, root, "demo")
	touch(t, path, dir, "", "")
	touch(t, path, filepath.Join(dir, "sub", "..")+string(filepath.Separator), "", "")
	if list := read(t, path); len(list) != 1 {
		t.Fatalf("list = %+v", list)
	}
	if sameDir("/a/Demo", "/a/demo") != (filepath.Separator == '\\') {
		t.Fatal("the case of a folder matters everywhere but on Windows")
	}
}

func TestPrune(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "projects.toml")
	kept := folder(t, root, "kept")
	emptied := folder(t, root, "emptied")
	gone := folder(t, root, "gone")
	for _, dir := range []string{kept, emptied, gone} {
		touch(t, path, dir, "", "")
	}
	// One folder loses its tickets, and another cannot be reached.
	if err := os.RemoveAll(filepath.Join(emptied, tickets)); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	touch(t, path, kept, "", "")
	var names []string
	for _, p := range read(t, path) {
		names = append(names, p.Name)
	}
	if got := strings.Join(names, " "); got != "kept gone" {
		t.Fatalf("entries after the prune = %q, want %q", got, "kept gone")
	}
}

func TestTouchedFolderIsNotPruned(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "projects.toml")
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	touch(t, path, dir, "", "")
	touch(t, path, dir, "", "")
	if list := read(t, path); len(list) != 1 {
		t.Fatalf("list = %+v", list)
	}
}

func TestKeysOfAnotherToolAreKept(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "projects.toml")
	dir := folder(t, root, "demo")
	other := folder(t, root, "other")
	text := "version = 2\n\n[[project]]\nid = \"demo\"\ndir = " + quote(dir) + "\nname = \"demo\"\ncolour = \"#111111\"\npinned = true\nnote = \"kept\"\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	touch(t, path, other, "", "")
	touch(t, path, dir, "Demo", "")

	root2, entries, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	if root2["version"] != int64(2) {
		t.Fatalf("version = %v", root2["version"])
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %v", entries)
	}
	e := entries[0]
	if e["pinned"] != true || e["note"] != "kept" || e["name"] != "Demo" || e["id"] != "demo" {
		t.Fatalf("entry = %v", e)
	}
}

// quote writes a path as a TOML literal string.
func quote(s string) string { return "'" + s + "'" }

func TestPaletteIsGivenInOrderAndThenAgain(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "projects.toml")
	// The second project names its own colour, one of the palette's.
	first := touch(t, path, folder(t, root, "p0"), "", "")
	second := touch(t, path, folder(t, root, "p1"), "", Palette[2])
	third := touch(t, path, folder(t, root, "p2"), "", "")
	fourth := touch(t, path, folder(t, root, "p3"), "", "")
	got := []string{first.Colour, second.Colour, third.Colour, fourth.Colour}
	want := []string{Palette[0], Palette[2], Palette[1], Palette[3]}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("colours = %v, want %v", got, want)
	}
	for i := 4; i < len(Palette); i++ {
		p := touch(t, path, folder(t, root, "p"+string(rune('a'+i))), "", "")
		if p.Colour != Palette[i] {
			t.Fatalf("project %d has %s, want %s", i, p.Colour, Palette[i])
		}
	}
	// Every colour is taken, so the first is given again.
	if p := touch(t, path, folder(t, root, "again"), "", ""); p.Colour != Palette[0] {
		t.Fatalf("colour once all are taken = %s, want %s", p.Colour, Palette[0])
	}
	if p := touch(t, path, folder(t, root, "again2"), "", ""); p.Colour != Palette[1] {
		t.Fatalf("second colour once all are taken = %s, want %s", p.Colour, Palette[1])
	}
}

func TestPaletteColoursDiffer(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Palette {
		if len(c) != 7 || c[0] != '#' || c != strings.ToLower(c) || seen[c] {
			t.Fatalf("palette colour %q is not a lower-case #rrggbb given once", c)
		}
		seen[c] = true
	}
}

func TestLookupWritesNothing(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "config", "projects.toml")
	dir := folder(t, root, "demo")

	p, err := Lookup(path, dir, "Demo")
	if err != nil {
		t.Fatal(err)
	}
	want := Project{ID: "demo", Dir: dir, Name: "Demo", Colour: Palette[0]}
	if p != want {
		t.Fatalf("lookup of a new folder = %+v, want %+v", p, want)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("Lookup made the file or its folder")
	}
	// Touch makes the entry Lookup said it would.
	if got := touch(t, path, dir, "Demo", ""); got != want {
		t.Fatalf("touch = %+v, want %+v", got, want)
	}

	// Lookup of a listed folder returns its entry and leaves the file,
	// even when a touch would prune it.
	other := folder(t, root, "other")
	touch(t, path, other, "", "")
	if err := os.RemoveAll(filepath.Join(other, tickets)); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	if p, err = Lookup(path, dir, "Changed"); err != nil || p != want {
		t.Fatalf("lookup of a listed folder = %+v, %v", p, err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("Lookup changed the file")
	}
}

func TestBrokenFileIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.toml")
	if err := os.WriteFile(path, []byte("[[project]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(path); err == nil {
		t.Fatal("Read of a broken file gave no error")
	}
	if _, err := Touch(path, t.TempDir(), "", ""); err == nil {
		t.Fatal("Touch of a broken file gave no error")
	}
	if data, _ := os.ReadFile(path); string(data) != "[[project]\n" {
		t.Fatal("Touch wrote over a file it could not read")
	}
}
