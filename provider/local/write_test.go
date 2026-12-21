package local

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/ticket"
)

// onlyTicketChanged fails unless the new text of a list file is the old
// text with the bytes of one ticket replaced.
func onlyTicketChanged(t *testing.T, old, new string, index int) {
	t.Helper()
	all, err := spans(old)
	if err != nil {
		t.Fatal(err)
	}
	head, tail := old[:all[index].start], old[all[index].end:]
	if len(new) < len(head)+len(tail) || !strings.HasPrefix(new, head) || !strings.HasSuffix(new, tail) {
		t.Fatalf("bytes outside ticket %d changed.\nold:\n%s\nnew:\n%s", index+1, old, new)
	}
	if new == old {
		t.Fatal("the file did not change")
	}
}

// write is one change made through the provider.
type write struct {
	name string
	do   func(p *Provider, id string) error
	// check looks at the ticket read back.
	check func(t *testing.T, got ticket.Ticket)
	// body is set for a write that changes the description.
	body bool
}

var writes = []write{
	{
		name: "transition",
		do: func(p *Provider, id string) error {
			return p.Transition(ctx, id, ticket.Transition{ID: "Done", Name: "Done", To: "Done"}, nil)
		},
		check: func(t *testing.T, got ticket.Ticket) {
			if got.Status != "Done" || got.Fields[FieldState].Text != StateDone {
				t.Errorf("status = %q, state = %q", got.Status, got.Fields[FieldState].Text)
			}
		},
	},
	{
		name: "title",
		do: func(p *Provider, id string) error {
			return p.UpdateField(ctx, id, ticket.FieldTitle, ticket.Text("  A \"new\" title \\ with\nmarks  "))
		},
		check: func(t *testing.T, got ticket.Ticket) {
			if want := "A \"new\" title \\ with marks"; got.Title != want {
				t.Errorf("title = %q, want %q", got.Title, want)
			}
		},
	},
	{
		name: "priority",
		do: func(p *Provider, id string) error {
			return p.UpdateField(ctx, id, ticket.FieldPriority, ticket.Text("5"))
		},
		check: func(t *testing.T, got ticket.Ticket) {
			if got.Priority != "5" {
				t.Errorf("priority = %q", got.Priority)
			}
		},
	},
	{
		name: "tags",
		do: func(p *Provider, id string) error {
			return p.UpdateField(ctx, id, FieldTags, ticket.List("new", " spaced out ", "new", ""))
		},
		check: func(t *testing.T, got ticket.Ticket) {
			if items := got.Fields[FieldTags].Items; !reflect.DeepEqual(items, []string{"new", "spaced out"}) {
				t.Errorf("tags = %q", items)
			}
		},
	},
	{
		name: "body",
		body: true,
		do: func(p *Provider, id string) error {
			return p.UpdateField(ctx, id, ticket.FieldBody, ticket.Text(tricky))
		},
		check: func(t *testing.T, got ticket.Ticket) {
			if got.Body != strings.TrimRight(tricky, "\n ") {
				t.Errorf("body = %q, want %q", got.Body, tricky)
			}
		},
	},
	{
		name: "custom text",
		do: func(p *Provider, id string) error {
			return p.UpdateField(ctx, id, "area", ticket.Text("the 'far' end"))
		},
		check: func(t *testing.T, got ticket.Ticket) {
			if got.Fields["area"].Text != "the 'far' end" {
				t.Errorf("area = %+v", got.Fields["area"])
			}
			if spec, ok := got.Spec("area"); !ok || spec.Kind != ticket.KindText {
				t.Errorf("area cannot be edited: %+v", spec)
			}
		},
	},
	{
		name: "custom list",
		do: func(p *Provider, id string) error {
			return p.UpdateField(ctx, id, "rooms", ticket.List("hall", "stairs"))
		},
		check: func(t *testing.T, got ticket.Ticket) {
			if items := got.Fields["rooms"].Items; !reflect.DeepEqual(items, []string{"hall", "stairs"}) {
				t.Errorf("rooms = %q", items)
			}
		},
	},
	{
		name: "comment",
		do: func(p *Provider, id string) error {
			return p.AddComment(ctx, id, "", "Looked at it.\n\nSays \"\"\"no\"\"\" \\ twice.\n\n")
		},
		check: func(t *testing.T, got ticket.Ticket) {
			if len(got.Comments) == 0 {
				t.Fatal("no comment")
			}
			c := got.Comments[len(got.Comments)-1]
			if c.Author != "me" || c.Body != "Looked at it.\n\nSays \"\"\"no\"\"\" \\ twice." || time.Since(c.Created) > time.Minute {
				t.Errorf("comment = %+v", c)
			}
		},
	},
}

// tricky is a description with everything a TOML string has to escape.
const tricky = "A \"quoted\" word, a back\\slash and a C:\\path\\new.\n" +
	"Three quotes \"\"\" and four \"\"\"\" in a row.\n" +
	"\n" +
	"```toml\n[[ticket]]\nkey = \"DEMO-99\"\nbody = \"\"\"\n+++\n\"\"\"\n```\n" +
	"\tA tab, an em space\u2003and a snowman \u2603.\n" +
	"Ends with a quote\"\n"

func TestWritesChangeOnlyTheTicketInTheList(t *testing.T) {
	for _, w := range writes {
		for _, key := range []string{"DEMO-1", "DEMO-2"} {
			t.Run(w.name+" "+key, func(t *testing.T) {
				dir := folder(t, "demo", mixed)
				p := open(dir)
				before := load(t, p, "demo/"+key)
				if err := w.do(p, "demo/"+key); err != nil {
					t.Fatal(err)
				}
				text := get(t, dir, listFile)
				index := map[string]int{"DEMO-1": 0, "DEMO-2": 1}[key]
				onlyTicketChanged(t, mixed[listFile], text, index)
				if !strings.Contains(text, "# The short tasks.\n\n[[ticket]]") || !strings.Contains(text, "\n\n# Waiting on the paint.\n[[ticket]]\n") {
					t.Fatalf("a comment between tickets moved:\n%s", text)
				}
				if get(t, dir, "tickets/DEMO-3.md") != mixed["tickets/DEMO-3.md"] {
					t.Fatal("another file changed")
				}
				got := load(t, p, "demo/"+key)
				w.check(t, got)
				// The file holds whole seconds.
				if got.Updated.Before(before.Updated.Truncate(time.Second)) || time.Since(got.Updated) > time.Minute {
					t.Errorf("updated = %v", got.Updated)
				}
				if !got.Created.Equal(before.Created) && key == "DEMO-1" {
					t.Errorf("created changed from %v to %v", before.Created, got.Created)
				}
				// What the write did not touch is as it was.
				if !w.body && got.Body != before.Body {
					t.Errorf("body = %q, was %q", got.Body, before.Body)
				}
				if w.name != "comment" && !reflect.DeepEqual(got.Comments, before.Comments) {
					t.Errorf("comments = %+v, were %+v", got.Comments, before.Comments)
				}
				// The file reads the same from a provider that has read
				// nothing before.
				if fresh := load(t, open(dir), "demo/"+key); !reflect.DeepEqual(fresh, got) {
					t.Errorf("a fresh read = %+v, want %+v", fresh, got)
				}
				if _, err := os.Stat(filepath.Join(dir, storeDir, lockFile)); !os.IsNotExist(err) {
					t.Error("the lock file was left behind")
				}
			})
		}
	}
}

