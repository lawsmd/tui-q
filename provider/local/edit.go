package local

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/ticket"
)

func init() {
	provider.Register(Kind, func(cfg provider.Config) (provider.Provider, error) {
		if cfg.BaseURL == "" {
			return nil, fmt.Errorf("local: [provider] base_url names no folder")
		}
		return Open(Project{Dir: cfg.BaseURL}), nil
	})
}

// The provider reads and writes tickets, and takes comments.
var (
	_ provider.Provider  = (*Provider)(nil)
	_ provider.Commenter = (*Provider)(nil)
)

// change rewrites the ticket with an ID through edit.
func (p *Provider) change(ctx context.Context, id string, edit func(*draft) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s, key, ok := p.split(id)
	if !ok {
		return fmt.Errorf("%q is not the ID of a local ticket", id)
	}
	return s.change(key, p.beforeWrite, edit)
}

// Transition sets the status to one of the statuses of the project.
func (p *Provider) Transition(ctx context.Context, id string, tr ticket.Transition, _ map[string]ticket.Value) error {
	to := strings.TrimSpace(tr.To)
	if to == "" {
		to = strings.TrimSpace(tr.ID)
	}
	return p.change(ctx, id, func(d *draft) error {
		status, err := d.settings.status(to)
		if err != nil {
			return err
		}
		d.raw[keyStatus] = status
		return nil
	})
}

// status returns the status of the project that name is, compared without
// regard to case.
func (s Settings) status(name string) (string, error) {
	i := indexFold(s.Statuses, name)
	if i < 0 {
		return "", fmt.Errorf("%q is not a status of %s (%s)", name, s.Name, strings.Join(s.Statuses, ", "))
	}
	return s.Statuses[i], nil
}

// errAssignee is the answer to every try at giving a ticket to someone.
var errAssignee = errors.New("local tickets have no assignee")

// Assign fails: local tickets have no assignee.
func (p *Provider) Assign(context.Context, string, string) error { return errAssignee }

// UpdateField writes the title, the priority, the description, the tags or
// a custom field that holds text or a list. A custom field the ticket does
// not have yet is added.
func (p *Provider) UpdateField(ctx context.Context, id, field string, v ticket.Value) error {
	var set func(*draft) error
	switch field {
	case ticket.FieldAssignee:
		return errAssignee
	case ticket.FieldKey, ticket.FieldStatus, ticket.FieldCreated, ticket.FieldUpdated, FieldState, FieldProject, keyComment:
		return fmt.Errorf("field %q cannot be edited directly", field)
	case ticket.FieldTitle:
		title := oneLine(v.String())
		if title == "" {
			return fmt.Errorf("a ticket needs a title")
		}
		set = func(d *draft) error { d.raw[keyTitle] = title; return nil }
	case ticket.FieldPriority:
		n, err := priority(v.String())
		if err != nil {
			return err
		}
		set = func(d *draft) error { d.raw[keyPriority] = n; return nil }
	case ticket.FieldBody:
		body := v.String()
		set = func(d *draft) error { d.body = &body; return nil }
	case FieldTags:
		set = func(d *draft) error { d.raw[keyTags] = tagList(v); return nil }
	case "":
		return fmt.Errorf("no field to edit")
	default:
		set = func(d *draft) error {
			old, has := d.raw[field]
			_, isText := old.(string)
			_, isList := stringList(old)
			switch {
			case has && !isText && !isList:
				return fmt.Errorf("field %q holds neither text nor a list of strings, and tq does not change it: edit the file", field)
			case isList || (!has && v.Items != nil):
				d.raw[field] = tagList(v)
			default:
				d.raw[field] = clean(v.String())
			}
			return nil
		}
	}
	return p.change(ctx, id, set)
}

// priority reads a priority from 1 to 5.
func priority(text string) (int64, error) {
	n, ok := priorityOf(text)
	if !ok {
		return 0, fmt.Errorf("priority %q is not a number from 1 to 5", text)
	}
	return int64(n), nil
}

// clean makes text safe to write: a file holds UTF-8 and nothing else.
func clean(s string) string { return strings.ToValidUTF8(s, string(rune(0xFFFD))) }

// oneLine is text on one line, with single spaces.
func oneLine(s string) string { return strings.Join(strings.Fields(clean(s)), " ") }

// tagList is the items of a value as tq writes a list: each one trimmed,
// and none empty or given twice. A value with text and no items is read
// as items between commas.
func tagList(v ticket.Value) []any {
	items := v.Items
	if items == nil && v.Text != "" {
		items = strings.Split(v.Text, ",")
	}
	out := []any{}
	for _, item := range items {
		if item = oneLine(item); item != "" && !slices.Contains(out, any(item)) {
			out = append(out, item)
		}
	}
	return out
}

