// Package registry keeps the list of the folders on this machine that have
// local tickets, so that every one of them can be shown together. The list
// is one file in the user's configuration directory, outside every folder
// it names.
package registry

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// Project is one folder with local tickets.
type Project struct {
	// ID names the project in the ID of each of its tickets. It is made
	// from the name of the folder when the folder is first listed, and it
	// stays the same from then on.
	ID string
	// Dir is the absolute path of the folder.
	Dir string
	// Name is what the interface calls the project.
	Name string
	// Colour marks the tickets of the project, as "#rrggbb".
	Colour string
}

// Palette holds the colours given to projects that name none, in the order
// they are given. Each reads well on a dark terminal and differs clearly
// from the others.
var Palette = []string{
	"#5fafff", // blue
	"#87d75f", // green
	"#ffd75f", // yellow
	"#ff6b6b", // red
	"#af87ff", // purple
	"#5fd7d7", // cyan
	"#ff9f43", // orange
	"#ff87c8", // pink
	"#afaf5f", // olive
	"#2bbf9a", // teal
	"#8796c7", // slate blue
	"#d7a77a", // tan
}

// The keys of an entry that this package reads and writes. An entry may
// hold others, which are kept as they are.
const (
	keyProjects = "project"
	keyID       = "id"
	keyDir      = "dir"
	keyName     = "name"
	keyColour   = "colour"
)

// tickets is the folder inside a project that holds its tickets.
const tickets = ".tq"

// Path is the file the list is kept in.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tui-q", "projects.toml"), nil
}

// Read returns the projects listed in the file at path, in the order of
// the file. A missing file is an empty list.
func Read(path string) ([]Project, error) {
	_, entries, err := load(path)
	if err != nil {
		return nil, err
	}
	out := make([]Project, len(entries))
	for i, e := range entries {
		out[i] = project(e)
	}
	return out, nil
}

// Lookup returns the entry for the folder dir, or the one Touch would
// make for it, given the name to use for a new entry. It writes nothing.
func Lookup(path, dir, name string) (Project, error) {
	_, entries, err := load(path)
	if err != nil {
		return Project{}, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return Project{}, err
	}
	for _, e := range entries {
		if p := project(e); p.Dir != "" && sameDir(p.Dir, dir) {
			return p, nil
		}
	}
	_, p, _ := settle(entries, dir, name, "")
	return p, nil
}

// Touch lists the folder dir and returns its entry. A new entry gets an ID
// made from the name of the folder, the name given or else the name of
// the folder, and the colour given or else the first of Palette that no
// entry has. An entry already listed keeps its name and colour unless the
// ones given are not empty and differ: the settings of the project itself
// decide both.
//
// Touch also drops every other entry whose folder is there and has lost its
// tickets. An entry whose folder cannot be reached stays. The file is
// written only when the list changed.
func Touch(path, dir, name, colour string) (Project, error) {
	root, entries, err := load(path)
	if err != nil {
		return Project{}, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return Project{}, err
	}
	entries, p, changed := settle(entries, dir, name, colour)
	if !changed {
		return p, nil
	}
	root[keyProjects] = entries
	return p, save(path, root)
}

// load reads the file as it is, with every key of every entry.
func load(path string) (root map[string]any, entries []map[string]any, err error) {
	root = map[string]any{}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return root, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if _, err := toml.Decode(string(data), &root); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	switch list := root[keyProjects].(type) {
	case nil:
	case []map[string]any:
		entries = list
	case []any:
		for _, item := range list {
			e, ok := item.(map[string]any)
			if !ok {
				return nil, nil, fmt.Errorf("%s: %s is not a list of tables", path, keyProjects)
			}
			entries = append(entries, e)
		}
	default:
		return nil, nil, fmt.Errorf("%s: %s is not a list of tables", path, keyProjects)
	}
	return root, entries, nil
}

func project(e map[string]any) Project {
	text := func(key string) string {
		s, _ := e[key].(string)
		return s
	}
	return Project{ID: text(keyID), Dir: text(keyDir), Name: text(keyName), Colour: text(keyColour)}
}

// settle returns the entries as Touch leaves them for the folder dir, the
// entry of that folder, and whether anything changed.
func settle(entries []map[string]any, dir, name, colour string) ([]map[string]any, Project, bool) {
	changed := false
	var kept []map[string]any
	var mine map[string]any
	for _, e := range entries {
		p := project(e)
		switch {
		case mine == nil && p.Dir != "" && sameDir(p.Dir, dir):
			mine = e
		case p.Dir != "" && emptied(p.Dir):
			changed = true
			continue
		}
		kept = append(kept, e)
	}
	if mine == nil {
		mine = map[string]any{keyDir: dir}
		kept = append(kept, mine)
		changed = true
	}
	set := func(key, value string) {
		if cur, _ := mine[key].(string); value != "" && cur != value {
			mine[key] = value
			changed = true
		}
	}
	if project(mine).ID == "" {
		set(keyID, freeID(kept, filepath.Base(dir)))
	}
	if project(mine).Name == "" && name == "" {
		name = filepath.Base(dir)
	}
	set(keyName, name)
	if project(mine).Colour == "" && colour == "" {
		colour = freeColour(kept)
	}
	set(keyColour, colour)
	return kept, project(mine), changed
}

// sameDir reports whether two paths name the same folder. Windows takes no
// account of the case of a path.
func sameDir(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// emptied reports whether the folder dir is there and holds no tickets.
// A folder that cannot be read, such as one on a drive that is not
// plugged in, is not known to be empty.
func emptied(dir string) bool {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, tickets))
	if err != nil {
		return os.IsNotExist(err)
	}
	return !info.IsDir()
}

// slug turns the name of a folder into an ID: its lower-case letters and
// digits, with "-" in place of each run of anything else.
func slug(name string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if gap && b.Len() > 0 {
				b.WriteByte('-')
			}
			gap = false
			b.WriteRune(r)
			continue
		}
		gap = true
	}
	if b.Len() == 0 {
		return "project"
	}
	return b.String()
}

// freeID returns the slug of name, with "-2", "-3" and so on added when
// another entry has it.
func freeID(entries []map[string]any, name string) string {
	taken := map[string]bool{}
	for _, e := range entries {
		taken[project(e).ID] = true
	}
	base := slug(name)
	id := base
	for n := 2; taken[id]; n++ {
		id = base + "-" + strconv.Itoa(n)
	}
	return id
}

// freeColour returns the first colour of Palette that no entry has. Once
// every colour is taken it returns the one the fewest entries have.
func freeColour(entries []map[string]any) string {
	used := map[string]int{}
	for _, e := range entries {
		if c := project(e).Colour; c != "" {
			used[strings.ToLower(c)]++
		}
	}
	best := Palette[0]
	for _, c := range Palette {
		if used[c] < used[best] {
			best = c
		}
	}
	return best
}

// save writes the list to a new file beside path and renames it over
// path, so a reader never finds half a list.
func save(path string, root map[string]any) error {
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(root); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".projects-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(buf.Bytes())
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// rename moves a file over another. Windows refuses while another program
// has the file open, so a refusal is tried again for a short time.
func rename(from, to string) error {
	var err error
	for range 20 {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return err
}
