package local

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/lawsmd/tui-q/ext"
	"github.com/lawsmd/tui-q/profile"
)

// The names of what a project keeps on disk.
const (
	// storeDir is the folder inside a project that holds its tickets.
	storeDir = ".tq"
	// configFile holds the settings of a project. It may be missing.
	configFile = "config.toml"
	// listFile holds tickets as [[ticket]] tables.
	listFile = "tickets.toml"
	// filesDir holds the tickets that each have a file of their own.
	filesDir = "tickets"
	// picturesDir holds the pictures tq puts in comments.
	picturesDir = "pictures"
	// fileExt ends the name of a ticket file.
	fileExt = ".md"
	// lockFile is there while tq writes.
	lockFile = ".lock"
)

// Places a new ticket can go: the values of "new" in the settings.
const (
	// LayoutList is an entry in the list file.
	LayoutList = "list"
	// LayoutFile is a file of the ticket's own.
	LayoutFile = "file"
)

// Settings are the settings of one project, from its config.toml.
type Settings struct {
	// Prefix starts the key of every new ticket, as in DEMO-7.
	Prefix string
	// Name is what the interface calls the project.
	Name string
	// Colour marks the tickets of the project, as "#rrggbb". It is empty
	// when the project names none.
	Colour string
	// Statuses are the statuses a ticket can be moved to, in order.
	Statuses []string
	// Done are the statuses that mean a ticket is finished.
	Done []string
	// New is where a new ticket goes: LayoutList or LayoutFile.
	New string
	// Buttons are the buttons a ticket is shown with, in order.
	Buttons []Button
}

// Button is a button in the view of a ticket that moves the ticket to a
// status. It is a [[button]] table in config.toml.
type Button struct {
	// Name is the text of the button. One that gives none has the status.
	Name string `toml:"name"`
	// Status is the status it sets, one of the statuses of the project.
	Status string `toml:"status"`
	// Key is the key that does the same: a letter or digit that
	// ext.FreeKey allows.
	Key string `toml:"key"`
}

// config is everything config.toml can hold: the settings, and the parts
// of a profile that replace the default profile of a project.
type config struct {
	Prefix   string                   `toml:"prefix"`
	Name     string                   `toml:"name"`
	Colour   string                   `toml:"colour"`
	Statuses []string                 `toml:"statuses"`
	Done     []string                 `toml:"done"`
	New      string                   `toml:"new"`
	Buttons  []Button                 `toml:"button"`
	Queues   []profile.Queue          `toml:"queue"`
	Ticket   profile.TicketView       `toml:"ticket"`
	Fields   map[string]profile.Field `toml:"fields"`
}

var (
	prefixPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)
	colourPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

// Exists reports whether the folder dir has local tickets: whether it
// holds a .tq folder.
func Exists(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, storeDir))
	return err == nil && info.IsDir()
}

// ReadSettings returns the settings of the project in the folder dir.
// Whatever config.toml leaves out, or all of it when the file is missing,
// has its default: a prefix and a name made from the name of the folder,
// the statuses Open, In progress and Done, the last status as the one that
// means finished, and new tickets in the list file.
func ReadSettings(dir string) (Settings, error) {
	cfg, err := readConfig(dir, profile.TicketView{})
	return cfg.settings(dir), err
}