func TestWritesKeepTheBodyBytesOfATicketFile(t *testing.T) {
	old := mixed["tickets/DEMO-3.md"]
	parts, fault := splitFile(old)
	if fault != "" {
		t.Fatal(fault)
	}
	for _, w := range writes {
		t.Run(w.name, func(t *testing.T) {
			dir := folder(t, "demo", mixed)
			p := open(dir)
			before := load(t, p, "demo/DEMO-3")
			if err := w.do(p, "demo/DEMO-3"); err != nil {
				t.Fatal(err)
			}
			text := get(t, dir, "tickets/DEMO-3.md")
			if !strings.HasPrefix(text, "+++\n") {
				t.Fatalf("the file does not begin with +++:\n%s", text)
			}
			if !w.body && !strings.HasSuffix(text, old[parts.shut:]) {
				t.Fatalf("the bytes after the front matter changed:\n%s", text)
			}
			if w.body && !strings.HasSuffix(text, "\n+++\n\n"+tricky) {
				t.Fatalf("the description was not written as it is:\n%s", text)
			}
			after, fault := splitFile(text)
			if fault != "" {
				t.Fatal(fault)
			}
			if want := map[bool]int{false: 1, true: 2}[w.name == "comment"]; strings.Count(after.front, "body = ") != want {
				t.Fatalf("the front matter does not have %d comments with a body:\n%s", want, text)
			}
			if get(t, dir, listFile) != mixed[listFile] {
				t.Fatal("the list changed")
			}
			got := load(t, p, "demo/DEMO-3")
			w.check(t, got)
			if got.Updated.Before(before.Updated) || time.Since(got.Updated) > time.Minute || !got.Created.Equal(before.Created) {
				t.Errorf("times = %v, %v", got.Created, got.Updated)
			}
			if !w.body && got.Body != before.Body {
				t.Errorf("body = %q, was %q", got.Body, before.Body)
			}
			if fresh := load(t, open(dir), "demo/DEMO-3"); !reflect.DeepEqual(fresh, got) {
				t.Errorf("a fresh read = %+v, want %+v", fresh, got)
			}
		})
	}
}

func TestBodyStaysAMultiLineString(t *testing.T) {
	dir := folder(t, "demo", mixed)
	p := open(dir)
	if err := p.UpdateField(ctx, "demo/DEMO-2", ticket.FieldBody, ticket.Text(tricky)); err != nil {
		t.Fatal(err)
	}
	text := get(t, dir, listFile)
	if !strings.Contains(text, "body = \"\"\"\nA \"quoted\" word, a back\\\\slash and a C:\\\\path\\\\new.\nThree quotes \"\"\\\" and four \"\"\\\"\" in a row.\n") {
		t.Fatalf("the body is not written over several lines:\n%s", text)
	}
	if !strings.HasSuffix(text, "Ends with a quote\"\n\"\"\"\n") {
		t.Fatalf("the body does not end on a line of its own:\n%s", text)
	}
	// Another write to the ticket keeps the body as it is written.
	if err := p.UpdateField(ctx, "demo/DEMO-2", ticket.FieldPriority, ticket.Text("1")); err != nil {
		t.Fatal(err)
	}
	if again := get(t, dir, listFile); !strings.Contains(again, text[strings.LastIndex(text, "body = "):]) {
		t.Fatalf("the body changed with the priority:\n%s", again)
	}
	// A body of one line is still a multi-line string.
	if err := p.UpdateField(ctx, "demo/DEMO-2", ticket.FieldBody, ticket.Text("One line.")); err != nil {
		t.Fatal(err)
	}
	if text := get(t, dir, listFile); !strings.HasSuffix(text, "body = \"\"\"\nOne line.\n\"\"\"\n") {
		t.Fatalf("a body of one line:\n%s", text)
	}
	// An empty body leaves no key.
	if err := p.UpdateField(ctx, "demo/DEMO-2", ticket.FieldBody, ticket.Text(" \n")); err != nil {
		t.Fatal(err)
	}
	if text := get(t, dir, listFile); strings.Count(text, "body = ") != 3 || load(t, p, "demo/DEMO-2").Body != "" {
		t.Fatalf("an empty body:\n%s", text)
	}
	if err := p.UpdateField(ctx, "demo/DEMO-3", ticket.FieldBody, ticket.Text("")); err != nil {
		t.Fatal(err)
	}
	if text := get(t, dir, "tickets/DEMO-3.md"); !strings.HasSuffix(text, "body = \"\"\"\nBeds along the wall.\n\"\"\"\n+++\n") {
		t.Fatalf("an empty body in a ticket file:\n%s", text)
	}
}

func TestWritesKeepTheNewlinesOfTheFile(t *testing.T) {
	crlf := map[string]string{}
	for name, text := range mixed {
		crlf[name] = strings.ReplaceAll(text, "\n", "\r\n")
	}
	bare := func(t *testing.T, text string) {
		t.Helper()
		if strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\n") || strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\r") {
			t.Fatalf("the file mixes its newlines:\n%q", text)
		}
	}
	for _, w := range writes {
		t.Run(w.name, func(t *testing.T) {
			dir := folder(t, "demo", crlf)
			p := open(dir)
			for _, id := range []string{"demo/DEMO-1", "demo/DEMO-3"} {
				before := load(t, p, id)
				if err := w.do(p, id); err != nil {
					t.Fatal(err)
				}
				got := load(t, p, id)
				w.check(t, got)
				if !w.body && got.Body != before.Body {
					t.Errorf("body = %q, was %q", got.Body, before.Body)
				}
			}
			text := get(t, dir, listFile)
			bare(t, text)
			onlyTicketChanged(t, crlf[listFile], text, 0)
			bare(t, get(t, dir, "tickets/DEMO-3.md"))
		})
	}
}