// CommentFormat is Markdown, which is what the files hold.
func (p *Provider) CommentFormat() string { return provider.CommentMarkdown }

// CommentKinds is empty: a local comment has one kind.
func (p *Provider) CommentKinds() []provider.CommentKind { return nil }

// AddComment adds a comment with the time and no author, which the
// interface shows as written by "me".
func (p *Provider) AddComment(ctx context.Context, id, _, body string) error {
	text := storedBody(body)
	if text == "" {
		return errNoText
	}
	return p.change(ctx, id, func(d *draft) error {
		d.comment(text)
		return nil
	})
}

var errNoText = errors.New("a comment needs text")

// comment adds a comment with the time after the others of the ticket.
func (d *draft) comment(text string) {
	comments, _ := tableList(d.raw[keyComment])
	d.raw[keyComment] = append(slices.Clone(comments), map[string]any{keyAt: now(), keyBody: text})
}

// OnCreate sets the function that is called after each ticket is made,
// with the project it was made in. The caller uses it to list a folder
// whose first ticket this was.
func (p *Provider) OnCreate(fn func(Project)) {
	p.mu.Lock()
	p.created = fn
	p.mu.Unlock()
}

// The values Create takes beyond the fields NewFields asks for. A command
// line passes them.
const (
	// FieldLayout is where the ticket goes: LayoutList or LayoutFile. It
	// wins over the "new" setting of the project.
	FieldLayout = "layout"
)

// The provider makes tickets.
var _ provider.Creator = (*Provider)(nil)

// NewFields asks for a title and a priority, and before them for the
// project when the provider has more than one.
func (p *Provider) NewFields(ctx context.Context) ([]ticket.FieldSpec, map[string]ticket.Value, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	specs := []ticket.FieldSpec{
		{Name: ticket.FieldTitle, Label: "Title", Kind: ticket.KindText, Required: true},
		{Name: ticket.FieldPriority, Label: "Priority", Kind: ticket.KindSelect, Required: true, Options: priorities()},
	}
	defaults := map[string]ticket.Value{ticket.FieldPriority: ticket.Text(strconv.Itoa(defaultPriority))}
	if len(p.stores) > 1 {
		options := p.projectOptions()
		specs = append([]ticket.FieldSpec{
			{Name: FieldProject, Label: "Project", Kind: ticket.KindSelect, Required: true, Options: options},
		}, specs...)
		defaults[FieldProject] = ticket.Value{Text: options[0].Name, ID: options[0].ID}
	}
	return specs, defaults, nil
}

// projectOptions lists the projects a new ticket can go in. Two projects
// with one name are told apart by their IDs.
func (p *Provider) projectOptions() []ticket.Option {
	count := map[string]int{}
	for _, s := range p.stores {
		count[s.proj.Name]++
	}
	out := make([]ticket.Option, len(p.stores))
	for i, s := range p.stores {
		out[i] = ticket.Option{ID: s.proj.ID, Name: s.proj.Name}
		if count[s.proj.Name] > 1 {
			out[i].Name += " (" + s.proj.ID + ")"
		}
	}
	return out
}

// target returns the project a new ticket goes in: the one the value
// names by ID or by the name NewFields offered, or the only one.
func (p *Provider) target(v ticket.Value) (*store, error) {
	if len(p.stores) == 1 && v.ID == "" && v.Text == "" {
		return p.stores[0], nil
	}
	if len(p.stores) == 0 {
		return nil, fmt.Errorf("no folder with local tickets is listed")
	}
	for _, id := range []string{v.ID, v.Text} {
		if s := p.store(id); s != nil && id != "" {
			return s, nil
		}
	}
	for i, o := range p.projectOptions() {
		if v.Text != "" && o.Name == v.Text {
			return p.stores[i], nil
		}
	}
	if v.ID == "" && v.Text == "" {
		return nil, fmt.Errorf("a new ticket needs a project")
	}
	return nil, fmt.Errorf("no project %q", v.String())
}

// Create makes a ticket from a title and a priority, in the project named
// when the provider has several. It also takes a status, tags, a body and
// FieldLayout. The key is the prefix of the project and the number after
// the highest one any ticket of the project has with that prefix. The
// .tq folder is made when the ticket is the first of its folder.
func (p *Provider) Create(ctx context.Context, values map[string]ticket.Value) (ticket.Ticket, error) {
	if err := ctx.Err(); err != nil {
		return ticket.Ticket{}, err
	}
	s, err := p.target(values[FieldProject])
	if err != nil {
		return ticket.Ticket{}, err
	}
	key, err := s.create(values, p.beforeWrite)
	if err != nil {
		return ticket.Ticket{}, err
	}
	p.mu.Lock()
	created := p.created
	p.mu.Unlock()
	if created != nil {
		created(s.proj)
	}
	t, err := p.Get(ctx, s.id(key))
	if err != nil {
		// The ticket is made. One that cannot be read back is still named.
		return ticket.Ticket{ID: s.id(key), Key: key}, nil
	}
	return t, nil
}

