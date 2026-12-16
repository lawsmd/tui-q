package local

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"

	"github.com/lawsmd/tui-q/ticket"
)

// store is the tickets of one project.
type store struct {
	proj Project
	// all is set when the provider shows several projects together, and
	// each ticket then says which project it belongs to.
	all bool

	// writing is held by the goroutine that is changing a file, so that
	// the writes of one program wait for each other without the lock file.
	writing sync.Mutex

	mu sync.Mutex
	// snap is the last read of the project, kept until its files change.
	snap *snapshot
}

// snapshot is everything a project held at one read.
type snapshot struct {
	// stamp is the stamp of the project taken before the read.
	stamp    string
	settings Settings
	// settingsErr is why config.toml could not be read. The settings are
	// then the defaults.
	settingsErr error
	// list is the list file, or nil when there is none.
	list    *source
	records []*record
}

func (s *store) path(parts ...string) string {
	return filepath.Join(append([]string{s.proj.Dir, storeDir}, parts...)...)
}

// ticketFiles lists the ticket files of the project, in order of name.
func (s *store) ticketFiles() []os.DirEntry {
	entries, err := os.ReadDir(s.path(filesDir))
	if err != nil {
		return nil
	}
	var out []os.DirEntry
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), fileExt) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// stamp is a hash of the name, size and time of change of every file the
// project's tickets are read from. It is empty for a folder with no
// tickets.
func (s *store) stamp() string {
	if !Exists(s.proj.Dir) {
		return ""
	}
	h := sha256.New()
	add := func(name string, info os.FileInfo, err error) {
		if err == nil {
			fmt.Fprintf(h, "%s\x00%d\x00%d\n", name, info.Size(), info.ModTime().UnixNano())
		}
	}
	for _, name := range []string{configFile, listFile} {
		info, err := os.Stat(s.path(name))
		add(name, info, err)
	}
	for _, e := range s.ticketFiles() {
		info, err := e.Info()
		add(filesDir+"/"+e.Name(), info, err)
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

// load returns the tickets of the project. It reads the files again only
// when one of them has changed since the last read.
func (s *store) load() *snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	stamp := s.stamp()
	if s.snap == nil || s.snap.stamp != stamp {
		s.snap = s.read()
		s.snap.stamp = stamp
	}
	return s.snap
}

// read reads every file of the project. A file that cannot be read gives
// a ticket that says why, and hides no ticket of any other file.
func (s *store) read() *snapshot {
	snap := &snapshot{}
	cfg, err := readConfig(s.proj.Dir, config{}.Ticket)
	snap.settings, snap.settingsErr = cfg.settings(s.proj.Dir), err
	if err != nil {
		path := s.path(configFile)
		src := readSource(path)
		if src == nil {
			src = &source{path: path}
		}
		snap.records = append(snap.records, &record{
			key: configFile, src: src, fault: strings.TrimPrefix(firstLine(err.Error()), path+": "),
		})
	}

	// seen holds the first ticket with each key.
	seen := map[string]*record{}
	claim := func(r *record) {
		if r.fault != "" {
			return
		}
		if first, taken := seen[r.key]; taken {
			r.fault = "the key " + r.key + " is also the key of a ticket in " + filepath.Base(first.src.path)
			return
		}
		seen[r.key] = r
	}

	if src := readSource(s.path(listFile)); src != nil {
		src.list = true
		snap.list = src
		if src.fault == "" {
			src.tickets, src.fault = listEntries(src.data)
		}
		if src.fault != "" {
			snap.records = append(snap.records, &record{key: listFile, src: src, fault: src.fault})
		}
		for i, raw := range src.tickets {
			r := &record{src: src, index: i, raw: raw}
			r.fault = r.entry()
			claim(r)
			if r.fault != "" {
				r.key = listFile + "#" + strconv.Itoa(i+1)
			}
			snap.records = append(snap.records, r)
		}
	}

	for _, e := range s.ticketFiles() {
		src := readSource(s.path(filesDir, e.Name()))
		if src == nil {
			continue
		}
		r := &record{src: src}
		r.fault = r.file()
		claim(r)
		if r.fault != "" {
			r.key = e.Name()
		}
		snap.records = append(snap.records, r)
	}
	return snap
}

// readSource reads a file, noting its size and time of change first. It
// returns nil for a file that is not there.
func readSource(path string) *source {
	src := &source{path: path}
	info, err := os.Stat(path)
	if err == nil {
		src.size, src.mod = info.Size(), info.ModTime()
		src.data, err = os.ReadFile(path)
	}
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		src.fault = firstLine(err.Error())
	}
	return src
}