func TestCommentIsAddedInBothLayouts(t *testing.T) {
	dir := folder(t, "demo", map[string]string{
		listFile:            "[[ticket]]\nkey = \"DEMO-1\"\ntitle = \"One\"\n",
		"tickets/DEMO-2.md": "+++\ntitle = \"Two\"\n+++\n\nText.\n",
	})
	p := open(dir)
	now = func() time.Time { return time.Date(2026, 5, 4, 3, 2, 1, 0, time.UTC) }
	defer func() { now = func() time.Time { return time.Now().Truncate(time.Second) } }()
	for _, id := range []string{"demo/DEMO-1", "demo/DEMO-2"} {
		for _, body := range []string{"First.", "Second,\nover two lines."} {
			if err := p.AddComment(ctx, id, "", body); err != nil {
				t.Fatal(err)
			}
		}
		got := load(t, p, id)
		if len(got.Comments) != 2 || got.Comments[0].Body != "First." || got.Comments[1].Body != "Second,\nover two lines." {
			t.Fatalf("%s: comments = %+v", id, got.Comments)
		}
	}
	want := `[[ticket]]
key = "DEMO-1"
title = "One"
updated = 2026-05-04T03:02:01Z

[[ticket.comment]]
at = 2026-05-04T03:02:01Z
body = """
First.
"""

[[ticket.comment]]
at = 2026-05-04T03:02:01Z
body = """
Second,
over two lines.
"""
`
	if got := get(t, dir, listFile); got != want {
		t.Errorf("list:\n%s\nwant:\n%s", got, want)
	}
	want = `+++
title = "Two"
updated = 2026-05-04T03:02:01Z

[[comment]]
at = 2026-05-04T03:02:01Z
body = """
First.
"""

[[comment]]
at = 2026-05-04T03:02:01Z
body = """
Second,
over two lines.
"""
+++

Text.
`
	if got := get(t, dir, "tickets/DEMO-2.md"); got != want {
		t.Errorf("file:\n%s\nwant:\n%s", got, want)
	}
	if err := p.AddComment(ctx, "demo/DEMO-1", "", " \n"); err == nil {
		t.Error("an empty comment was added")
	}
}

func TestTicketIsWrittenInAFixedOrder(t *testing.T) {
	dir := folder(t, "demo", map[string]string{
		listFile: `[[ticket]]
zone = "north"
body = "Short."
tags = ["a"]
estimate = 3
due = 2026-04-01
seen = 2026-04-01T10:00:00
ratio = 0.5
flags = [true, false]
note = "two\nlines"
"odd key" = 1
priority = "2"
title = "One"
key = "DEMO-1"
created = 2026-03-01
status = "Open"
[ticket.where]
floor = 2
[[ticket.comment]]
body = "Seen."
seen = true
by = "sam"
at = 2026-03-02T10:00:00Z
`,
	})
	p := open(dir)
	now = func() time.Time { return time.Date(2026, 5, 4, 3, 2, 1, 0, time.FixedZone("", 2*60*60)) }
	defer func() { now = func() time.Time { return time.Now().Truncate(time.Second) } }()
	if err := p.Transition(ctx, "demo/DEMO-1", ticket.Transition{To: "in progress"}, nil); err != nil {
		t.Fatal(err)
	}
	want := `[[ticket]]
key = "DEMO-1"
title = "One"
status = "In progress"
priority = "2"
tags = ["a"]
created = 2026-03-01
updated = 2026-05-04T03:02:01+02:00
due = 2026-04-01
estimate = 3
flags = [true, false]
note = """
two
lines"""
"odd key" = 1
ratio = 0.5
seen = 2026-04-01T10:00:00
where = { floor = 2 }
zone = "north"
body = """
Short.
"""

[[ticket.comment]]
at = 2026-03-02T10:00:00Z
by = "sam"
seen = true
body = """
Seen.
"""
`
	if got := get(t, dir, listFile); got != want {
		t.Errorf("list:\n%s\nwant:\n%s", got, want)
	}
}

func TestWritesRefused(t *testing.T) {
	dir := folder(t, "demo", mixed)
	p := open(dir)
	for _, field := range []string{
		ticket.FieldKey, ticket.FieldStatus, FieldState, FieldProject, ticket.FieldCreated, ticket.FieldUpdated, keyComment, "",
	} {
		if err := p.UpdateField(ctx, "demo/DEMO-1", field, ticket.Text("x")); err == nil {
			t.Errorf("field %q was written", field)
		}
	}
	for _, bad := range []string{"0", "6", "high", ""} {
		if err := p.UpdateField(ctx, "demo/DEMO-1", ticket.FieldPriority, ticket.Text(bad)); err == nil {
			t.Errorf("priority %q was written", bad)
		}
	}
	if err := p.UpdateField(ctx, "demo/DEMO-1", ticket.FieldTitle, ticket.Text(" \n")); err == nil {
		t.Error("an empty title was written")
	}
	if err := p.Transition(ctx, "demo/DEMO-1", ticket.Transition{To: "Shelved"}, nil); err == nil || !strings.Contains(err.Error(), "Open, In progress, Done") {
		t.Errorf("a move to a status the project does not have: %v", err)
	}
	for _, err := range []error{
		p.Assign(ctx, "demo/DEMO-1", "sam"),
		p.UpdateField(ctx, "demo/DEMO-1", ticket.FieldAssignee, ticket.Text("sam")),
	} {
		if err == nil || !strings.Contains(err.Error(), "local tickets have no assignee") {
			t.Errorf("assign: %v", err)
		}
	}
	for _, id := range []string{"demo/DEMO-99", "other/DEMO-1", "DEMO-1"} {
		if err := p.UpdateField(ctx, id, ticket.FieldTitle, ticket.Text("x")); err == nil {
			t.Errorf("a write to %s gave no error", id)
		}
	}
	for name, text := range mixed {
		if get(t, dir, name) != text {
			t.Errorf("%s changed", name)
		}
	}
	if p.CommentFormat() != provider.CommentMarkdown || p.CommentKinds() != nil {
		t.Error("comments are not plain Markdown of one kind")
	}
}

