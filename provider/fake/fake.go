// Package fake is an in-memory provider with fixture tickets. The stock
// binary and the UI tests run against it, so the interface can be built and
// tried with no network and no account.
package fake

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lawsmd/tui-q/internal/query"
	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/ticket"
)

// Kind is the profile value that selects this provider.
const Kind = "fake"

func init() {
	provider.Register(Kind, func(cfg provider.Config) (provider.Provider, error) {
		kinds, err := provider.PickKinds(cfg.CommentKinds,
			provider.CommentKind{ID: provider.KindPublic, Name: "public"},
			provider.CommentKind{ID: provider.KindInternal, Name: "internal"})
		if err != nil {
			return nil, fmt.Errorf("fake: %w", err)
		}
		p := New(300 * time.Millisecond)
		p.Kinds = kinds
		return p, nil
	})
}

// Statuses are the workflow states of the fixture tickets, in order.
var Statuses = []string{"Open", "In progress", "Waiting", "Done"}

// Priorities are the values of the priority field.
var Priorities = []string{"Low", "Medium", "High"}

// People are the users a fixture ticket can be assigned to. The first is
// the one the fake credentials belong to.
var People = []string{"sam", "alex", "jo"}

// Resolutions are the values the transition to Done asks for.
var Resolutions = []string{"Fixed", "Won't fix"}

// FieldResolution is the field the transition to Done requires.
const FieldResolution = "resolution"

// FieldParent is the field that holds the parent of a ticket. Any other
// fixture ticket can be the parent.
const FieldParent = "parent"

func options(names []string) []ticket.Option {
	out := make([]ticket.Option, len(names))
	for i, name := range names {
		out[i] = ticket.Option{ID: name, Name: name}
	}
	return out
}

// editable is the edit description every fixture ticket carries.
func editable() []ticket.FieldSpec {
	return []ticket.FieldSpec{
		{Name: ticket.FieldAssignee, Label: "Assignee", Kind: ticket.KindUser},
		{Name: "labels", Label: "Labels", Kind: ticket.KindTags},
		{Name: FieldParent, Label: "Parent", Kind: ticket.KindTicket},
		{Name: ticket.FieldPriority, Label: "Priority", Kind: ticket.KindSelect, Required: true, Options: options(Priorities)},
		{Name: ticket.FieldTitle, Label: "Title", Kind: ticket.KindText, Required: true},
		// The description is kept as Markdown, so a profile can have it
		// edited in place.
		{Name: ticket.FieldBody, Label: "Description", Kind: ticket.KindMarkdown},
	}
}

// Provider serves the fixture tickets. Delay is added to every call so the
// status bar and write lock can be seen working.
type Provider struct {
	Delay time.Duration
	// FailWrites, when set, is returned by every call that would change
	// a ticket.
	FailWrites error
	// Kinds are the kinds of comment the comment box offers.
	Kinds []provider.CommentKind

	mu      sync.Mutex
	tickets []ticket.Ticket
	// touches holds the latest change made by the first of People to each
	// ticket, by ticket ID.
	touches map[string]touch
	// pictures holds the files added with comments, by attachment ID.
	pictures map[string][]byte
	// touched counts the changes made through Touch and Edit.
	touched int
}

// touch is one change the fake keeps for Recent.
type touch struct {
	at         time.Time
	kind, what string
}

// New returns a Provider holding a fresh copy of the fixtures.
func New(delay time.Duration) *Provider {
	return &Provider{Delay: delay, tickets: fixtures(), touches: fixtureTouches()}
}

// touch records a change made to a ticket by the first of People. The
// caller holds mu.
func (p *Provider) touch(id, kind, what string) {
	p.touches[id] = touch{at: time.Now(), kind: kind, what: what}
}