// listEntries decodes the list file into its entries, and says what is
// wrong with a file that has none to give.
func listEntries(data []byte) (entries []map[string]any, fault string) {
	var root map[string]any
	if _, err := toml.Decode(string(data), &root); err != nil {
		return nil, firstLine(err.Error())
	}
	for _, name := range sortedKeys(root) {
		if name != listTable {
			return nil, fmt.Sprintf("unknown key %q: the file holds [[%s]] tables and nothing else", name, listTable)
		}
	}
	v, ok := root[listTable]
	if !ok {
		return nil, ""
	}
	entries, ok = tableList(v)
	if !ok {
		return nil, fmt.Sprintf("%s is not a list of tables: write each ticket as a [[%s]] table", listTable, listTable)
	}
	return entries, ""
}

// listTable is the name of the tables of the list file.
const listTable = "ticket"

// entry reads a record of the list file and returns what is wrong with
// it, or nothing.
func (r *record) entry() string {
	v, ok := r.raw[keyKey]
	if !ok {
		return "the entry has no key"
	}
	key, ok := v.(string)
	if !ok {
		return "key is not a string"
	}
	if _, _, ok := splitKey(key); !ok {
		return fmt.Sprintf("the key %q is not a prefix and a number, such as DEMO-7", key)
	}
	r.key = strings.ToUpper(key)
	r.claims = r.key
	if fault := r.read(); fault != "" {
		return r.key + ": " + fault
	}
	return ""
}

// file reads a record of a ticket file and returns what is wrong with it,
// or nothing.
func (r *record) file() string {
	name := filepath.Base(r.src.path)
	stem := name[:len(name)-len(filepath.Ext(name))]
	if _, _, ok := splitKey(stem); !ok {
		return "the name of the file is not a ticket key, such as DEMO-7" + fileExt
	}
	r.key = strings.ToUpper(stem)
	r.claims = r.key
	if r.src.fault != "" {
		return r.src.fault
	}
	parts, fault := splitFile(string(r.src.data))
	if fault != "" {
		return fault
	}
	if _, err := toml.Decode(parts.front, &r.raw); err != nil {
		return firstLine(err.Error())
	}
	if r.raw == nil {
		r.raw = map[string]any{}
	}
	if v, ok := r.raw[keyKey]; ok {
		if key, _ := v.(string); !strings.EqualFold(key, stem) {
			return fmt.Sprintf("key is %s and the file is named %s", show(v), name)
		}
	}
	if fault := r.read(); fault != "" {
		return fault
	}
	r.body = bodyText(parts.body)
	return ""
}

// fileParts is a ticket file divided at the two lines of "+++".
type fileParts struct {
	// front is the TOML between the two lines, and body the Markdown
	// after the second.
	front, body string
	// open is where front begins, shut where the closing line begins, and
	// rest where body begins.
	open, shut, rest int
}

// fence is the line that opens and closes the front matter.
const fence = "+++"

// splitFile divides a ticket file, and says what is wrong with one that
// has no front matter. A line of "+++" inside a string of the front
// matter does not close it.
func splitFile(text string) (fileParts, string) {
	const missing = "the file does not begin with a line of " + fence + " and the ticket's TOML"
	first, _, _ := strings.Cut(strings.TrimPrefix(text, bom), "\n")
	if strings.TrimRight(first, " \t\r") != fence {
		return fileParts{}, missing
	}
	open := strings.IndexByte(text, '\n') + 1
	if open == 0 {
		return fileParts{}, "the front matter has no closing line of " + fence
	}
	for _, ln := range scanLines(text[open:]) {
		if ln.inside || ln.kind != lineValue || strings.TrimSpace(text[open+ln.start:open+ln.end]) != fence {
			continue
		}
		p := fileParts{open: open, shut: open + ln.start, rest: open + ln.end}
		p.front, p.body = text[p.open:p.shut], text[p.rest:]
		return p, ""
	}
	return fileParts{}, "the front matter has no closing line of " + fence
}