func TestCustomFieldTqCannotEditIsRefused(t *testing.T) {
	text := "[[ticket]]\nkey = \"DEMO-1\"\nestimate = 3\n"
	dir := folder(t, "demo", map[string]string{listFile: text})
	p := open(dir)
	if err := p.UpdateField(ctx, "demo/DEMO-1", "estimate", ticket.Text("4")); err == nil || !strings.Contains(err.Error(), "edit the file") {
		t.Fatalf("error = %v", err)
	}
	if get(t, dir, listFile) != text {
		t.Fatal("the file changed")
	}
}

func TestPlaceholderIsNeverWritten(t *testing.T) {
	files := map[string]string{
		listFile:            "[[ticket]]\nkey = \"DEMO-1\"\n\n[[ticket]]\ntitle = \"No key\"\n\n[[ticket]]\nkey = \"DEMO-1\"\n",
		"tickets/DEMO-2.md": "+++\ntitle = \n+++\n",
		"tickets/notes.md":  "Nothing.\n",
	}
	dir := folder(t, "demo", files)
	p := open(dir)
	for _, key := range []string{"tickets.toml#2", "tickets.toml#3", "DEMO-2.md", "notes.md", "DEMO-2"} {
		id := "demo/" + key
		errs := []error{
			p.Transition(ctx, id, ticket.Transition{To: "Done"}, nil),
			p.UpdateField(ctx, id, ticket.FieldTitle, ticket.Text("x")),
			p.AddComment(ctx, id, "", "x"),
		}
		for _, err := range errs {
			if err == nil {
				t.Errorf("a write to %s gave no error", key)
			}
		}
	}
	if err := p.UpdateField(ctx, "demo/tickets.toml#2", ticket.FieldTitle, ticket.Text("x")); err == nil || !strings.Contains(err.Error(), "the entry has no key") {
		t.Errorf("the error does not say what is wrong: %v", err)
	}
	for name, text := range files {
		if get(t, dir, name) != text {
			t.Errorf("%s changed", name)
		}
	}
	// The good ticket beside the broken entries can still be written.
	if err := p.UpdateField(ctx, "demo/DEMO-1", ticket.FieldTitle, ticket.Text("One")); err != nil {
		t.Fatal(err)
	}
	onlyTicketChanged(t, files[listFile], get(t, dir, listFile), 0)

	// A list file that cannot be read is not written at all.
	broken := "[[ticket]]\nkey = \"DEMO-1\"\ntitle = \n"
	dir = folder(t, "demo", map[string]string{listFile: broken})
	p = open(dir)
	if err := p.UpdateField(ctx, "demo/DEMO-1", ticket.FieldTitle, ticket.Text("x")); err == nil {
		t.Error("a write to a ticket in a broken list gave no error")
	}
	if _, err := p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("New")}); err == nil || !strings.Contains(err.Error(), "fix it before adding a ticket") {
		t.Errorf("a ticket was added to a broken list: %v", err)
	}
	if get(t, dir, listFile) != broken {
		t.Error("the broken list changed")
	}
}

func TestListInAnotherFormIsReadAndNotWritten(t *testing.T) {
	for name, text := range map[string]string{
		"inline array":            "ticket = [\n  { key = \"DEMO-1\", title = \"One\" },\n  { key = \"DEMO-2\", title = \"Two\" },\n]\n",
		"a header tq cannot read": "[[ticket]]\nkey = \"DEMO-1\"\ntitle = \"One\"\n\n[[ticket]]\nkey = \"DEMO-2\"\n\n[ticket.where]\nfloor = 1\n\n[[\"tick\\" + "u0065t\"]]\nkey = \"DEMO-3\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := folder(t, "demo", map[string]string{listFile: text})
			p := open(dir)
			if got := load(t, p, "demo/DEMO-1"); got.Title != "One" {
				t.Fatalf("DEMO-1 = %+v", got)
			}
			err := p.UpdateField(ctx, "demo/DEMO-1", ticket.FieldTitle, ticket.Text("x"))
			if err == nil || !strings.Contains(err.Error(), "[[ticket]] table") {
				t.Fatalf("error = %v", err)
			}
			_, err = p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("New")})
			if err == nil || !strings.Contains(err.Error(), "[[ticket]] table") {
				t.Fatalf("error = %v", err)
			}
			if get(t, dir, listFile) != text {
				t.Fatal("the file changed")
			}
			// A ticket in a file of its own does not touch the list.
			made, err := p.Create(ctx, map[string]ticket.Value{
				ticket.FieldTitle: ticket.Text("New"), FieldLayout: ticket.Text(LayoutFile),
			})
			if err != nil || made.Key == "DEMO-1" || made.Key == "DEMO-2" {
				t.Fatalf("made %+v, %v", made, err)
			}
		})
	}
}

func TestOutsideEditBetweenReadAndWriteIsKept(t *testing.T) {
	dir := folder(t, "demo", mixed)
	p := open(dir)
	path := filepath.Join(dir, storeDir, listFile)
	added := "\n[[ticket]]\nkey = \"DEMO-7\"\ntitle = \"Added by another program\"\n"
	calls := 0
	// Another program changes the file after tq has read it and before tq
	// writes it, the first time only.
	p.beforeWrite = func(got string) {
		if calls++; calls > 1 {
			return
		}
		if got != path {
			t.Errorf("hook called for %s, want %s", got, path)
		}
		if err := os.WriteFile(path, []byte(mixed[listFile]+added), 0o644); err != nil {
			t.Error(err)
		}
	}
	if err := p.UpdateField(ctx, "demo/DEMO-2", ticket.FieldTitle, ticket.Text("Changed by tq")); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("tq worked out the write %d times, want 2", calls)
	}
	text := get(t, dir, listFile)
	onlyTicketChanged(t, mixed[listFile]+added, text, 1)
	if got := load(t, p, "demo/DEMO-7"); got.Title != "Added by another program" {
		t.Fatalf("the other program's ticket = %+v", got)
	}
	if got := load(t, p, "demo/DEMO-2"); got.Title != "Changed by tq" {
		t.Fatalf("tq's change = %+v", got)
	}

	// The same for a ticket file.
	p = open(dir)
	path = filepath.Join(dir, storeDir, "tickets", "DEMO-3.md")
	calls = 0
	p.beforeWrite = func(string) {
		if calls++; calls == 1 {
			if err := os.WriteFile(path, []byte(mixed["tickets/DEMO-3.md"]+"\nAnd leeks.\n"), 0o644); err != nil {
				t.Error(err)
			}
		}
	}
	if err := p.UpdateField(ctx, "demo/DEMO-3", ticket.FieldPriority, ticket.Text("4")); err != nil {
		t.Fatal(err)
	}
	if got := load(t, p, "demo/DEMO-3"); got.Priority != "4" || !strings.HasSuffix(got.Body, "And leeks.") {
		t.Fatalf("DEMO-3 = %+v", got)
	}

	// A file that changes every time is left as the other program wrote it.
	p = open(dir)
	calls = 0
	p.beforeWrite = func(string) {
		calls++
		if err := os.WriteFile(path, []byte(mixed["tickets/DEMO-3.md"]+strings.Repeat("\nMore.\n", calls)), 0o644); err != nil {
			t.Error(err)
		}
	}
	err := p.UpdateField(ctx, "demo/DEMO-3", ticket.FieldPriority, ticket.Text("5"))
	if err == nil || !strings.Contains(err.Error(), "nothing was written") || calls != attempts {
		t.Fatalf("error = %v after %d tries", err, calls)
	}
	if got := get(t, dir, "tickets/DEMO-3.md"); got != mixed["tickets/DEMO-3.md"]+strings.Repeat("\nMore.\n", attempts) {
		t.Fatalf("the file is not as the other program left it:\n%s", got)
	}
}

