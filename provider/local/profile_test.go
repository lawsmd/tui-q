package local

import (
	"reflect"
	"strings"
	"testing"

	"github.com/lawsmd/tui-q/internal/query"
	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/ticket"
)

func queueNames(p *profile.Profile) string {
	names := make([]string, len(p.Queues))
	for i, q := range p.Queues {
		names[i] = q.Name
	}
	return strings.Join(names, ", ")
}

// checkQueries fails for a queue whose query the provider cannot run.
func checkQueries(t *testing.T, p *profile.Profile) {
	t.Helper()
	for _, q := range p.Queues {
		if _, err := query.Parse(q.Query); err != nil {
			t.Errorf("queue %s: %v", q.Name, err)
		}
	}
}

func TestDefaultProfile(t *testing.T) {
	dir := folder(t, "demo", nil)
	p, err := LoadProfile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Provider.Kind != Kind || p.Provider.BaseURL != dir {
		t.Fatalf("provider = %+v", p.Provider)
	}
	if got := queueNames(p); got != "Tasks, Board, Done" {
		t.Fatalf("queues = %s", got)
	}
	checkQueries(t, p)
	tasks, board, done := p.Queues[0], p.Queues[1], p.Queues[2]
	if tasks.Layout != profile.LayoutTable || tasks.Query != "state=open" || !tasks.InOrder() ||
		!reflect.DeepEqual(tasks.Columns, []string{"key", "title", "priority", "tags", "status", "updated"}) {
		t.Errorf("Tasks = %+v", tasks)
	}
	// The board shows every ticket, with a lane for each status.
	if board.Layout != profile.LayoutBoard || board.Query != "" || board.GroupBy != ticket.FieldStatus || board.InOrder() ||
		!reflect.DeepEqual(board.Lanes, []string{"Open", "In progress", "Done"}) ||
		!reflect.DeepEqual(board.Card, []string{"key", "title", "priority", "tags"}) {
		t.Errorf("Board = %+v", board)
	}
	if done.Layout != profile.LayoutTable || done.Query != "state=done" || done.InOrder() {
		t.Errorf("Done = %+v", done)
	}
	want := profile.TicketView{
		Main:     []string{"title", "body"},
		Sidebar:  []string{"status", "priority", "tags", "created", "updated"},
		Comments: true,
		Body:     profile.BodySlate,
	}
	if !reflect.DeepEqual(p.Ticket, want) {
		t.Errorf("ticket view = %+v", p.Ticket)
	}
	if f := p.Fields[FieldTags]; f.Type != "list" || f.Label != "Tags" {
		t.Errorf("tags = %+v", f)
	}
	if p.Label(FieldState) != "State" || p.Label(FieldProject) != "Project" {
		t.Errorf("labels = %q, %q", p.Label(FieldState), p.Label(FieldProject))
	}

	// A folder with no tickets yet has the same profile.
	none, err := LoadProfile(t.TempDir())
	if err != nil || queueNames(none) != "Tasks, Board, Done" {
		t.Fatalf("profile of a folder with no tickets = %v, %v", none, err)
	}
}