func (p *Provider) wait(ctx context.Context) error {
	if p.Delay <= 0 {
		return ctx.Err()
	}
	select {
	case <-time.After(p.Delay):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Search understands the queries of internal/query: an empty one (every
// ticket), or "name=value" and "name!=value" terms joined by "and".
func (p *Provider) Search(ctx context.Context, text string) ([]ticket.Ticket, error) {
	if err := p.wait(ctx); err != nil {
		return nil, err
	}
	terms, err := query.Parse(text)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []ticket.Ticket
	for _, t := range p.tickets {
		if query.Match(t, terms) {
			out = append(out, t)
		}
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

// Resolve reads a ticket key. A bare number is taken to be in the demo
// project.
func (p *Provider) Resolve(input string) (string, error) {
	return provider.KeyRef(input, "DEMO")
}

func (p *Provider) find(id string) (*ticket.Ticket, error) {
	for i := range p.tickets {
		if p.tickets[i].ID == id {
			return &p.tickets[i], nil
		}
	}
	return nil, fmt.Errorf("ticket %s not found", id)
}

// Get returns one ticket.
func (p *Provider) Get(ctx context.Context, id string) (ticket.Ticket, error) {
	if err := p.wait(ctx); err != nil {
		return ticket.Ticket{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	t, err := p.find(id)
	if err != nil {
		return ticket.Ticket{}, err
	}
	out := *t
	out.Editable = editable()
	// A link says what the ticket at its other end is now.
	out.Links = nil
	for _, l := range linked[t.ID] {
		if o, err := p.find(l.ID); err == nil {
			l.Title, l.Status, l.Type, l.URL = o.Title, o.Status, o.Type, o.URL
		}
		out.Links = append(out.Links, l)
	}
	return out, nil
}

// Transitions offers every status other than the current one. The move to
// Done asks for a resolution.
func (p *Provider) Transitions(ctx context.Context, id string) ([]ticket.Transition, error) {
	if err := p.wait(ctx); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	t, err := p.find(id)
	if err != nil {
		return nil, err
	}
	var out []ticket.Transition
	for i, s := range Statuses {
		if s != t.Status {
			tr := ticket.Transition{ID: fmt.Sprint(i), Name: s, To: s}
			if s == "Done" {
				tr.Fields = []ticket.FieldSpec{{
					Name: FieldResolution, Label: "Resolution", Kind: ticket.KindSelect,
					Required: true, Options: options(Resolutions),
				}}
			}
			out = append(out, tr)
		}
	}
	return out, nil
}

// Transition sets the status.
func (p *Provider) Transition(ctx context.Context, id string, tr ticket.Transition, fields map[string]ticket.Value) error {
	if err := p.wait(ctx); err != nil {
		return err
	}
	if p.FailWrites != nil {
		return p.FailWrites
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	t, err := p.find(id)
	if err != nil {
		return err
	}
	if tr.To == "Done" {
		resolution := fields[FieldResolution]
		if resolution.String() == "" {
			return fmt.Errorf("a resolution is required to move %s to Done", id)
		}
		if t.Fields == nil {
			t.Fields = map[string]ticket.Value{}
		}
		t.Fields[FieldResolution] = resolution
	}
	p.touch(id, provider.ChangeStatus, t.Status+" → "+tr.To)
	t.Status = tr.To
	t.Updated = time.Now()
	return nil
}

// Assign sets the assignee; the user ID is used as the display name.
func (p *Provider) Assign(ctx context.Context, id, userID string) error {
	if err := p.wait(ctx); err != nil {
		return err
	}
	if p.FailWrites != nil {
		return p.FailWrites
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	t, err := p.find(id)
	if err != nil {
		return err
	}
	p.touch(id, provider.ChangeAssignee, "Assignee "+t.Assignee+" → "+userID)
	t.Assignee = userID
	t.Updated = time.Now()
	return nil
}

// UpdateField writes a built-in or custom field.
func (p *Provider) UpdateField(ctx context.Context, id, field string, v ticket.Value) error {
	if err := p.wait(ctx); err != nil {
		return err
	}
	if p.FailWrites != nil {
		return p.FailWrites
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	t, err := p.find(id)
	if err != nil {
		return err
	}
	switch field {
	case ticket.FieldAssignee:
		p.touch(id, provider.ChangeAssignee, "Assignee "+t.Assignee+" → "+v.ID)
		t.Assignee = v.ID
	case ticket.FieldTitle:
		t.Title = v.String()
	case ticket.FieldPriority:
		t.Priority = v.String()
	case ticket.FieldBody:
		t.Body = v.String()
	case ticket.FieldKey, ticket.FieldStatus, ticket.FieldCreated, ticket.FieldUpdated:
		return fmt.Errorf("field %q cannot be edited directly", field)
	default:
		if t.Fields == nil {
			t.Fields = map[string]ticket.Value{}
		}
		if field == "labels" {
			p.touch(id, provider.ChangeTags, "Labels "+t.Fields[field].String()+" → "+v.String())
		}
		if field == FieldParent && v.ID != "" {
			// The value is kept as the platform would show it.
			parent, err := p.find(v.ID)
			if err != nil || parent.ID == id {
				return fmt.Errorf("%s cannot be the parent of %s", v.ID, id)
			}
			v.Text = parent.Key + "  " + parent.Title
		}
		t.Fields[field] = v
	}
	t.Updated = time.Now()
	return nil
}

// CommentFormat is Markdown, the form the fixtures hold comments in.
func (p *Provider) CommentFormat() string { return provider.CommentMarkdown }

// CommentKinds are the kinds in Kinds.
func (p *Provider) CommentKinds() []provider.CommentKind { return p.Kinds }

// AddComment adds a comment written by the first of People. An internal
// one is marked as such.
func (p *Provider) AddComment(ctx context.Context, id, kind, body string) error {
	if err := p.wait(ctx); err != nil {
		return err
	}
	if p.FailWrites != nil {
		return p.FailWrites
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	t, err := p.find(id)
	if err != nil {
		return err
	}
	now := time.Now()
	if kind != provider.KindInternal {
		kind = ""
	}
	// A new slice, so that a copy of the ticket handed out earlier keeps
	// the comments it had.
	t.Comments = append(append([]ticket.Comment(nil), t.Comments...),
		ticket.Comment{Author: People[0], Created: now, Body: body, Kind: kind})
	t.Updated = now
	return nil
}

// The provider reads attachments.
var _ provider.AttachmentReader = (*Provider)(nil)

// ReadAttachment returns the picture of PictureTicket.
func (p *Provider) ReadAttachment(ctx context.Context, a ticket.Attachment) (io.ReadCloser, error) {
	if err := p.wait(ctx); err != nil {
		return nil, err
	}
	p.mu.Lock()
	data, ok := p.pictures[a.ID]
	p.mu.Unlock()
	if !ok && a.ID == screenshot.ID {
		data, ok = picture(), true
	}
	if !ok {
		return nil, fmt.Errorf("attachment %s not found", a.ID)
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

// The provider takes pictures with a comment.
var _ provider.PictureCommenter = (*Provider)(nil)

// AddPictureComment keeps the pictures in memory and adds a comment that
// shows them.
func (p *Provider) AddPictureComment(ctx context.Context, report func(string), id, kind, body string, pictures []provider.NewPicture) error {
	var added []ticket.Attachment
	files := map[string][]byte{}
	for _, pic := range pictures {
		report("attaching " + pic.Name)
		data, err := os.ReadFile(pic.Path)
		if err != nil {
			return err
		}
		a := ticket.Attachment{ID: id + "-" + pic.Name, Name: pic.Name, MIME: pic.MIME, Size: int64(len(data))}
		added, files[a.ID] = append(added, a), data
		body = strings.ReplaceAll(body, "![]("+pic.Name+")", a.Ref())
	}
	report("sending it")
	if err := p.AddComment(ctx, id, kind, body); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pictures == nil {
		p.pictures = map[string][]byte{}
	}
	maps.Copy(p.pictures, files)
	t, err := p.find(id)
	if err != nil {
		return err
	}
	t.Attachments = append(slices.Clone(t.Attachments), added...)
	return nil
}

// Me is the first of People.
func (p *Provider) Me(ctx context.Context) (ticket.User, error) {
	if err := p.wait(ctx); err != nil {
		return ticket.User{}, err
	}
	return ticket.User{ID: People[0], Name: People[0]}, nil
}

// Users lists the People whose names contain query.
func (p *Provider) Users(ctx context.Context, _, query string) ([]ticket.User, error) {
	if err := p.wait(ctx); err != nil {
		return nil, err
	}
	var out []ticket.User
	for _, name := range People {
		if strings.Contains(name, strings.ToLower(strings.TrimSpace(query))) {
			out = append(out, ticket.User{ID: name, Name: name})
		}
	}
	return out, nil
}

// Suggest searches the labels the fixtures use, for the "labels" field:
// each label that contains query once, in alphabetical order.
func (p *Provider) Suggest(ctx context.Context, _, field, query string) ([]string, error) {
	if err := p.wait(ctx); err != nil {
		return nil, err
	}
	if field != "labels" {
		return nil, nil
	}
	q := strings.ToLower(strings.TrimSpace(query))
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, t := range p.tickets {
		for _, label := range t.Fields["labels"].Items {
			if strings.Contains(strings.ToLower(label), q) && !slices.Contains(out, label) {
				out = append(out, label)
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

// The provider searches the tickets a parent can be.
var _ provider.Finder = (*Provider)(nil)

// Find searches the tickets that can be the parent of a ticket, for the
// parent field: every other ticket whose key or title contains query, in
// the order of the fixtures.
func (p *Provider) Find(ctx context.Context, id, field, query string) ([]ticket.Ticket, error) {
	if err := p.wait(ctx); err != nil {
		return nil, err
	}
	if field != FieldParent {
		return nil, nil
	}
	q := strings.ToLower(strings.TrimSpace(query))
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []ticket.Ticket
	for _, t := range p.tickets {
		if t.ID != id && strings.Contains(strings.ToLower(t.Key+" "+t.Title), q) {
			out = append(out, ticket.Ticket{ID: t.ID, Key: t.Key, Title: t.Title, Status: t.Status, Type: t.Type, URL: t.URL})
		}
	}
	return out, nil
}

// FieldLabels has nothing to add: the fixtures have no platform names.
func (p *Provider) FieldLabels(context.Context) (map[string]string, error) {
	return nil, nil
}

// The provider lists the tickets changed lately.
var _ provider.RecentReader = (*Provider)(nil)

// Recent returns the tickets with a change kept since the given time.
func (p *Provider) Recent(ctx context.Context, since time.Time) ([]provider.Touch, error) {
	if err := p.wait(ctx); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []provider.Touch
	for _, t := range p.tickets {
		if tc, ok := p.touches[t.ID]; ok && !tc.at.Before(since) {
			out = append(out, provider.Touch{Ticket: t, At: tc.at, Kind: tc.kind, What: tc.what})
		}
	}
	return out, nil
}

// The provider makes tickets, and says when its tickets have changed.
var (
	_ provider.Creator = (*Provider)(nil)
	_ provider.Watcher = (*Provider)(nil)
)

// Types are the kinds of ticket a new one can be.
var Types = []string{"Bug", "Task"}

// NewFields asks for a title, a type and a priority.
func (p *Provider) NewFields(ctx context.Context) ([]ticket.FieldSpec, map[string]ticket.Value, error) {
	if err := p.wait(ctx); err != nil {
		return nil, nil, err
	}
	specs := []ticket.FieldSpec{
		{Name: ticket.FieldTitle, Label: "Title", Kind: ticket.KindText, Required: true},
		{Name: ticket.FieldType, Label: "Type", Kind: ticket.KindSelect, Required: true, Options: options(Types)},
		{Name: ticket.FieldPriority, Label: "Priority", Kind: ticket.KindSelect, Required: true, Options: options(Priorities)},
	}
	defaults := map[string]ticket.Value{
		ticket.FieldType:     ticket.Text(Types[1]),
		ticket.FieldPriority: ticket.Text(Priorities[1]),
	}
	return specs, defaults, nil
}

// Create adds an open ticket with the next number of the demo project.
func (p *Provider) Create(ctx context.Context, values map[string]ticket.Value) (ticket.Ticket, error) {
	if err := p.wait(ctx); err != nil {
		return ticket.Ticket{}, err
	}
	if p.FailWrites != nil {
		return ticket.Ticket{}, p.FailWrites
	}
	title := strings.TrimSpace(values[ticket.FieldTitle].String())
	if title == "" {
		return ticket.Ticket{}, fmt.Errorf("a ticket needs a title")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, t := range p.tickets {
		if _, num, ok := strings.Cut(t.Key, "-"); ok {
			if v, err := strconv.Atoi(num); err == nil {
				n = max(n, v)
			}
		}
	}
	key := fmt.Sprintf("DEMO-%d", n+1)
	now := time.Now()
	t := ticket.Ticket{
		ID: key, Key: key, Title: title, Status: Statuses[0],
		Type:     values[ticket.FieldType].String(),
		Priority: values[ticket.FieldPriority].String(),
		URL:      "https://example.com/browse/" + key,
		Created:  now, Updated: now,
	}
	p.tickets = append(p.tickets, t)
	return t, nil
}

// Stamp is the number of tickets, the time of the latest change to one,
// and the number of calls to Touch.
func (p *Provider) Stamp(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var latest time.Time
	for _, t := range p.tickets {
		if t.Updated.After(latest) {
			latest = t.Updated
		}
	}
	return fmt.Sprintf("%d %d %d", len(p.tickets), latest.UnixNano(), p.touched), nil
}

// Touch changes the Stamp, as a change made by another program would. A
// test that changes a ticket through Edit calls it.
func (p *Provider) Touch() {
	p.mu.Lock()
	p.touched++
	p.mu.Unlock()
}

// Edit changes one ticket in place, as another program would: nothing
// tells the interface but the Stamp.
func (p *Provider) Edit(id string, change func(*ticket.Ticket)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	t, err := p.find(id)
	if err != nil {
		return err
	}
	change(t)
	p.touched++
	return nil
}