// create writes a new ticket and returns its key.
func (s *store) create(values map[string]ticket.Value, hook func(string)) (string, error) {
	set, err := ReadSettings(s.proj.Dir)
	if err != nil {
		return "", err
	}
	raw := map[string]any{}
	if raw[keyTitle] = oneLine(values[ticket.FieldTitle].String()); raw[keyTitle] == "" {
		return "", fmt.Errorf("a ticket needs a title")
	}
	raw[keyStatus] = set.Statuses[0]
	if v, ok := values[ticket.FieldStatus]; ok && v.String() != "" {
		if raw[keyStatus], err = set.status(strings.TrimSpace(v.String())); err != nil {
			return "", err
		}
	}
	raw[keyPriority] = int64(defaultPriority)
	if v, ok := values[ticket.FieldPriority]; ok && v.String() != "" {
		if raw[keyPriority], err = priority(v.String()); err != nil {
			return "", err
		}
	}
	if tags := tagList(values[FieldTags]); len(tags) > 0 {
		raw[keyTags] = tags
	}
	raw[keyCreated] = now()
	raw[keyUpdated] = raw[keyCreated]
	body := storedBody(values[ticket.FieldBody].String())
	layout := set.New
	if v := strings.TrimSpace(values[FieldLayout].String()); v != "" {
		layout = v
	}
	if layout != LayoutList && layout != LayoutFile {
		return "", fmt.Errorf("layout %q is not %q or %q", layout, LayoutList, LayoutFile)
	}

	dir := s.path()
	if layout == LayoutFile {
		dir = s.path(filesDir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	s.writing.Lock()
	defer s.writing.Unlock()
	unlock, err := lock(s.path())
	if err != nil {
		return "", err
	}
	defer unlock()
	defer s.forget()

	path := s.path(listFile)
	for range attempts {
		snap := s.read()
		if snap.list != nil && snap.list.fault != "" {
			// The keys in the file are not known, and one may be the next.
			return "", fmt.Errorf("%s cannot be read (%s): fix it before adding a ticket", path, snap.list.fault)
		}
		number := 0
		for _, r := range snap.records {
			if prefix, n, ok := splitKey(r.claims); ok && prefix == set.Prefix {
				number = max(number, n)
			}
		}
		key := set.Prefix + "-" + strconv.Itoa(number+1)

		if layout == LayoutFile {
			path = s.path(filesDir, key+fileExt)
			done, err := createFile(path, raw, body)
			if err != nil {
				return "", fmt.Errorf("%s: %w", path, err)
			}
			if done {
				return key, nil
			}
			continue
		}

		raw[keyKey] = key
		delete(raw, keyBody)
		if body != "" {
			raw[keyBody] = body
		}
		out, err := appendEntry(snap.list, raw)
		if err != nil {
			return "", fmt.Errorf("%s: %w", path, err)
		}
		if hook != nil {
			hook(path)
		}
		done, err := commit(snap.list, path, out)
		if err != nil {
			return "", err
		}
		if done {
			return key, nil
		}
	}
	return "", errBusy(path)
}

// appendEntry returns the text of the list file with a new entry after
// the last line, and every byte before it kept. src is nil when there is
// no list file yet.
func appendEntry(src *source, raw map[string]any) (string, error) {
	var text string
	var want []map[string]any
	if src != nil {
		text, want = string(src.data), slices.Clone(src.tickets)
		if _, err := blocks(text, len(src.tickets)); err != nil {
			return "", err
		}
	}
	eol := newline(text)
	block, err := render(raw, true, eol)
	if err != nil {
		return "", err
	}
	out := text
	if strings.TrimSpace(strings.TrimPrefix(text, bom)) != "" {
		if !strings.HasSuffix(out, "\n") {
			out += eol
		}
		out += eol
	}
	out += block
	return out, checkList(out, append(want, raw))
}

// createFile writes a new ticket file, and reports false when a file of
// that name is already there.
func createFile(path string, raw map[string]any, body string) (bool, error) {
	front, err := render(raw, false, "\n")
	if err != nil {
		return false, err
	}
	out := fence + "\n" + front + fence + "\n"
	if body != "" {
		body = "\n" + body
	}
	out += body
	if err := checkFile(out, raw, body); err != nil {
		return false, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = f.WriteString(out)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return false, err
	}
	return true, nil
}