func TestProfileWithOverrides(t *testing.T) {
	dir := folder(t, "demo", map[string]string{configFile: `statuses = ["Todo", "Doing", "Shipped"]

[[queue]]
name = "Mine"
query = "state=open and tags=mine"
columns = ["key", "title"]

[[queue]]
name = "Flow"
layout = "board"

[[queue]]
name = "By area"
layout = "board"
group_by = "area"
lanes = ["kitchen", "hall"]

[ticket]
sidebar = ["status", "area"]
comments = false

[fields.area]
label = "Where"

[fields.tags]
label = "Labels"
`})
	p, err := LoadProfile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := queueNames(p); got != "Mine, Flow, By area" {
		t.Fatalf("queues = %s", got)
	}
	checkQueries(t, p)
	if flow := p.Queues[1]; flow.GroupBy != ticket.FieldStatus || !reflect.DeepEqual(flow.Lanes, []string{"Todo", "Doing", "Shipped"}) {
		t.Errorf("Flow = %+v", flow)
	}
	if area := p.Queues[2]; !reflect.DeepEqual(area.Lanes, []string{"kitchen", "hall"}) {
		t.Errorf("By area = %+v", area)
	}
	// The keys [ticket] leaves out keep their defaults.
	want := profile.TicketView{
		Main:    []string{"title", "body"},
		Sidebar: []string{"status", "area"},
		Body:    profile.BodySlate,
	}
	if !reflect.DeepEqual(p.Ticket, want) {
		t.Errorf("ticket view = %+v", p.Ticket)
	}
	if p.Label("area") != "Where" || p.Label(FieldTags) != "Labels" || p.Label(FieldState) != "State" {
		t.Errorf("labels = %q, %q, %q", p.Label("area"), p.Label(FieldTags), p.Label(FieldState))
	}
	if p.Provider.Kind != Kind || p.Provider.BaseURL != dir {
		t.Errorf("provider = %+v", p.Provider)
	}

	// The default board follows the statuses of the project.
	dir = folder(t, "demo", map[string]string{configFile: "statuses = [\"Todo\", \"Shipped\"]\n"})
	if p, err = LoadProfile(dir); err != nil || !reflect.DeepEqual(p.Queues[1].Lanes, []string{"Todo", "Shipped"}) {
		t.Fatalf("board = %+v, %v", p, err)
	}
}

func TestProfileErrors(t *testing.T) {
	for text, want := range map[string]string{
		"colour = \"red\"\n":                                 "colour \"red\" is not #rrggbb",
		"[[queue]]\nquery = \"state=open\"\n":                "queue 1 has no name",
		"[[queue]]\nname = \"A\"\nlayout = \"grid\"\n":       "layout must be",
		"[ticket]\nbody = \"html\"\n":                        "body \"html\"",
		"[fields.area]\nicons = { kitchen = \"no-such\" }\n": "no icon named",
		"[provider]\nkind = \"fake\"\n":                      "unknown key \"provider",
	} {
		dir := folder(t, "demo", map[string]string{configFile: text})
		p, err := LoadProfile(dir)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), configFile) {
			t.Errorf("%q: profile = %v, error = %v, want one with %q that names the file", text, p, err, want)
		}
	}
}

func TestAllProfile(t *testing.T) {
	p, err := AllProfile()
	if err != nil {
		t.Fatal(err)
	}
	if p.Provider.Kind != Kind {
		t.Fatalf("provider = %+v", p.Provider)
	}
	if got := queueNames(p); got != "All tickets, Priorities" {
		t.Fatalf("queues = %s", got)
	}
	checkQueries(t, p)
	all, board := p.Queues[0], p.Queues[1]
	if all.Layout != profile.LayoutTable || all.Query != "state=open" || !all.InOrder() ||
		!reflect.DeepEqual(all.Columns, []string{"project", "key", "title", "status", "priority", "tags", "updated"}) {
		t.Errorf("All tickets = %+v", all)
	}
	if board.Layout != profile.LayoutBoard || board.Query != "state=open" || board.GroupBy != ticket.FieldPriority || board.InOrder() ||
		!reflect.DeepEqual(board.Lanes, []string{"1", "2", "3", "4", "5"}) ||
		!reflect.DeepEqual(board.Card, []string{"key", "title", "project", "status"}) {
		t.Errorf("Priorities = %+v", board)
	}
	want := profile.TicketView{
		Main:     []string{"title", "body"},
		Sidebar:  []string{"project", "status", "priority", "tags", "created", "updated"},
		Comments: true,
		Body:     profile.BodySlate,
	}
	if !reflect.DeepEqual(p.Ticket, want) {
		t.Errorf("ticket view = %+v", p.Ticket)
	}
	// Each call gives a profile of its own.
	p.Queues[0].Name = "changed"
	if again, _ := AllProfile(); again.Queues[0].Name != "All tickets" {
		t.Fatal("two calls share a profile")
	}
}