func TestLock(t *testing.T) {
	dir := folder(t, "demo", mixed)
	p := open(dir)
	path := filepath.Join(dir, storeDir, lockFile)
	oldWait := lockWait
	lockWait = 150 * time.Millisecond
	defer func() { lockWait = oldWait }()

	// A lock another program holds makes the write wait, and then fail.
	if err := os.WriteFile(path, []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err := p.UpdateField(ctx, "demo/DEMO-1", ticket.FieldTitle, ticket.Text("x"))
	if err == nil || !strings.Contains(err.Error(), lockFile) {
		t.Fatalf("error = %v", err)
	}
	if waited := time.Since(start); waited < lockWait {
		t.Fatalf("the write waited %v, want at least %v", waited, lockWait)
	}
	if get(t, dir, listFile) != mixed[listFile] {
		t.Fatal("the file changed under a held lock")
	}
	if _, err := p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("New")}); err == nil {
		t.Fatal("a ticket was made under a held lock")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("tq removed a lock it did not hold")
	}

	// A lock that is released in time lets the write through.
	go func() {
		time.Sleep(40 * time.Millisecond)
		os.Remove(path)
	}()
	if err := p.UpdateField(ctx, "demo/DEMO-1", ticket.FieldTitle, ticket.Text("After the wait")); err != nil {
		t.Fatal(err)
	}

	// A lock left behind long ago is broken.
	if err := os.WriteFile(path, []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-lockStale - time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := p.UpdateField(ctx, "demo/DEMO-1", ticket.FieldTitle, ticket.Text("After the stale lock")); err != nil {
		t.Fatal(err)
	}
	if got := load(t, p, "demo/DEMO-1"); got.Title != "After the stale lock" {
		t.Fatalf("title = %q", got.Title)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the lock file was left behind")
	}
}