// readConfig reads config.toml. view is what the [ticket] table starts as,
// so that the keys the file leaves out keep the values view has. A missing
// file is an empty config.
func readConfig(dir string, view profile.TicketView) (config, error) {
	cfg := config{Ticket: view}
	path := filepath.Join(dir, storeDir, configFile)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	fail := func(format string, args ...any) (config, error) {
		return config{Ticket: view}, fmt.Errorf("%s: %s", path, fmt.Sprintf(format, args...))
	}
	meta, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return fail("%s", firstLine(err.Error()))
	}
	if cfg.Prefix != "" && !prefixPattern.MatchString(cfg.Prefix) {
		return fail("prefix %q is not letters and digits that start with a letter", cfg.Prefix)
	}
	if cfg.Colour != "" && !colourPattern.MatchString(cfg.Colour) {
		return fail("colour %q is not #rrggbb", cfg.Colour)
	}
	if meta.IsDefined("statuses") && len(cfg.Statuses) == 0 {
		return fail("statuses is empty")
	}
	for i, s := range cfg.Statuses {
		if strings.TrimSpace(s) == "" {
			return fail("statuses has an empty status")
		}
		if indexFold(cfg.Statuses[:i], s) >= 0 {
			return fail("statuses has %q more than once", s)
		}
	}
	statuses := cfg.Statuses
	if len(statuses) == 0 {
		statuses = defaultStatuses
	}
	for _, s := range cfg.Done {
		if indexFold(statuses, s) < 0 {
			return fail("done has %q, which is not one of the statuses", s)
		}
	}
	switch cfg.New {
	case "", LayoutList, LayoutFile:
	default:
		return fail("new is %q, and must be %q or %q", cfg.New, LayoutList, LayoutFile)
	}
	for i := range cfg.Buttons {
		b := &cfg.Buttons[i]
		at := indexFold(statuses, b.Status)
		if at < 0 {
			return fail("button %d has the status %q, which is not one of the statuses", i+1, b.Status)
		}
		b.Status = statuses[at]
		if b.Name = oneLine(b.Name); b.Name == "" {
			b.Name = b.Status
		}
		if !ext.FreeKey(b.Key) {
			return fail("button %q has the key %q, and needs a lower-case letter or a digit that tq does not use itself", b.Name, b.Key)
		}
		for _, other := range cfg.Buttons[:i] {
			if other.Key == b.Key {
				return fail("buttons %q and %q have the same key %q", other.Name, b.Name, b.Key)
			}
		}
	}
	// The key may be one that a later version of tq knows. The rest of the
	// file still holds: with the default statuses in its place, a ticket
	// could be given a status the project does not have.
	if extra := meta.Undecoded(); len(extra) > 0 {
		return cfg, fmt.Errorf("%s: unknown key %q", path, extra[0].String())
	}
	return cfg, nil
}

var defaultStatuses = []string{"Open", "In progress", "Done"}

// settings fills in the defaults of the settings in a config.
func (c config) settings(dir string) Settings {
	folder := folderName(dir)
	s := Settings{
		Prefix:   strings.ToUpper(c.Prefix),
		Name:     c.Name,
		Colour:   strings.ToLower(c.Colour),
		Statuses: append([]string(nil), c.Statuses...),
		Done:     append([]string(nil), c.Done...),
		New:      c.New,
		Buttons:  append([]Button(nil), c.Buttons...),
	}
	if s.Prefix == "" {
		s.Prefix = defaultPrefix(folder)
	}
	if s.Name == "" {
		s.Name = folder
	}
	if len(s.Statuses) == 0 {
		s.Statuses = append([]string(nil), defaultStatuses...)
	}
	// An empty list of done statuses is kept: a project may have none.
	if c.Done == nil {
		s.Done = []string{s.Statuses[len(s.Statuses)-1]}
	}
	if s.New == "" {
		s.New = LayoutList
	}
	return s
}

// finished reports whether a status means a ticket is done.
func (s Settings) finished(status string) bool {
	return indexFold(s.Done, status) >= 0
}

// folderName is the name of the folder dir, whatever form the path has.
func folderName(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return filepath.Base(dir)
}

// defaultPrefix makes a key prefix from the name of a folder: its letters
// and digits in upper case, from the first letter on. A name with no
// letter gives TASK.
func defaultPrefix(folder string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(folder) {
		letter := r >= 'A' && r <= 'Z'
		if letter || (r >= '0' && r <= '9' && b.Len() > 0) {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "TASK"
	}
	return b.String()
}

// slug turns the name of a folder into a project ID: its lower-case
// letters and digits, with "-" in place of each run of anything else.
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

// indexFold finds s in list without regard to case.
func indexFold(list []string, s string) int {
	for i, item := range list {
		if strings.EqualFold(item, s) {
			return i
		}
	}
	return -1
}

// firstLine is the first line of a message.
func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return strings.TrimSpace(line)
}
