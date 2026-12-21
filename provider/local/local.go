// Package local is a provider whose tickets are files in a project folder,
// for work that has no ticketing platform. A person or an LLM agent edits
// the files by hand, and tq reads them and changes as little of them as it
// can.
//
// The tickets of a project are in its .tq folder:
//
//	config.toml        the settings of the project, which may be missing
//	tickets.toml       tickets as [[ticket]] tables
//	tickets/DEMO-7.md  one ticket: TOML between two lines of +++, then
//	                   its description in Markdown
//	.lock              there while tq writes
//
// A project may keep its tickets in the list, in files of their own, or in
// both. Guide describes the form in full, for an LLM agent that edits the
// files.
package local

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/lawsmd/tui-q/internal/query"
	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/ticket"
)

// Kind is the profile value that selects this provider.
const Kind = "local"

// Project is one folder with local tickets.
type Project struct {
	// ID names the project in the ID of each of its tickets, which is the
	// ID, "/" and the key: demo/DEMO-7.
	ID string
	// Dir is the folder that holds the .tq folder.
	Dir string
	// Name is what the interface calls the project.
	Name string
	// Colour marks the tickets of the project, as "#rrggbb", where the
	// tickets of several projects are shown together.
	Colour string
}

// Provider serves the tickets of one project, or of several together.
type Provider struct {
	stores []*store

	mu sync.Mutex
	// created is called with the project of each new ticket.
	created func(Project)
	// beforeWrite, when set, is called with the path of a file after tq
	// has read it and worked out what to write, and before tq checks that
	// the file is as it was read. A test changes the file from it, as
	// another program would at that moment.
	beforeWrite func(path string)
}

// Open returns a provider for the tickets of one project. A project with
// no ID or name gets them from the name of its folder.
func Open(p Project) *Provider {
	return &Provider{stores: []*store{{proj: filled(p)}}}
}

// All returns a provider for the tickets of every project given, shown
// together. Each ticket names its project in the field FieldProject and
// has the colour of its project.
func All(projects []Project) *Provider {
	p := &Provider{}
	for _, proj := range projects {
		p.stores = append(p.stores, &store{proj: filled(proj), all: true})
	}
	return p
}

// filled gives a project an absolute folder, and the ID and name it
// leaves out.
func filled(p Project) Project {
	if abs, err := filepath.Abs(p.Dir); err == nil {
		p.Dir = abs
	}
	if p.ID == "" {
		p.ID = slug(folderName(p.Dir))
	}
	if p.Name == "" {
		p.Name = folderName(p.Dir)
	}
	return p
}

// Projects lists the projects of the provider.
func (p *Provider) Projects() []Project {
	out := make([]Project, len(p.stores))
	for i, s := range p.stores {
		out[i] = s.proj
	}
	return out
}

// Settings returns the settings of one of the provider's projects, as
// ReadSettings does. A provider with one project takes an empty ID.
func (p *Provider) Settings(projectID string) (Settings, error) {
	s := p.store(projectID)
	if s == nil {
		return Settings{}, fmt.Errorf("no project %q", projectID)
	}
	return ReadSettings(s.proj.Dir)
}

// store returns the project with an ID.
func (p *Provider) store(id string) *store {
	if id == "" && len(p.stores) == 1 {
		return p.stores[0]
	}
	for _, s := range p.stores {
		if strings.EqualFold(s.proj.ID, id) {
			return s
		}
	}
	return nil
}