func TestWritesAtTheSameTimeAllLand(t *testing.T) {
	dir := folder(t, "demo", mixed)
	p, q := open(dir), open(dir)
	oldWait := lockWait
	lockWait = time.Minute
	defer func() { lockWait = oldWait }()
	var wg sync.WaitGroup
	const each = 6
	for i := range each {
		for _, w := range []struct {
			p  *Provider
			id string
		}{{p, "demo/DEMO-1"}, {q, "demo/DEMO-2"}, {p, "demo/DEMO-3"}, {q, "demo/DEMO-3"}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := w.p.AddComment(ctx, w.id, "", "Comment "+string(rune('a'+i))); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("Made at once")}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	for id, want := range map[string]int{"demo/DEMO-1": 2 + each, "demo/DEMO-2": each, "demo/DEMO-3": 1 + 2*each} {
		if got := len(load(t, p, id).Comments); got != want {
			t.Errorf("%s has %d comments, want %d", id, got, want)
		}
	}
	list := search(t, open(dir), "")
	seen := map[string]bool{}
	for _, tk := range list {
		if seen[tk.Key] || strings.Contains(tk.Key, ".") {
			t.Errorf("key %s is given twice or is a placeholder", tk.Key)
		}
		seen[tk.Key] = true
	}
	if len(list) != 3+each {
		t.Errorf("%d tickets, want %d", len(list), 3+each)
	}
}

func TestKeyIsTheNextNumberAcrossBothLayouts(t *testing.T) {
	dir := folder(t, "demo", map[string]string{
		listFile: `[[ticket]]
key = "DEMO-3"

[[ticket]]
key = "OLD-50"

[[ticket]]
key = "demo-4"
tags = "a broken entry still holds its key"
`,
		"tickets/DEMO-2.md":  "+++\n+++\n",
		"tickets/demo-7.md":  "a broken file still holds its key\n",
		"tickets/OTHER-9.md": "+++\n+++\n",
	})
	p := open(dir)
	create := func(values map[string]ticket.Value) ticket.Ticket {
		t.Helper()
		values[ticket.FieldTitle] = ticket.Text("New")
		made, err := p.Create(ctx, values)
		if err != nil {
			t.Fatal(err)
		}
		return made
	}
	if made := create(map[string]ticket.Value{}); made.Key != "DEMO-8" || made.ID != "demo/DEMO-8" {
		t.Fatalf("made %+v", made)
	}
	if made := create(map[string]ticket.Value{FieldLayout: ticket.Text(LayoutFile)}); made.Key != "DEMO-9" {
		t.Fatalf("made %+v", made)
	}
	if made := create(map[string]ticket.Value{}); made.Key != "DEMO-10" {
		t.Fatalf("made %+v", made)
	}
	if _, err := os.Stat(filepath.Join(dir, storeDir, "tickets", "DEMO-9.md")); err != nil {
		t.Fatal(err)
	}
}

func TestCreateInBothLayouts(t *testing.T) {
	// The folder has no .tq yet.
	dir := filepath.Join(t.TempDir(), "demo")
	p := open(dir)
	var told []Project
	p.OnCreate(func(proj Project) { told = append(told, proj) })
	now = func() time.Time { return time.Date(2026, 5, 4, 3, 2, 1, 0, time.UTC) }
	defer func() { now = func() time.Time { return time.Now().Truncate(time.Second) } }()

	specs, defaults, err := p.NewFields(ctx)
	if err != nil || len(specs) != 2 || specs[0].Name != ticket.FieldTitle || specs[1].Name != ticket.FieldPriority {
		t.Fatalf("specs = %+v, %v", specs, err)
	}
	if !specs[0].Required || specs[0].Kind != ticket.KindText || !specs[1].Required || specs[1].Kind != ticket.KindSelect || len(specs[1].Options) != 5 {
		t.Fatalf("specs = %+v", specs)
	}
	if defaults[ticket.FieldPriority].Text != "3" {
		t.Fatalf("defaults = %+v", defaults)
	}

	first, err := p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("  The first\nticket ")})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != "demo/DEMO-1" || first.Key != "DEMO-1" || first.Title != "The first ticket" || first.Status != "Open" || first.Priority != "3" {
		t.Fatalf("first = %+v", first)
	}
	want := `[[ticket]]
key = "DEMO-1"
title = "The first ticket"
status = "Open"
priority = 3
created = 2026-05-04T03:02:01Z
updated = 2026-05-04T03:02:01Z
`
	if got := get(t, dir, listFile); got != want {
		t.Fatalf("list:\n%s\nwant:\n%s", got, want)
	}

	second, err := p.Create(ctx, map[string]ticket.Value{
		ticket.FieldTitle:    ticket.Text("The second"),
		ticket.FieldPriority: ticket.Text("1"),
		ticket.FieldStatus:   ticket.Text("in progress"),
		FieldTags:            ticket.List("a", "b"),
		ticket.FieldBody:     ticket.Text("What to do.\n\nAnd \"how\"."),
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Key != "DEMO-2" || second.Status != "In progress" || second.Priority != "1" || second.Body != "What to do.\n\nAnd \"how\"." {
		t.Fatalf("second = %+v", second)
	}
	want += `
[[ticket]]
key = "DEMO-2"
title = "The second"
status = "In progress"
priority = 1
tags = ["a", "b"]
created = 2026-05-04T03:02:01Z
updated = 2026-05-04T03:02:01Z
body = """
What to do.

And "how".
"""
`
	if got := get(t, dir, listFile); got != want {
		t.Fatalf("list:\n%s\nwant:\n%s", got, want)
	}

	third, err := p.Create(ctx, map[string]ticket.Value{
		ticket.FieldTitle: ticket.Text("The third"),
		ticket.FieldBody:  ticket.Text("# Plan\n\nA long one."),
		FieldTags:         ticket.Text("x, y"),
		FieldLayout:       ticket.Text(LayoutFile),
	})
	if err != nil {
		t.Fatal(err)
	}
	if third.Key != "DEMO-3" || third.Body != "# Plan\n\nA long one." || !reflect.DeepEqual(third.Fields[FieldTags].Items, []string{"x", "y"}) {
		t.Fatalf("third = %+v", third)
	}
	wantFile := `+++
title = "The third"
status = "Open"
priority = 3
tags = ["x", "y"]
created = 2026-05-04T03:02:01Z
updated = 2026-05-04T03:02:01Z
+++

# Plan

A long one.
`
	if got := get(t, dir, "tickets/DEMO-3.md"); got != wantFile {
		t.Fatalf("file:\n%s\nwant:\n%s", got, wantFile)
	}
	if get(t, dir, listFile) != want {
		t.Fatal("a ticket in a file changed the list")
	}
	if len(told) != 3 || told[0].ID != "demo" || told[0].Dir != dir {
		t.Fatalf("OnCreate was told %+v", told)
	}
	if got := keys(search(t, p, "")); got != "DEMO-2 DEMO-1 DEMO-3" {
		t.Fatalf("keys = %q", got)
	}

	for name, values := range map[string]map[string]ticket.Value{
		"no title":     {ticket.FieldTitle: ticket.Text(" ")},
		"bad priority": {ticket.FieldTitle: ticket.Text("x"), ticket.FieldPriority: ticket.Text("9")},
		"bad status":   {ticket.FieldTitle: ticket.Text("x"), ticket.FieldStatus: ticket.Text("Shelved")},
		"bad layout":   {ticket.FieldTitle: ticket.Text("x"), FieldLayout: ticket.Text("folder")},
		"bad project":  {ticket.FieldTitle: ticket.Text("x"), FieldProject: ticket.Text("other")},
	} {
		if made, err := p.Create(ctx, values); err == nil {
			t.Errorf("%s: made %+v", name, made)
		}
	}
	if len(told) != 3 || get(t, dir, listFile) != want {
		t.Fatal("a ticket that was refused left something behind")
	}
}

func TestCreateFollowsTheSettings(t *testing.T) {
	dir := folder(t, "demo", map[string]string{
		configFile: "prefix = \"gd\"\nstatuses = [\"Todo\", \"Shipped\"]\nnew = \"file\"\n",
	})
	p := open(dir)
	made, err := p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("In a file")})
	if err != nil || made.Key != "GD-1" || made.Status != "Todo" {
		t.Fatalf("made %+v, %v", made, err)
	}
	if _, err := os.Stat(filepath.Join(dir, storeDir, "tickets", "GD-1.md")); err != nil {
		t.Fatal(err)
	}
	made, err = p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("In the list"), FieldLayout: ticket.Text(LayoutList)})
	if err != nil || made.Key != "GD-2" || !strings.HasSuffix(made.URL, listFile) {
		t.Fatalf("made %+v, %v", made, err)
	}
	// A project whose settings cannot be read gets no ticket.
	put(t, dir, configFile, "prefix = 7\n")
	if _, err := p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("x")}); err == nil {
		t.Fatal("a ticket was made with settings that cannot be read")
	}
}

