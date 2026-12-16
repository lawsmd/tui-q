package local

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lawsmd/tui-q/ticket"
)

var ctx = context.Background()

// folder makes a project folder named name, with the given files in its
// .tq folder, and returns its path.
func folder(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(filepath.Join(dir, storeDir), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, text := range files {
		put(t, dir, rel, text)
	}
	return dir
}

// put writes one file of a project's .tq folder.
func put(t *testing.T, dir, rel, text string) {
	t.Helper()
	path := filepath.Join(dir, storeDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// get reads one file of a project's .tq folder.
func get(t *testing.T, dir, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, storeDir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func open(dir string) *Provider {
	return Open(Project{ID: "demo", Dir: dir, Name: "Demo"})
}

func search(t *testing.T, p *Provider, query string) []ticket.Ticket {
	t.Helper()
	list, err := p.Search(ctx, query)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func load(t *testing.T, p *Provider, id string) ticket.Ticket {
	t.Helper()
	got, err := p.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func keys(list []ticket.Ticket) string {
	out := make([]string, len(list))
	for i, t := range list {
		out[i] = t.Key
	}
	return strings.Join(out, " ")
}

// mixed is a project with tickets in the list and in files of their own.
var mixed = map[string]string{
	listFile: `# The short tasks.

[[ticket]]
key = "DEMO-1"
title = "Sweep the yard"
status = "In progress"
priority = 2
tags = ["outside", "tools"]
created = 2026-03-01T09:00:00Z
updated = 2026-03-02T10:30:00+01:00
body = """
Start at the gate.

Mind the "wet" paint.
"""

[[ticket.comment]]
at = 2026-03-02T10:30:00Z
by = "sam"
body = """
Half done.
"""

[[ticket.comment]]
at = 2026-03-03T08:00:00Z
body = "The rest tomorrow."

# Waiting on the paint.
[[ticket]]
key = "DEMO-2"
title = "Paint the gate"
`,
	"tickets/DEMO-3.md": `+++
title = "Plan the garden"
status = "Done"
priority = "1"
tags = ["outside"]
created = "2026-02-01T08:00:00Z"
updated = 2026-02-03

[[comment]]
at = 2026-02-02T12:00:00Z
by = "alex"
body = "Beds along the wall."
+++

# Plan

Beans, then peas.
`,
}

func TestBothLayoutsInOneProject(t *testing.T) {
	dir := folder(t, "demo", mixed)
	p := open(dir)

	list := search(t, p, "")
	if got := keys(list); got != "DEMO-1 DEMO-2 DEMO-3" {
		t.Fatalf("keys = %q", got)
	}
	for _, tk := range list {
		if tk.ID != "demo/"+tk.Key {
			t.Errorf("ID of %s = %q", tk.Key, tk.ID)
		}
		if len(tk.Comments) != 0 || len(tk.Editable) != 0 {
			t.Errorf("%s from a search is loaded in full", tk.Key)
		}
		if _, set := tk.Fields[FieldProject]; set || tk.Colour != "" {
			t.Errorf("%s of one project names its project", tk.Key)
		}
	}

	one := load(t, p, "demo/DEMO-1")
	if one.Title != "Sweep the yard" || one.Status != "In progress" || one.Priority != "2" {
		t.Fatalf("DEMO-1 = %+v", one)
	}
	if want := "Start at the gate.\n\nMind the \"wet\" paint."; one.Body != want {
		t.Fatalf("body = %q, want %q", one.Body, want)
	}
	if got := one.Fields[FieldTags].Items; !reflect.DeepEqual(got, []string{"outside", "tools"}) {
		t.Fatalf("tags = %v", got)
	}
	if !one.Created.Equal(time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)) || !one.Updated.Equal(time.Date(2026, 3, 2, 9, 30, 0, 0, time.UTC)) {
		t.Fatalf("times = %v, %v", one.Created, one.Updated)
	}
	if len(one.Comments) != 2 {
		t.Fatalf("comments = %+v", one.Comments)
	}
	if c := one.Comments[0]; c.Author != "sam" || c.Body != "Half done." || !c.Created.Equal(time.Date(2026, 3, 2, 10, 30, 0, 0, time.UTC)) {
		t.Fatalf("first comment = %+v", c)
	}
	if c := one.Comments[1]; c.Author != "me" || c.Body != "The rest tomorrow." {
		t.Fatalf("second comment = %+v", c)
	}
	if want := "file://"; !strings.HasPrefix(one.URL, want) || !strings.HasSuffix(one.URL, "/.tq/tickets.toml") {
		t.Fatalf("URL = %q", one.URL)
	}

	// A ticket that leaves fields out has the defaults, and the time its
	// file was last changed.
	two := load(t, p, "demo/DEMO-2")
	info, err := os.Stat(filepath.Join(dir, storeDir, listFile))
	if err != nil {
		t.Fatal(err)
	}
	if two.Status != "Open" || two.Priority != "3" || two.Body != "" || !two.Created.Equal(info.ModTime()) || !two.Updated.Equal(info.ModTime()) {
		t.Fatalf("DEMO-2 = %+v", two)
	}

	three := load(t, p, "demo/DEMO-3")
	if three.Title != "Plan the garden" || three.Status != "Done" || three.Priority != "1" {
		t.Fatalf("DEMO-3 = %+v", three)
	}
	if want := "# Plan\n\nBeans, then peas."; three.Body != want {
		t.Fatalf("body = %q, want %q", three.Body, want)
	}
	if !three.Created.Equal(time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)) || !three.Updated.Equal(time.Date(2026, 2, 3, 0, 0, 0, 0, time.Local)) {
		t.Fatalf("times = %v, %v", three.Created, three.Updated)
	}
	if len(three.Comments) != 1 || three.Comments[0].Author != "alex" || three.Comments[0].Body != "Beds along the wall." {
		t.Fatalf("comments = %+v", three.Comments)
	}
	if !strings.HasSuffix(three.URL, "/.tq/tickets/DEMO-3.md") {
		t.Fatalf("URL = %q", three.URL)
	}
}

func TestTimesInEveryForm(t *testing.T) {
	p := open(folder(t, "demo", map[string]string{
		listFile: `[[ticket]]
key = "DEMO-1"
created = 2026-03-01T09:00:00
updated = "2026-03-02"

[[ticket]]
key = "DEMO-2"
created = "2026-03-01 09:00:00"
updated = "2026-03-02T10:00:00+02:00"

[[ticket]]
key = "DEMO-3"
created = 09:00:00

[[ticket]]
key = "DEMO-4"
updated = "soon"

[[ticket]]
key = "DEMO-5"
created = 5

[[ticket]]
key = "DEMO-6"
comment = [{ at = "yesterday" }]

[[ticket]]
key = "DEMO-7"
comment = "Seen."
`,
	}))
	list := search(t, p, "")
	if got := keys(list); got != "tickets.toml#3 tickets.toml#4 tickets.toml#5 tickets.toml#6 tickets.toml#7 DEMO-1 DEMO-2" {
		t.Fatalf("keys = %q", got)
	}
	morning := time.Date(2026, 3, 1, 9, 0, 0, 0, time.Local)
	if tk := list[5]; !tk.Created.Equal(morning) || !tk.Updated.Equal(time.Date(2026, 3, 2, 0, 0, 0, 0, time.Local)) {
		t.Errorf("DEMO-1: %v, %v", tk.Created, tk.Updated)
	}
	if tk := list[6]; !tk.Created.Equal(morning) || !tk.Updated.Equal(time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("DEMO-2: %v, %v", tk.Created, tk.Updated)
	}
	for i, want := range []string{
		"DEMO-3: created is not a date", "DEMO-4: updated is not a date", "DEMO-5: created is not a date",
		"DEMO-6: comment 1: at is not a date and time",
		"DEMO-7: comment is not a list of tables: write each comment as a [[ticket.comment]] table",
	} {
		if !strings.Contains(list[i].Title, want) {
			t.Errorf("%s says %q, want %q", list[i].Key, list[i].Title, want)
		}
	}
}

func TestTicketsWrittenInlineAreRead(t *testing.T) {
	p := open(folder(t, "demo", map[string]string{
		listFile: `ticket = [
  { key = "DEMO-1", title = "One", comment = [{ at = 2026-03-01T09:00:00Z, body = "Seen." }] },
  { key = "DEMO-2", title = "Two", priority = 1 },
]
`,
	}))
	if got := keys(search(t, p, "")); got != "DEMO-2 DEMO-1" {
		t.Fatalf("keys = %q", got)
	}
	if one := load(t, p, "demo/DEMO-1"); one.Title != "One" || len(one.Comments) != 1 || one.Comments[0].Body != "Seen." {
		t.Fatalf("DEMO-1 = %+v", one)
	}
}

func TestLoadedTicketSaysWhatCanBeEdited(t *testing.T) {
	p := open(folder(t, "demo", mixed))
	one := load(t, p, "demo/DEMO-1")
	want := map[string]string{
		ticket.FieldTitle:    ticket.KindText,
		ticket.FieldPriority: ticket.KindSelect,
		FieldTags:            ticket.KindTags,
		ticket.FieldBody:     ticket.KindMarkdown,
	}
	if len(one.Editable) != len(want) {
		t.Fatalf("editable = %+v", one.Editable)
	}
	for _, spec := range one.Editable {
		if want[spec.Name] != spec.Kind {
			t.Errorf("%s has kind %q, want %q", spec.Name, spec.Kind, want[spec.Name])
		}
	}
	title, _ := one.Spec(ticket.FieldTitle)
	priority, _ := one.Spec(ticket.FieldPriority)
	if !title.Required || !priority.Required || len(priority.Options) != 5 || priority.Options[0].Name != "1" || priority.Options[4].ID != "5" {
		t.Fatalf("title = %+v, priority = %+v", title, priority)
	}
}

func TestCustomFields(t *testing.T) {
	p := open(folder(t, "demo", map[string]string{
		listFile: `[[ticket]]
key = "DEMO-1"
title = "One"
area = "kitchen"
rooms = ["hall", "stairs"]
none = []
estimate = 3
due = 2026-04-01
type = "Chore"
state = "hidden"

[ticket.where]
floor = 2
`,
	}))
	got := load(t, p, "demo/DEMO-1")
	if v := got.Fields["area"]; v.Text != "kitchen" {
		t.Errorf("area = %+v", v)
	}
	if v := got.Fields["rooms"]; !reflect.DeepEqual(v.Items, []string{"hall", "stairs"}) {
		t.Errorf("rooms = %+v", v)
	}
	if v := got.Fields["estimate"]; v.Text != "3" {
		t.Errorf("estimate = %+v", v)
	}
	if v := got.Fields["due"]; v.Text != "2026-04-01" {
		t.Errorf("due = %+v", v)
	}
	if v := got.Fields["where"]; v.Text != "{ floor = 2 }" {
		t.Errorf("where = %+v", v)
	}
	if got.Type != "Chore" {
		t.Errorf("type = %q", got.Type)
	}
	// A field tq works out wins over a key of the same name.
	if v := got.Fields[FieldState]; v.Text != StateOpen {
		t.Errorf("state = %+v", v)
	}
	kinds := map[string]string{}
	for _, spec := range got.Editable {
		kinds[spec.Name] = spec.Kind
	}
	for name, want := range map[string]string{
		"area": ticket.KindText, "rooms": ticket.KindTags, "none": ticket.KindTags, "type": ticket.KindText,
		"estimate": "", "due": "", "where": "", "state": "",
	} {
		if kinds[name] != want {
			t.Errorf("%s can be edited as %q, want %q", name, kinds[name], want)
		}
	}
}

func TestSearchSortsByPriorityThenAgeThenNumber(t *testing.T) {
	p := open(folder(t, "demo", map[string]string{
		listFile: `[[ticket]]
key = "DEMO-10"
title = "Same age, higher number"
created = 2026-01-05T00:00:00Z

[[ticket]]
key = "DEMO-9"
title = "Same age, lower number"
created = 2026-01-05T00:00:00Z

[[ticket]]
key = "DEMO-4"
title = "Older"
created = 2026-01-01T00:00:00Z

[[ticket]]
key = "DEMO-5"
title = "Low priority"
priority = 5
created = 2025-01-01T00:00:00Z
`,
		"tickets/DEMO-2.md": "+++\ntitle = \"Urgent\"\npriority = 1\ncreated = 2026-06-01T00:00:00Z\n+++\n",
	}))
	if got := keys(search(t, p, "")); got != "DEMO-2 DEMO-4 DEMO-9 DEMO-10 DEMO-5" {
		t.Fatalf("order = %q", got)
	}
	if got := keys(search(t, p, "priority=3")); got != "DEMO-4 DEMO-9 DEMO-10" {
		t.Fatalf("priority=3 gives %q", got)
	}

	page, err := p.SearchPage(ctx, "", "", 2)
	if err != nil || keys(page.Tickets) != "DEMO-2 DEMO-4" || page.Next != "2" || page.Total != 5 {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	page, err = p.SearchPage(ctx, "", "4", 2)
	if err != nil || keys(page.Tickets) != "DEMO-5" || page.Next != "" {
		t.Fatalf("last page = %+v, %v", page, err)
	}
	if _, err := p.SearchPage(ctx, "", "x", 2); err == nil {
		t.Fatal("a bad cursor gave no error")
	}
	if _, err := p.Search(ctx, "nonsense"); err == nil {
		t.Fatal("a bad query gave no error")
	}
}

func TestStateComesFromTheDoneStatuses(t *testing.T) {
	files := map[string]string{
		configFile: "statuses = [\"Open\", \"Shipped\", \"Dropped\"]\ndone = [\"Shipped\", \"Dropped\"]\n",
		listFile: `[[ticket]]
key = "DEMO-1"
title = "One"

[[ticket]]
key = "DEMO-2"
title = "Two"
status = "shipped"

[[ticket]]
key = "DEMO-3"
title = "Three"
status = "Dropped"

[[ticket]]
key = "DEMO-4"
title = "Four"
status = "Parked"
`,
	}
	p := open(folder(t, "demo", files))
	if got := keys(search(t, p, "state=open")); got != "DEMO-1 DEMO-4" {
		t.Fatalf("open = %q", got)
	}
	if got := keys(search(t, p, "state=done")); got != "DEMO-2 DEMO-3" {
		t.Fatalf("done = %q", got)
	}

	// With no setting, the last status is the one that means finished.
	delete(files, configFile)
	files[listFile] += "\n[[ticket]]\nkey = \"DEMO-5\"\ntitle = \"Five\"\nstatus = \"Done\"\n"
	p = open(folder(t, "demo", files))
	if got := keys(search(t, p, "state=done")); got != "DEMO-5" {
		t.Fatalf("done by default = %q", got)
	}
}

func TestTransitions(t *testing.T) {
	p := open(folder(t, "demo", mixed))
	names := func(id string) string {
		t.Helper()
		trs, err := p.Transitions(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, tr := range trs {
			if tr.ID != tr.Name || tr.To != tr.Name || len(tr.Fields) != 0 {
				t.Fatalf("transition = %+v", tr)
			}
			out = append(out, tr.Name)
		}
		return strings.Join(out, ", ")
	}
	if got := names("demo/DEMO-1"); got != "Open, Done" {
		t.Fatalf("moves from In progress = %q", got)
	}
	// A ticket with no status has the first one.
	if got := names("demo/DEMO-2"); got != "In progress, Done" {
		t.Fatalf("moves from no status = %q", got)
	}
	tk, trs, err := p.Load(ctx, "demo/DEMO-3")
	if err != nil || tk.Key != "DEMO-3" || len(trs) != 2 {
		t.Fatalf("Load = %+v, %+v, %v", tk, trs, err)
	}
	if _, err := p.Get(ctx, "demo/DEMO-99"); err == nil {
		t.Fatal("a ticket that is not there gave no error")
	}
}

// placeholder returns the ticket tq shows for something it cannot read.
func placeholder(t *testing.T, p *Provider, list []ticket.Ticket, key string) ticket.Ticket {
	t.Helper()
	for _, tk := range list {
		if tk.Key != key {
			continue
		}
		full, trs, err := p.Load(ctx, tk.ID)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if len(trs) != 0 || len(full.Editable) != 0 {
			t.Fatalf("%s can be moved or edited: %+v, %+v", key, trs, full.Editable)
		}
		if full.Title != tk.Title || !strings.Contains(full.Body, tk.Title) {
			t.Fatalf("%s: title %q, body %q", key, full.Title, full.Body)
		}
		return tk
	}
	t.Fatalf("no ticket %s in %q", key, keys(list))
	return ticket.Ticket{}
}

func TestBrokenTicketFilesBecomePlaceholders(t *testing.T) {
	p := open(folder(t, "demo", map[string]string{
		listFile:                 "[[ticket]]\nkey = \"DEMO-1\"\ntitle = \"Good\"\ncreated = 2026-01-01\n",
		"tickets/DEMO-2.md":      "+++\ntitle = \"Also good\"\ncreated = 2026-01-02\n+++\nText.\n",
		"tickets/DEMO-3.md":      "+++\ntitle = \n+++\n",
		"tickets/DEMO-4.md":      "+++\ntitle = \"No end\"\n",
		"tickets/DEMO-5.md":      "# Only Markdown\n",
		"tickets/DEMO-6.md":      "+++\nkey = \"DEMO-9\"\ntitle = \"Another key\"\n+++\n",
		"tickets/notes.md":       "+++\ntitle = \"No key in the name\"\n+++\n",
		"tickets/DEMO-7.md":      "+++\ntitle = \"Body in the wrong place\"\nbody = \"here\"\n+++\n",
		"tickets/DEMO-8.md":      "+++\ntitle = \"Bad priority\"\npriority = 9\n+++\n",
		"tickets/DEMO-1.md":      "+++\ntitle = \"Taken\"\n+++\n",
		"tickets/readme.txt":     "not a ticket\n",
		"tickets/.DEMO-20.md":    "a hidden file\n",
		"tickets/sub/DEMO-21.md": "+++\ntitle = \"In a folder\"\n+++\n",
	}))
	list := search(t, p, "")
	if got, want := keys(list), "DEMO-1.md DEMO-3.md DEMO-4.md DEMO-5.md DEMO-6.md DEMO-7.md DEMO-8.md notes.md DEMO-1 DEMO-2"; got != want {
		t.Fatalf("keys = %q, want %q", got, want)
	}
	for key, want := range map[string]string{
		"DEMO-1.md": "DEMO-1 is also the key of a ticket in tickets.toml",
		"DEMO-3.md": "toml:",
		"DEMO-4.md": "no closing line of +++",
		"DEMO-5.md": "does not begin with a line of +++",
		"DEMO-6.md": "key is \"DEMO-9\" and the file is named DEMO-6.md",
		"DEMO-7.md": "body is in the front matter",
		"DEMO-8.md": "priority 9 is not a number from 1 to 5",
		"notes.md":  "the name of the file is not a ticket key",
	} {
		tk := placeholder(t, p, list, key)
		if !strings.Contains(tk.Title, want) {
			t.Errorf("%s says %q, want %q", key, tk.Title, want)
		}
		if tk.ID != "demo/"+key || tk.Fields[FieldState].Text != StateOpen {
			t.Errorf("%s = %+v", key, tk)
		}
	}
	// The placeholders show in a queue of open tickets.
	if got := len(search(t, p, "state=open")); got != len(list) {
		t.Fatalf("open tickets = %d, want %d", got, len(list))
	}
}

func TestBrokenListEntriesBecomePlaceholders(t *testing.T) {
	p := open(folder(t, "demo", map[string]string{
		listFile: `[[ticket]]
key = "DEMO-1"
title = "Good"

[[ticket]]
title = "No key"

[[ticket]]
key = "DEMO-1"
title = "The same key"

[[ticket]]
key = "seven"
title = "Not a key"

[[ticket]]
key = "DEMO-5"
title = "Bad tags"
tags = "one"

[[ticket]]
key = "demo-6"
title = "A key in lower case"
`,
	}))
	list := search(t, p, "")
	if got, want := keys(list), "tickets.toml#2 tickets.toml#3 tickets.toml#4 tickets.toml#5 DEMO-1 DEMO-6"; got != want {
		t.Fatalf("keys = %q, want %q", got, want)
	}
	for key, want := range map[string]string{
		"tickets.toml#2": "the entry has no key",
		"tickets.toml#3": "the key DEMO-1 is also the key of a ticket in tickets.toml",
		"tickets.toml#4": "the key \"seven\" is not a prefix and a number",
		"tickets.toml#5": "DEMO-5: tags is not a list of strings",
	} {
		if tk := placeholder(t, p, list, key); !strings.Contains(tk.Title, want) {
			t.Errorf("%s says %q, want %q", key, tk.Title, want)
		}
	}
	if got := load(t, p, "demo/demo-6"); got.ID != "demo/DEMO-6" || got.Key != "DEMO-6" {
		t.Fatalf("a key in lower case = %+v", got)
	}
}

func TestBrokenListFileHidesOnlyItsOwnTickets(t *testing.T) {
	for name, text := range map[string]string{
		"bad TOML":      "[[ticket]]\nkey = \"DEMO-1\"\ntitle = \n",
		"another table": "[[tickets]]\nkey = \"DEMO-1\"\n",
		"not a list":    "[ticket]\nkey = \"DEMO-1\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := open(folder(t, "demo", map[string]string{
				listFile:            text,
				"tickets/DEMO-2.md": "+++\ntitle = \"Still here\"\n+++\n",
			}))
			list := search(t, p, "")
			if got := keys(list); got != "tickets.toml DEMO-2" {
				t.Fatalf("keys = %q", got)
			}
			placeholder(t, p, list, listFile)
		})
	}
}

func TestBrokenSettingsBecomeAPlaceholder(t *testing.T) {
	p := open(folder(t, "demo", map[string]string{
		configFile: "colour = \"red\"\n",
		listFile:   "[[ticket]]\nkey = \"DEMO-1\"\ntitle = \"Good\"\nstatus = \"Done\"\n",
	}))
	list := search(t, p, "")
	if got := keys(list); got != "config.toml DEMO-1" {
		t.Fatalf("keys = %q", got)
	}
	if tk := placeholder(t, p, list, configFile); !strings.Contains(tk.Title, "colour \"red\" is not #rrggbb") {
		t.Fatalf("title = %q", tk.Title)
	}
	// The tickets are read with the default settings.
	if list[1].Fields[FieldState].Text != StateDone {
		t.Fatalf("state = %+v", list[1].Fields[FieldState])
	}
	if _, err := p.Settings("demo"); err == nil {
		t.Fatal("Settings of a broken config.toml gave no error")
	}
}

func TestFolderWithNoTicketsIsEmpty(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	if Exists(dir) {
		t.Fatal("a folder that is not there has tickets")
	}
	p := open(dir)
	if list := search(t, p, ""); len(list) != 0 {
		t.Fatalf("tickets = %v", keys(list))
	}
	if !Exists(folder(t, "demo", nil)) {
		t.Fatal("a folder with .tq has no tickets")
	}
}

func TestResolveAndOwns(t *testing.T) {
	p := open(folder(t, "demo", map[string]string{configFile: "prefix = \"dm\"\n"}))
	for in, want := range map[string]string{
		"demo/DM-12":                          "demo/DM-12",
		"demo/dm-12":                          "demo/DM-12",
		"DEMO/DM-12":                          "demo/DM-12",
		"demo/tickets.toml#3":                 "demo/tickets.toml#3",
		"DM-12":                               "demo/DM-12",
		" dm-12 ":                             "demo/DM-12",
		"12":                                  "demo/DM-12",
		"#12":                                 "demo/DM-12",
		"OTHER-4":                             "demo/OTHER-4",
		"file:///c:/work/.tq/tickets/DM-7.md": "demo/DM-7",
	} {
		got, err := p.Resolve(in)
		if err != nil || got != want {
			t.Errorf("Resolve(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "nothing here"} {
		if got, err := p.Resolve(in); err == nil {
			t.Errorf("Resolve(%q) = %q, want an error", in, got)
		}
	}
	for in, want := range map[string]bool{
		"demo/DM-12":                          true,
		"demo/tickets.toml#3":                 true,
		"DM-12":                               true,
		"dm-12":                               true,
		"file:///c:/work/.tq/tickets/DM-7.md": true,
		"12":                                  false,
		"#12":                                 false,
		"OTHER-4":                             false,
		"other/DM-12":                         false,
		"https://example.com/browse/DM-12":    false,
		"":                                    false,
	} {
		if got := p.Owns(in); got != want {
			t.Errorf("Owns(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestStampChangesOnlyWhenAFileDoes(t *testing.T) {
	dir := folder(t, "demo", mixed)
	p := open(dir)
	stamp := func() string {
		t.Helper()
		s, err := p.Stamp(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := stamp()
	search(t, p, "")
	load(t, p, "demo/DEMO-3")
	if stamp() != first {
		t.Fatal("the stamp changed with no change to a file")
	}
	// A file tq does not read changes nothing.
	put(t, dir, "notes.txt", "nothing")
	put(t, dir, "tickets/notes.txt", "nothing")
	if stamp() != first {
		t.Fatal("the stamp changed for a file tq does not read")
	}

	steps := []func(){
		func() { put(t, dir, listFile, mixed[listFile]+"\n[[ticket]]\nkey = \"DEMO-4\"\ntitle = \"New\"\n") },
		func() {
			put(t, dir, "tickets/DEMO-3.md", strings.Replace(mixed["tickets/DEMO-3.md"], "peas", "carrots", 1))
		},
		func() { put(t, dir, "tickets/DEMO-5.md", "+++\ntitle = \"Another\"\n+++\n") },
		func() { put(t, dir, configFile, "name = \"Garden\"\n") },
		func() {
			if err := os.Remove(filepath.Join(dir, storeDir, "tickets", "DEMO-5.md")); err != nil {
				t.Fatal(err)
			}
		},
	}
	last := first
	for i, step := range steps {
		step()
		s := stamp()
		if s == last {
			t.Fatalf("step %d did not change the stamp", i+1)
		}
		last = s
	}
	// The tickets are read again after each change.
	if got := keys(search(t, p, "")); got != "DEMO-1 DEMO-2 DEMO-4 DEMO-3" {
		t.Fatalf("keys after the changes = %q", got)
	}
	if got := load(t, p, "demo/DEMO-3").Body; !strings.Contains(got, "carrots") {
		t.Fatalf("body after the change = %q", got)
	}

	// A folder with no tickets has an empty part, and gains one with .tq.
	empty := filepath.Join(t.TempDir(), "none")
	q := Open(Project{ID: "none", Dir: empty})
	if q.stores[0].stamp() != "" {
		t.Fatal("a folder with no tickets has a stamp of its own")
	}
	before, _ := q.Stamp(ctx)
	if err := os.MkdirAll(filepath.Join(empty, storeDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if after, _ := q.Stamp(ctx); after == before {
		t.Fatal("the stamp did not change when the folder got tickets")
	}
}

func TestSuggestListsTheTagsInUse(t *testing.T) {
	p := open(folder(t, "demo", map[string]string{
		listFile: `[[ticket]]
key = "DEMO-1"
tags = ["garden", "tools"]
rooms = ["hall"]

[[ticket]]
key = "DEMO-2"
tags = ["tools", "Gate"]

[[ticket]]
key = "DEMO-3"
tags = ["tools", "garden", "yard"]
`,
	}))
	for query, want := range map[string]string{
		"":   "tools garden Gate yard",
		"ga": "garden Gate",
		"x":  "",
	} {
		got, err := p.Suggest(ctx, "demo/DEMO-1", FieldTags, query)
		if err != nil || strings.Join(got, " ") != want {
			t.Errorf("Suggest(%q) = %v, %v, want %q", query, got, err, want)
		}
	}
	if got, _ := p.Suggest(ctx, "", "rooms", ""); strings.Join(got, " ") != "hall" {
		t.Errorf("rooms = %v", got)
	}
	if got, _ := p.Suggest(ctx, "", ticket.FieldTitle, ""); len(got) != 0 {
		t.Errorf("title = %v", got)
	}
}

func TestProviderHasNoUsers(t *testing.T) {
	p := open(folder(t, "demo", nil))
	if me, err := p.Me(ctx); err != nil || me != (ticket.User{}) {
		t.Fatalf("Me = %+v, %v", me, err)
	}
	if users, err := p.Users(ctx, "", ""); err != nil || len(users) != 0 {
		t.Fatalf("Users = %v, %v", users, err)
	}
	labels, err := p.FieldLabels(ctx)
	if err != nil || labels[FieldTags] != "Tags" || labels[FieldState] != "State" || labels[FieldProject] != "Project" {
		t.Fatalf("labels = %v, %v", labels, err)
	}
}

func TestAllShowsProjectsTogether(t *testing.T) {
	one := folder(t, "one", map[string]string{
		configFile: "prefix = \"DEMO\"\n",
		listFile:   "[[ticket]]\nkey = \"DEMO-1\"\ntitle = \"In one\"\n\n[[ticket]]\nkey = \"DEMO-2\"\ntitle = \"Only in one\"\ntags = [\"a\"]\n",
	})
	two := folder(t, "two", map[string]string{
		configFile:          "prefix = \"DEMO\"\n",
		"tickets/DEMO-1.md": "+++\ntitle = \"In two\"\npriority = 1\ntags = [\"a\", \"b\"]\n+++\n",
	})
	three := folder(t, "three", map[string]string{
		configFile: "prefix = \"TRI\"\n",
		listFile:   "[[ticket]]\nkey = \"TRI-1\"\ntitle = \"In three\"\n\n[[ticket]]\nkey = \"OLD-5\"\ntitle = \"From another project\"\n",
	})
	p := All([]Project{
		{ID: "one", Dir: one, Name: "First", Colour: "#111111"},
		{ID: "two", Dir: two, Name: "Second", Colour: "#222222"},
		{ID: "three", Dir: three, Name: "Third"},
	})
	if got := len(p.Projects()); got != 3 {
		t.Fatalf("projects = %d", got)
	}
	list := search(t, p, "")
	ids := map[string]ticket.Ticket{}
	for _, tk := range list {
		ids[tk.ID] = tk
	}
	if len(ids) != 5 || len(list) != 5 {
		t.Fatalf("tickets = %d, unique IDs = %d", len(list), len(ids))
	}
	if list[0].ID != "two/DEMO-1" {
		t.Fatalf("first ticket = %s", list[0].ID)
	}
	if tk := ids["one/DEMO-1"]; tk.Fields[FieldProject].Text != "First" || tk.Colour != "#111111" || tk.Key != "DEMO-1" {
		t.Fatalf("one/DEMO-1 = %+v", tk)
	}
	if tk := ids["two/DEMO-1"]; tk.Fields[FieldProject].Text != "Second" || tk.Colour != "#222222" {
		t.Fatalf("two/DEMO-1 = %+v", tk)
	}
	if got := keys(search(t, p, "project=Third")); got != "TRI-1 OLD-5" {
		t.Fatalf("project=Third gives %q", got)
	}
	// The same ticket has the same ID in a provider for its project alone.
	if alone := load(t, Open(Project{ID: "two", Dir: two}), "two/DEMO-1"); alone.ID != "two/DEMO-1" || alone.Colour != "" {
		t.Fatalf("alone = %+v", alone)
	}
	if got := load(t, p, "two/DEMO-1"); got.Title != "In two" || got.Fields[FieldProject].Text != "Second" {
		t.Fatalf("two/DEMO-1 in full = %+v", got)
	}

	for in, want := range map[string]string{
		"one/DEMO-1": "one/DEMO-1",
		"two/demo-1": "two/DEMO-1",
		"DEMO-2":     "one/DEMO-2",
		"TRI-1":      "three/TRI-1",
		"TRI-99":     "three/TRI-99",
		"old-5":      "three/OLD-5",
	} {
		if got, err := p.Resolve(in); err != nil || got != want {
			t.Errorf("Resolve(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	if got, err := p.Resolve("four/DEMO-1"); err == nil {
		t.Errorf("Resolve of a ticket in a project that is not listed = %q", got)
	}
	for in, want := range map[string]string{
		"DEMO-1":  "more than one project: open it as one/DEMO-1 or two/DEMO-1",
		"DEMO-99": "no project has a ticket DEMO-99 (looked in First, Second)",
		"NONE-1":  "no project has a ticket NONE-1",
		"7":       "has no project",
	} {
		if got, err := p.Resolve(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Resolve(%q) = %q, %v, want an error with %q", in, got, err, want)
		}
	}
	for in, want := range map[string]bool{
		"DEMO-1": true, "tri-4": true, "three/OLD-5": true, "OLD-5": false, "7": false, "four/DEMO-1": false,
	} {
		if got := p.Owns(in); got != want {
			t.Errorf("Owns(%q) = %v, want %v", in, got, want)
		}
	}
	if got, _ := p.Suggest(ctx, "", FieldTags, ""); strings.Join(got, " ") != "a b" {
		t.Errorf("tags of every project = %v", got)
	}
	if set, err := p.Settings("three"); err != nil || set.Prefix != "TRI" {
		t.Errorf("Settings = %+v, %v", set, err)
	}
	if _, err := p.Settings(""); err == nil {
		t.Error("Settings with no project gave no error")
	}
}

func TestReadsAtTheSameTimeAgree(t *testing.T) {
	dir := folder(t, "demo", mixed)
	p := open(dir)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				if list, err := p.Search(ctx, ""); err != nil || len(list) < 3 {
					t.Errorf("search = %d tickets, %v", len(list), err)
					return
				}
				if _, _, err := p.Load(ctx, "demo/DEMO-1"); err != nil {
					t.Error(err)
					return
				}
				p.Owns("DEMO-1")
				if _, err := p.Stamp(ctx); err != nil {
					t.Error(err)
				}
			}
		}()
		if i == 8 {
			put(t, dir, "tickets/DEMO-9.md", "+++\ntitle = \"Late\"\n+++\n")
		}
	}
	wg.Wait()
	if got := keys(search(t, p, "")); got != "DEMO-1 DEMO-2 DEMO-9 DEMO-3" {
		t.Fatalf("keys = %q", got)
	}
}

func TestCancelledContext(t *testing.T) {
	p := open(folder(t, "demo", mixed))
	done, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.Search(done, ""); err == nil {
		t.Error("Search with a cancelled context gave no error")
	}
	if _, err := p.Get(done, "demo/DEMO-1"); err == nil {
		t.Error("Get with a cancelled context gave no error")
	}
	if _, err := p.Stamp(done); err == nil {
		t.Error("Stamp with a cancelled context gave no error")
	}
}

func TestSearchPutsTheFinishedLastAndTheLatestOfThemFirst(t *testing.T) {
	one := func(status, priority, day string) string {
		return "+++\ntitle = \"x\"\nstatus = \"" + status + "\"\npriority = " + priority +
			"\ncreated = 2026-03-01T09:00:00Z\nupdated = 2026-03-" + day + "T09:00:00Z\n+++\n"
	}
	dir := folder(t, "demo", map[string]string{
		"tickets/DEMO-1.md": one("Done", "1", "02"),
		"tickets/DEMO-2.md": one("Open", "5", "01"),
		"tickets/DEMO-3.md": one("Done", "5", "09"),
	})
	var keys []string
	for _, got := range search(t, open(dir), "") {
		keys = append(keys, got.Key)
	}
	if strings.Join(keys, " ") != "DEMO-2 DEMO-3 DEMO-1" {
		t.Errorf("got %v", keys)
	}
}