// fenced returns the text of the code block of a language that follows
// the heading given in the guide.
func fenced(t *testing.T, heading, lang string) string {
	t.Helper()
	_, rest, ok := strings.Cut(Guide, "\n## "+heading+"\n")
	if !ok {
		t.Fatalf("the guide has no section %q", heading)
	}
	_, rest, ok = strings.Cut(rest, "```"+lang+"\n")
	if !ok {
		t.Fatalf("the section %q has no %s block", heading, lang)
	}
	block, _, ok := strings.Cut(rest, "\n```\n")
	if !ok {
		t.Fatalf("the %s block of %q does not end", lang, heading)
	}
	return block + "\n"
}

func TestGuideExamplesAreTicketsTqReads(t *testing.T) {
	p := open(folder(t, "demo", map[string]string{
		listFile:            fenced(t, "A ticket in the list", "toml"),
		"tickets/DEMO-8.md": fenced(t, "A ticket in its own file", "markdown"),
	}))
	list := search(t, p, "")
	if got := keys(list); got != "DEMO-8 DEMO-7" {
		t.Fatalf("keys = %q: %+v", got, list)
	}
	seven := load(t, p, "demo/DEMO-7")
	if seven.Status != "In progress" || seven.Priority != "2" || seven.Body == "" || len(seven.Comments) != 1 || seven.Comments[0].Author != "agent" {
		t.Errorf("DEMO-7 = %+v", seven)
	}
	eight := load(t, p, "demo/DEMO-8")
	if eight.Title != "Write the migration plan" || !strings.HasPrefix(eight.Body, "# Plan") || len(eight.Comments) != 1 {
		t.Errorf("DEMO-8 = %+v", eight)
	}
	// tq writes both as the guide shows them, but for the time.
	for _, id := range []string{"demo/DEMO-7", "demo/DEMO-8"} {
		before := load(t, p, id)
		if err := p.UpdateField(ctx, id, ticket.FieldPriority, ticket.Text(before.Priority)); err != nil {
			t.Fatal(err)
		}
	}
	strip := func(text string) string {
		var out []string
		for _, line := range strings.Split(text, "\n") {
			if !strings.HasPrefix(line, "updated = ") {
				out = append(out, line)
			}
		}
		return strings.Join(out, "\n")
	}
	dir := p.Projects()[0].Dir
	if got, want := strip(get(t, dir, listFile)), strip(fenced(t, "A ticket in the list", "toml")); got != want {
		t.Errorf("tq writes the list example as:\n%s\nand the guide shows:\n%s", got, want)
	}
	if got, want := strip(get(t, dir, "tickets/DEMO-8.md")), strip(fenced(t, "A ticket in its own file", "markdown")); got != want {
		t.Errorf("tq writes the file example as:\n%s\nand the guide shows:\n%s", got, want)
	}
}

func TestGuideCoversWhatAnAgentNeeds(t *testing.T) {
	for _, want := range []string{
		".tq/config.toml", ".tq/tickets.toml", ".tq/tickets/DEMO-7.md", "[[ticket]]", "[[ticket.comment]]", "[[comment]]", "+++",
		"`key`", "`title`", "`status`", "`priority`", "`tags`", "`created`", "`updated`", "`body`", "`at`", "`by`",
		"`prefix`", "`name`", "`colour`", "`statuses`", "`done`", "`new`",
		`tq new "Title" [--priority N] [--status S] [--tag T] [--body TEXT | -] [--file | --list]`,
		"tq order", "tq all order", "tq tabs", "slate ls", "body of DEMO-7", "slate edit", "about 2 seconds",
		"comment (`#`) inside the\nticket is lost",
	} {
		if !strings.Contains(Guide, want) {
			t.Errorf("the guide does not mention %q", want)
		}
	}
	// The guide follows the house style for prose.
	for _, bad := range []string{"\u2014", "\u2013", "\u2019", "\u201c", " just ", "simply", "\n---\n", "\r"} {
		if strings.Contains(Guide, bad) {
			t.Errorf("the guide has %q", bad)
		}
	}
}