func TestCreateAppendsToAListAsItIs(t *testing.T) {
	for name, text := range map[string]string{
		"no newline at the end": "# Tasks\n[[ticket]]\nkey = \"DEMO-1\"\ntitle = \"One\"",
		"comment at the end":    "[[ticket]]\nkey = \"DEMO-1\"\n\n# The end.\n",
		"CRLF":                  "[[ticket]]\r\nkey = \"DEMO-1\"\r\n",
		"only a comment":        "# No tickets yet.\n",
		"empty":                 "",
	} {
		t.Run(name, func(t *testing.T) {
			dir := folder(t, "demo", map[string]string{listFile: text})
			p := open(dir)
			made, err := p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("New"), ticket.FieldBody: ticket.Text("Two\nlines.")})
			if err != nil {
				t.Fatal(err)
			}
			got := get(t, dir, listFile)
			if !strings.HasPrefix(got, text) {
				t.Fatalf("the old text changed:\n%q", got)
			}
			if strings.Contains(text, "\r\n") && strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
				t.Fatalf("the file mixes its newlines:\n%q", got)
			}
			if made.Title != "New" || made.Body != "Two\nlines." {
				t.Fatalf("made %+v", made)
			}
			if text != "" && !strings.Contains(unix(got), "\n\n[[ticket]]\nkey = \""+made.Key+"\"") {
				t.Fatalf("the new ticket does not follow a blank line:\n%q", got)
			}
		})
	}
}

func TestAllAsksWhichProjectANewTicketGoesIn(t *testing.T) {
	one := folder(t, "one", map[string]string{configFile: "prefix = \"DEMO\"\n"})
	two := folder(t, "two", map[string]string{configFile: "prefix = \"DEMO\"\n"})
	p := All([]Project{{ID: "one", Dir: one, Name: "First"}, {ID: "two", Dir: two, Name: "Second"}})
	var told []string
	p.OnCreate(func(proj Project) { told = append(told, proj.ID) })

	specs, defaults, err := p.NewFields(ctx)
	if err != nil || len(specs) != 3 {
		t.Fatalf("specs = %+v, %v", specs, err)
	}
	proj := specs[0]
	wantOptions := []ticket.Option{{ID: "one", Name: "First"}, {ID: "two", Name: "Second"}}
	if proj.Name != FieldProject || proj.Kind != ticket.KindSelect || !proj.Required || !reflect.DeepEqual(proj.Options, wantOptions) {
		t.Fatalf("project = %+v", proj)
	}
	if defaults[FieldProject].Text != "First" || defaults[ticket.FieldPriority].Text != "3" {
		t.Fatalf("defaults = %+v", defaults)
	}

	// The form gives the name of the project, and a command line its ID.
	for _, c := range []struct {
		value ticket.Value
		want  string
	}{
		{ticket.Text("Second"), "two/DEMO-1"},
		{ticket.Text("one"), "one/DEMO-1"},
		{ticket.Value{Text: "First", ID: "two"}, "two/DEMO-2"},
		{ticket.Value{Text: "another name", ID: "one"}, "one/DEMO-2"},
	} {
		made, err := p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("New"), FieldProject: c.value})
		if err != nil || made.ID != c.want {
			t.Errorf("project %+v: made %+v, %v, want %s", c.value, made, err, c.want)
		}
		if made.Fields[FieldProject].Text == "" {
			t.Errorf("the new ticket names no project: %+v", made)
		}
	}
	if len(told) != 4 {
		t.Errorf("OnCreate was told %v", told)
	}
	for _, value := range []ticket.Value{{}, ticket.Text("Third")} {
		if made, err := p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("New"), FieldProject: value}); err == nil {
			t.Errorf("project %+v: made %+v", value, made)
		}
	}

	// Two projects with one name are told apart.
	p = All([]Project{{ID: "one", Dir: one, Name: "Same"}, {ID: "two", Dir: two, Name: "Same"}})
	specs, _, _ = p.NewFields(ctx)
	if got := specs[0].Options; got[0].Name != "Same (one)" || got[1].Name != "Same (two)" {
		t.Fatalf("options = %+v", got)
	}
	if made, err := p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("New"), FieldProject: ticket.Text("Same (two)")}); err != nil || made.ID != "two/DEMO-3" {
		t.Fatalf("made %+v, %v", made, err)
	}

	// One project is not asked for, and none cannot take a ticket.
	p = All([]Project{{ID: "one", Dir: one, Name: "First"}})
	if specs, _, _ = p.NewFields(ctx); len(specs) != 2 {
		t.Fatalf("specs = %+v", specs)
	}
	if made, err := p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("New")}); err != nil || made.ID != "one/DEMO-3" || made.Fields[FieldProject].Text != "First" {
		t.Fatalf("made %+v, %v", made, err)
	}
	if _, err := All(nil).Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("New")}); err == nil {
		t.Fatal("a ticket was made in no project")
	}
}

func TestStampChangesWhenTqWrites(t *testing.T) {
	dir := folder(t, "demo", mixed)
	p := open(dir)
	before, _ := p.Stamp(ctx)
	if err := p.AddComment(ctx, "demo/DEMO-1", "", "Seen."); err != nil {
		t.Fatal(err)
	}
	after, _ := p.Stamp(ctx)
	if after == before {
		t.Fatal("the stamp did not change with a write")
	}
	if again, _ := p.Stamp(ctx); again != after {
		t.Fatal("the stamp changed with no write")
	}
}

func TestKindIsRegistered(t *testing.T) {
	dir := folder(t, "My Demo", map[string]string{listFile: "[[ticket]]\nkey = \"MYDEMO-1\"\ntitle = \"One\"\n"})
	prov, err := provider.New(provider.Config{Kind: Kind, BaseURL: dir})
	if err != nil {
		t.Fatal(err)
	}
	got, err := prov.Get(ctx, "my-demo/MYDEMO-1")
	if err != nil || got.Title != "One" {
		t.Fatalf("ticket = %+v, %v", got, err)
	}
	if projects := prov.(*Provider).Projects(); len(projects) != 1 || projects[0].Name != "My Demo" || projects[0].ID != "my-demo" {
		t.Fatalf("projects = %+v", projects)
	}
	if id, err := prov.Resolve("1"); err != nil || id != "my-demo/MYDEMO-1" {
		t.Fatalf("Resolve = %q, %v", id, err)
	}
	if _, err := provider.New(provider.Config{Kind: Kind}); err == nil {
		t.Fatal("a provider was made for no folder")
	}
}

// decodes reads a value back from TOML that tq wrote.
func decodes(t *testing.T, text string) any {
	t.Helper()
	var root map[string]any
	if _, err := toml.Decode("v = "+text+"\n", &root); err != nil {
		t.Fatalf("%v in:\n%s", err, text)
	}
	return root["v"]
}