// find returns the record with a key, compared without regard to case.
func (snap *snapshot) find(key string) *record {
	for _, r := range snap.records {
		if strings.EqualFold(r.key, key) {
			return r
		}
	}
	return nil
}

// holds reports whether the project has a ticket with the key that tq can
// read.
func (snap *snapshot) holds(key string) bool {
	r := snap.find(key)
	return r != nil && r.fault == ""
}

// fileURL is the address of a file as a link.
func fileURL(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// id is the ID of a ticket of the project.
func (s *store) id(key string) string { return s.proj.ID + "/" + key }

// ticket builds the ticket of a record. One built in full has its
// comments and says which of its fields can be edited.
func (s *store) ticket(r *record, set Settings, full bool) ticket.Ticket {
	t := ticket.Ticket{
		ID:      s.id(r.key),
		Key:     r.key,
		URL:     fileURL(r.src.path),
		Created: r.src.mod,
		Updated: r.src.mod,
		Fields:  map[string]ticket.Value{FieldState: ticket.Text(StateOpen)},
	}
	if s.all {
		t.Fields[FieldProject] = ticket.Text(s.proj.Name)
		t.Colour = s.proj.Colour
	}
	if r.fault != "" {
		t.Title = r.fault
		t.Body = "tq cannot read this ticket, and will not change it.\n\n" + r.fault +
			"\n\nThe file is `" + r.src.path + "`. Run `tq guide` for the form tq reads."
		return t
	}
	t.Title, t.Body = r.title, r.body
	t.Created, t.Updated = r.created, r.updated
	t.Status = r.status
	if t.Status == "" {
		t.Status = set.Statuses[0]
	}
	if set.finished(t.Status) {
		t.Fields[FieldState] = ticket.Text(StateDone)
	}
	t.Priority = strconv.Itoa(r.priority)
	t.Fields[FieldTags] = ticket.Value{Items: slices.Clone(r.tags)}
	names, values, fixed := r.custom()
	for _, name := range names {
		v := values[name]
		switch name {
		case ticket.FieldType:
			t.Type = v.String()
		case ticket.FieldAssignee:
			t.Assignee = v.String()
		default:
			t.Fields[name] = v
		}
	}
	if !full {
		return t
	}
	t.Comments = slices.Clone(r.comments)
	// The body stays as the file has it, since the editor writes it back.
	// Nothing writes a comment back.
	folder := filepath.Dir(r.src.path)
	t.Attachments = addPictures(nil, t.Body, folder)
	for i, c := range t.Comments {
		files := addPictures(nil, c.Body, folder)
		t.Comments[i].Body = ticket.NameFiles(c.Body, files)
		t.Attachments = addPictures(t.Attachments, c.Body, folder)
	}
	t.Editable = []ticket.FieldSpec{
		{Name: ticket.FieldTitle, Label: "Title", Kind: ticket.KindText, Required: true},
		{Name: ticket.FieldPriority, Label: "Priority", Kind: ticket.KindSelect, Required: true, Options: priorities()},
		{Name: FieldTags, Label: "Tags", Kind: ticket.KindTags},
		{Name: ticket.FieldBody, Label: "Description", Kind: ticket.KindMarkdown},
	}
	for _, name := range names {
		switch {
		case fixed[name] || name == ticket.FieldAssignee:
		case len(values[name].Items) > 0 || isList(r.raw[name]):
			t.Editable = append(t.Editable, ticket.FieldSpec{Name: name, Kind: ticket.KindTags})
		default:
			t.Editable = append(t.Editable, ticket.FieldSpec{Name: name, Kind: ticket.KindText})
		}
	}
	return t
}

func isList(v any) bool {
	_, ok := v.([]any)
	return ok
}

// priorities are the values the priority of a ticket can take.
func priorities() []ticket.Option {
	out := make([]ticket.Option, 5)
	for i := range out {
		n := strconv.Itoa(i + 1)
		out[i] = ticket.Option{ID: n, Name: n}
	}
	return out
}

// transitions lists the moves open to a ticket: one to each status of the
// project but the one the ticket has.
func transitions(t ticket.Ticket, set Settings) []ticket.Transition {
	var out []ticket.Transition
	for _, status := range set.Statuses {
		if !strings.EqualFold(status, t.Status) {
			out = append(out, ticket.Transition{ID: status, Name: status, To: status})
		}
	}
	return out
}