// split reads a ticket ID: the ID of one of the provider's projects, "/"
// and a key.
func (p *Provider) split(id string) (*store, string, bool) {
	proj, key, ok := strings.Cut(id, "/")
	if !ok || proj == "" || key == "" || strings.ContainsAny(key, `/\`) {
		return nil, "", false
	}
	s := p.store(proj)
	if s == nil {
		return nil, "", false
	}
	if _, _, isKey := splitKey(key); isKey {
		key = strings.ToUpper(key)
	}
	return s, key, true
}

// idPattern is the form of a ticket ID: a project ID, "/" and a key.
var idPattern = regexp.MustCompile(`^([A-Za-z0-9-]+)/[A-Za-z][A-Za-z0-9_]*-[0-9]+$`)

// stranger returns the project ID in a ticket ID that names none of the
// provider's projects.
func (p *Provider) stranger(in string) (string, bool) {
	m := idPattern.FindStringSubmatch(in)
	if m == nil || p.store(m[1]) != nil {
		return "", false
	}
	return m[1], true
}

// prefix is the key prefix of the project. A project whose settings
// cannot be read has the prefix made from the name of its folder.
func (s *store) prefix() string {
	set, _ := ReadSettings(s.proj.Dir)
	return set.Prefix
}

// Resolve reads a ticket ID, a key, a link to a ticket file, or a bare
// number, which a provider with one project takes to have that project's
// prefix. Where several projects use the prefix of a key, the key names
// the ticket of the one project that holds it. Resolve reads the files to
// find that out, and for nothing else.
func (p *Provider) Resolve(input string) (string, error) {
	in := strings.TrimSpace(input)
	if s, key, ok := p.split(in); ok {
		return s.id(key), nil
	}
	if proj, ok := p.stranger(in); ok {
		return "", fmt.Errorf("no project %q", proj)
	}
	if len(p.stores) == 0 {
		return "", fmt.Errorf("no folder with local tickets is listed")
	}
	if len(p.stores) == 1 {
		key, err := provider.KeyRef(in, p.stores[0].prefix())
		if err != nil {
			return "", err
		}
		return p.stores[0].id(key), nil
	}
	key, err := provider.KeyRef(in, "")
	if err != nil {
		return "", err
	}
	prefix, _, _ := splitKey(key)
	var pool []*store
	for _, s := range p.stores {
		if s.prefix() == prefix {
			pool = append(pool, s)
		}
	}
	switch len(pool) {
	case 1:
		return pool[0].id(key), nil
	case 0:
		// A ticket may keep the key it had in another project.
		pool = p.stores
	}
	var holders []*store
	for _, s := range pool {
		if s.load().holds(key) {
			holders = append(holders, s)
		}
	}
	switch len(holders) {
	case 1:
		return holders[0].id(key), nil
	case 0:
		return "", fmt.Errorf("no project has a ticket %s (looked in %s)", key, list(pool, func(s *store) string { return s.proj.Name }, ", "))
	}
	return "", fmt.Errorf("%s is in more than one project: open it as %s", key, list(holders, func(s *store) string { return s.id(key) }, " or "))
}

func list(stores []*store, text func(*store) string, sep string) string {
	parts := make([]string, len(stores))
	for i, s := range stores {
		parts[i] = text(s)
	}
	return strings.Join(parts, sep)
}

// The provider knows its own tickets by what was typed.
var _ provider.Owner = (*Provider)(nil)

// Owns reports whether what was typed is the ID of a ticket in one of the
// provider's projects, or a key or a link to a file with the prefix of
// one. A bare number is not owned, and neither is a link to a web page or
// the ID of a ticket in a project the provider does not have.
func (p *Provider) Owns(input string) bool {
	in := strings.TrimSpace(input)
	if _, _, ok := p.split(in); ok {
		return true
	}
	if _, ok := p.stranger(in); ok {
		return false
	}
	if strings.Contains(in, "://") && !strings.HasPrefix(strings.ToLower(in), "file://") {
		return false
	}
	key, err := provider.KeyRef(in, "")
	if err != nil {
		return false
	}
	prefix, _, _ := splitKey(key)
	return slices.ContainsFunc(p.stores, func(s *store) bool { return s.prefix() == prefix })
}

// done reports whether the status of a ticket counts as finished.
func done(t ticket.Ticket) bool { return t.Fields[FieldState].Text == StateDone }

// Search understands the queries of internal/query. The open tickets come
// sorted by priority, the highest first, then by age, the oldest first,
// then by the number in the key. The finished ones follow, the one changed
// last first. A ticket tq cannot read comes before them all.
func (p *Provider) Search(ctx context.Context, text string) ([]ticket.Ticket, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	terms, err := query.Parse(text)
	if err != nil {
		return nil, err
	}
	type hit struct {
		t ticket.Ticket
		r *record
	}
	var hits []hit
	for _, s := range p.stores {
		snap := s.load()
		for _, r := range snap.records {
			if t := s.ticket(r, snap.settings, false); query.Match(t, terms) {
				hits = append(hits, hit{t, r})
			}
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i].r, hits[j].r
		switch {
		case (a.fault != "") != (b.fault != ""):
			return a.fault != ""
		case a.fault != "":
			return false
		case done(hits[i].t) != done(hits[j].t):
			return done(hits[j].t)
		case done(hits[i].t) && !a.updated.Equal(b.updated):
			return a.updated.After(b.updated)
		case a.priority != b.priority:
			return a.priority < b.priority
		case !a.created.Equal(b.created):
			return a.created.Before(b.created)
		}
		return a.number() < b.number()
	})
	out := make([]ticket.Ticket, len(hits))
	for i, h := range hits {
		out[i] = h.t
	}
	return out, nil
}

// SearchPage returns one page of what Search finds. The cursor is the
// number of tickets to skip.
func (p *Provider) SearchPage(ctx context.Context, query, cursor string, limit int) (provider.Page, error) {
	all, err := p.Search(ctx, query)
	if err != nil {
		return provider.Page{}, err
	}
	skip := 0
	if cursor != "" {
		if skip, err = strconv.Atoi(cursor); err != nil || skip < 0 {
			return provider.Page{}, fmt.Errorf("bad cursor %q", cursor)
		}
	}
	page := provider.Page{Total: len(all)}
	skip = min(skip, len(all))
	end := min(skip+max(limit, 1), len(all))
	page.Tickets = all[skip:end]
	if end < len(all) {
		page.Next = strconv.Itoa(end)
	}
	return page, nil
}

// lookup finds the ticket with an ID in the files as they are now.
func (p *Provider) lookup(id string) (*store, *snapshot, *record, error) {
	s, key, ok := p.split(id)
	if !ok {
		return nil, nil, nil, fmt.Errorf("%q is not the ID of a local ticket", id)
	}
	snap := s.load()
	r := snap.find(key)
	if r == nil {
		return nil, nil, nil, fmt.Errorf("ticket %s not found in %s", key, s.proj.Name)
	}
	return s, snap, r, nil
}

// Get returns one ticket in full.
func (p *Provider) Get(ctx context.Context, id string) (ticket.Ticket, error) {
	t, _, err := p.Load(ctx, id)
	return t, err
}

// Transitions offers every status of the project other than the one the
// ticket has.
func (p *Provider) Transitions(ctx context.Context, id string) ([]ticket.Transition, error) {
	_, trs, err := p.Load(ctx, id)
	return trs, err
}

// The provider reads a ticket and its moves from one read of the files.
var _ provider.Loader = (*Provider)(nil)

// Load returns a ticket in full and the moves open to it. A ticket tq
// cannot read has no moves.
func (p *Provider) Load(ctx context.Context, id string) (ticket.Ticket, []ticket.Transition, error) {
	if err := ctx.Err(); err != nil {
		return ticket.Ticket{}, nil, err
	}
	s, snap, r, err := p.lookup(id)
	if err != nil {
		return ticket.Ticket{}, nil, err
	}
	t := s.ticket(r, snap.settings, true)
	if r.fault != "" {
		return t, nil, nil
	}
	return t, transitions(t, snap.settings), nil
}

// Me is nobody: the files have no users.
func (p *Provider) Me(context.Context) (ticket.User, error) { return ticket.User{}, nil }

// Users lists nobody.
func (p *Provider) Users(context.Context, string, string) ([]ticket.User, error) { return nil, nil }

// FieldLabels names the fields tq works out for a ticket.
func (p *Provider) FieldLabels(context.Context) (map[string]string, error) {
	return map[string]string{FieldTags: "Tags", FieldState: "State", FieldProject: "Project"}, nil
}

// The provider searches the tags its tickets use.
var _ provider.Suggester = (*Provider)(nil)

// Suggest searches the values the tickets of every project have in a
// field that holds a list, such as the tags: each value that contains
// query, the one most tickets have first.
func (p *Provider) Suggest(ctx context.Context, _, field, query string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	count := map[string]int{}
	for _, s := range p.stores {
		snap := s.load()
		for _, r := range snap.records {
			if r.fault != "" {
				continue
			}
			for _, item := range s.ticket(r, snap.settings, false).Fields[field].Items {
				if strings.Contains(strings.ToLower(item), q) {
					count[item]++
				}
			}
		}
	}
	out := make([]string, 0, len(count))
	for item := range count {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if count[out[i]] != count[out[j]] {
			return count[out[i]] > count[out[j]]
		}
		return out[i] < out[j]
	})
	return out, nil
}

// The provider says when its files have changed.
var _ provider.Watcher = (*Provider)(nil)

// Stamp is a hash of the name, size and time of change of config.toml,
// tickets.toml and each ticket file, for every project. It reads no file.
func (p *Provider) Stamp(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	h := sha256.New()
	for _, s := range p.stores {
		fmt.Fprintf(h, "%s\x00%s\n", s.proj.ID, s.stamp())
	}
	return hex.EncodeToString(h.Sum(nil)[:12]), nil
}