func TestStringsAreReadBackAsWritten(t *testing.T) {
	for _, s := range []string{
		"", "plain", "\n", "\n\n", "a\n", "a\nb", "\na", "a\n\n",
		`"`, `""`, `"""`, `""""`, `"""""`, `""""""`, `a"""b"""`, "\"\"\"\n", "\n\"\"\"", "\"\n\"\"\n\"\"\"\n",
		`\`, `\\`, `\"`, `\n`, "a\\\nb", "ends with a backslash\\", "\\\n",
		"tab\there", "bell\a", "null\x00", "escape\x1b[0m", "delete\x7f", "lone\rreturn", "a\r\nb",
		"\r\r\n", "a\r\r\r\nb\r", "\r", "\n\r", "\r\n\r\n",
		"'single' ''' quotes", "# not a comment", "[[ticket]]\nkey = \"X-1\"", "+++\n", "  spaces  \n  kept  ",
		tricky,
	} {
		for _, eol := range []string{"\n", "\r\n"} {
			if got := decodes(t, multiline(s, eol)); !same(got, s) {
				t.Errorf("multiline(%q, %q) reads back as %q", s, eol, got)
			}
		}
		if got := decodes(t, quote(s)); got != s {
			t.Errorf("quote(%q) reads back as %q", s, got)
		}
	}
}

func TestSame(t *testing.T) {
	var root map[string]any
	text := "a = 1\nb = 1.0\nc = \"x\"\nd = 2026-01-02T03:04:05Z\ne = 2026-01-02T03:04:05\nf = 2026-01-02\ng = 03:04:05\n" +
		"h = [1, \"a\"]\ni = { x = [{ y = 1 }] }\nj = nan\nk = true\n[[l]]\nm = 1\n"
	if _, err := toml.Decode(text, &root); err != nil {
		t.Fatal(err)
	}
	if !same(root, clone(root)) {
		t.Fatal("a value is not the same as its copy")
	}
	// Each value written out and read back is the same value.
	for name, v := range root {
		out, err := inline(v)
		if err != nil {
			t.Fatal(err)
		}
		if got := decodes(t, out); !same(got, v) || !same(v, got) {
			t.Errorf("%s: %s reads back as %#v, want %#v", name, out, got, v)
		}
	}
	// No value is the same as one of another key.
	for a, x := range root {
		for b, y := range root {
			if a != b && same(x, y) {
				t.Errorf("%s and %s are the same", a, b)
			}
		}
	}
	other := clone(root).(map[string]any)
	other["i"].(map[string]any)["x"].([]any)[0].(map[string]any)["y"] = int64(2)
	if same(root, other) {
		t.Fatal("a change deep in a value was not seen")
	}
	if !same("a\r\nb", "a\nb") || same("a\rb", "a\nb") {
		t.Fatal("text is compared with plain newlines, and with nothing else changed")
	}
	if same(map[string]any{"a": int64(1)}, map[string]any{"b": int64(1)}) || same([]any{}, map[string]any{}) {
		t.Fatal("values of different shapes are the same")
	}
}

func TestResultThatDiffersIsNotWritten(t *testing.T) {
	want := []map[string]any{{"key": "DEMO-1", "n": int64(1)}, {"key": "DEMO-2"}}
	good := "[[ticket]]\nkey = \"DEMO-1\"\nn = 1\n\n[[ticket]]\nkey = \"DEMO-2\"\n"
	if err := checkList(good, want); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"a ticket fewer":         "[[ticket]]\nkey = \"DEMO-1\"\nn = 1\n",
		"a ticket more":          good + "\n[[ticket]]\nkey = \"DEMO-3\"\n",
		"another ticket changed": strings.Replace(good, "n = 1", "n = 2", 1),
		"a key of another type":  strings.Replace(good, "n = 1", "n = 1.0", 1),
		"the tickets swapped":    "[[ticket]]\nkey = \"DEMO-2\"\n\n[[ticket]]\nkey = \"DEMO-1\"\nn = 1\n",
		"TOML that is broken":    good + "x = \n",
		"another table":          good + "\n[other]\nx = 1\n",
	} {
		if err := checkList(text, want); err == nil || !strings.Contains(err.Error(), "nothing was written") {
			t.Errorf("%s: error = %v", name, err)
		}
	}

	front := map[string]any{"title": "One"}
	file := "+++\ntitle = \"One\"\n+++\n\nText.\n"
	if err := checkFile(file, front, "\nText.\n"); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"another title":       strings.Replace(file, "One", "Two", 1),
		"a key more":          strings.Replace(file, "title", "n = 1\ntitle", 1),
		"another body":        file + "More.\n",
		"no closing line":     "+++\ntitle = \"One\"\n",
		"TOML that is broken": "+++\ntitle = \n+++\n\nText.\n",
	} {
		if err := checkFile(text, front, "\nText.\n"); err == nil || !strings.Contains(err.Error(), "nothing was written") {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}

func TestByteOrderMarkIsKept(t *testing.T) {
	dir := folder(t, "demo", map[string]string{
		listFile:            bom + "[[ticket]]\nkey = \"DEMO-1\"\ntitle = \"One\"\n",
		"tickets/DEMO-2.md": bom + "+++\ntitle = \"Two\"\n+++\nText.\n",
	})
	p := open(dir)
	for _, id := range []string{"demo/DEMO-1", "demo/DEMO-2"} {
		if err := p.UpdateField(ctx, id, ticket.FieldTitle, ticket.Text("Renamed")); err != nil {
			t.Fatal(err)
		}
		if got := load(t, p, id); got.Title != "Renamed" {
			t.Fatalf("%s = %+v", id, got)
		}
	}
	if text := get(t, dir, listFile); !strings.HasPrefix(text, bom+"[[ticket]]\nkey = \"DEMO-1\"\ntitle = \"Renamed\"\n") {
		t.Errorf("list = %q", text)
	}
	if text := get(t, dir, "tickets/DEMO-2.md"); !strings.HasPrefix(text, bom+"+++\ntitle = \"Renamed\"\n") || !strings.HasSuffix(text, "+++\nText.\n") {
		t.Errorf("file = %q", text)
	}
	if _, err := p.Create(ctx, map[string]ticket.Value{ticket.FieldTitle: ticket.Text("New")}); err != nil {
		t.Fatal(err)
	}
	if text := get(t, dir, listFile); !strings.HasPrefix(text, bom+"[[ticket]]") || strings.Count(text, bom) != 1 || strings.Count(text, "[[ticket]]") != 2 {
		t.Errorf("list after a new ticket = %q", text)
	}
}
