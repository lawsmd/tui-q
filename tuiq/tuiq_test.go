package tuiq

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lawsmd/tui-q/internal/registry"
	"github.com/lawsmd/tui-q/internal/session"
	"github.com/lawsmd/tui-q/internal/ui"
	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/provider/fake"
)

// fakeSource is a source on the fake provider.
func fakeSource(t *testing.T, text string) from {
	t.Helper()
	prof, err := profile.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return from{Source: ui.Source{Name: "fake", Profile: prof, Provider: fake.New(0)}, title: "fake"}
}

// home points what tq keeps on this machine at a folder of the test: the
// list of projects, and the folders of the open tabs.
func home(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "HOME"} {
		t.Setenv(name, dir)
	}
	t.Setenv(profile.EnvOverride, "")
}

// project makes a folder for a project and returns it.
func project(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// newIn runs "tq new" in a folder and returns the name it printed.
func newIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := newTicket(&out, strings.NewReader(""), dir, args); err != nil {
		t.Fatalf("tq new %q: %v", args, err)
	}
	return strings.TrimSpace(out.String())
}

func TestTicketArg(t *testing.T) {
	sources := []from{fakeSource(t, orderProfile)}
	for _, c := range []struct {
		arg  string
		rest []string
		want string // empty when the argument is refused
	}{
		{arg: "https://example.com/browse/DEMO-104", want: "DEMO-104"},
		{arg: "https://example.com/browse/DEMO-104?focusedCommentId=5", want: "DEMO-104"},
		{arg: "demo-104", want: "DEMO-104"},
		{arg: "104", want: "DEMO-104"},
		{arg: "chekc"},
		{arg: "--queue"},
		{arg: "DEMO-104", rest: []string{"extra"}},
	} {
		n, got, err := ticketArg(sources, c.arg, c.rest)
		if (err != nil) != (c.want == "") || got != c.want || n != 0 {
			t.Errorf("ticketArg(%q, %q) = %d, %q, %v; want %q", c.arg, c.rest, n, got, err, c.want)
		}
	}
}

func TestTicketArgGoesToTheSourceThatOwnsTheKey(t *testing.T) {
	home(t)
	dir := project(t, "notes")
	name := newIn(t, dir, "First")
	if name != "notes/NOTES-1" {
		t.Fatalf("tq new printed %q", name)
	}
	local, err := localSource(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	// The platform is first, and would take any key of the shape ABC-1.
	sources := []from{fakeSource(t, orderProfile), local}
	for arg, want := range map[string]int{"NOTES-1": 1, "notes/NOTES-1": 1, "DEMO-104": 0, "104": 0} {
		n, id, err := ticketArg(sources, arg, nil)
		if err != nil || n != want {
			t.Errorf("ticketArg(%q) = source %d, %q, %v; want source %d", arg, n, id, err, want)
		}
	}
	if _, _, err := ticketArg(sources, "no ticket here", nil); err == nil {
		t.Error("text that names no ticket was taken")
	}
}

func TestSourcesOfAFolder(t *testing.T) {
	home(t)
	work := project(t, "work")
	inside := filepath.Join(work, "api")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	elsewhere := project(t, "elsewhere")
	cfg := config{profileText: orderProfile, roots: []string{work}}

	titles := func(dir string) string {
		t.Helper()
		sources, err := cfg.sources("", dir)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, src := range sources {
			out = append(out, src.title)
		}
		return strings.Join(out, " | ")
	}
	if got := titles(inside); got != "fake" {
		t.Errorf("in a folder the profile covers: %s", got)
	}
	if got := titles(elsewhere); got != "local tickets of elsewhere" {
		t.Errorf("outside the folders the profile covers: %s", got)
	}
	// Nothing was written for a folder that has no tickets.
	if _, err := os.Stat(filepath.Join(elsewhere, storeFolder)); err == nil {
		t.Error("looking at a folder made its .tq folder")
	}
	path, _ := registry.Path()
	if listed, _ := registry.Read(path); len(listed) != 0 {
		t.Errorf("a folder with no tickets was listed: %+v", listed)
	}

	newIn(t, inside, "A task beside the platform's")
	if got := titles(inside); got != "fake | local tickets of api" {
		t.Errorf("in a covered folder that has tickets: %s", got)
	}
	if listed, _ := registry.Read(path); len(listed) != 1 || listed[0].ID != "api" {
		t.Errorf("the folder was not listed with its first ticket: %+v", listed)
	}

	// A program with no profile shows local tickets everywhere.
	if sources, err := (config{}).sources("", work); err != nil || len(sources) != 1 || !sources[0].local {
		t.Errorf("with no profile: %+v, %v", sources, err)
	}
	if _, err := (config{}).sources(modeDemo, work); err == nil {
		t.Error("a program with no demo started one")
	}
	demo, err := (config{demo: orderProfile}).sources(modeDemo, inside)
	if err != nil || len(demo) != 1 || demo[0].local {
		t.Errorf("the demo: %+v, %v", demo, err)
	}
}

func TestNewMakesALocalTicket(t *testing.T) {
	home(t)
	dir := project(t, "Garden Plan")
	sub := filepath.Join(dir, "beds")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	// The title may come before the flags or after them.
	first := newIn(t, dir, "Order seeds", "--priority", "1", "--tag", "spring", "--tag", "shop", "--body", "Peas and beans.")
	if first != "garden-plan/GARDEN-1" && !strings.HasSuffix(first, "-1") {
		t.Fatalf("the first ticket is %q", first)
	}
	// A folder under the project makes its tickets in the project.
	second := newIn(t, sub, "--file", "--status", "In progress", "Dig the beds")
	if !strings.HasSuffix(second, "-2") || strings.Split(second, "/")[0] != strings.Split(first, "/")[0] {
		t.Fatalf("the second ticket is %q, after %q", second, first)
	}
	if _, err := os.Stat(filepath.Join(sub, storeFolder)); err == nil {
		t.Error("a folder under the project got tickets of its own")
	}
	list, err := os.ReadFile(filepath.Join(dir, storeFolder, "tickets.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`title = "Order seeds"`, "priority = 1", `"spring"`, "Peas and beans."} {
		if !strings.Contains(string(list), want) {
			t.Errorf("tickets.toml lacks %s:\n%s", want, list)
		}
	}
	key := strings.Split(second, "/")[1]
	file, err := os.ReadFile(filepath.Join(dir, storeFolder, "tickets", key+".md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(file), `status = "In progress"`) || !strings.Contains(string(file), "Dig the beds") {
		t.Errorf("the ticket file:\n%s", file)
	}

	var out bytes.Buffer
	if err := newTicket(&out, strings.NewReader("From the\nstandard input.\n"), dir, []string{"Read me", "--body", "-"}); err != nil {
		t.Fatal(err)
	}
	list, _ = os.ReadFile(filepath.Join(dir, storeFolder, "tickets.toml"))
	if !strings.Contains(string(list), "standard input.") {
		t.Errorf("the description from the standard input is missing:\n%s", list)
	}

	for _, bad := range [][]string{
		{},
		{"  "},
		{"Two", "titles"},
		{"A title", "--priority", "9"},
		{"A title", "--status", "Nowhere"},
		{"A title", "--file", "--list"},
	} {
		if err := newTicket(&out, strings.NewReader(""), dir, bad); err == nil {
			t.Errorf("tq new %q was accepted", bad)
		}
	}
}

func TestOrderAndAllNameLocalTicketsByProject(t *testing.T) {
	home(t)
	one, two := project(t, "one"), project(t, "two")
	newIn(t, one, "Later", "--priority", "4")
	newIn(t, one, "Sooner", "--priority", "1")
	newIn(t, two, "In the other project", "--priority", "2")
	newIn(t, two, "Finished", "--status", "Done")

	local, err := localSource(one, true)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := order(&out, []from{local}, nil); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(),
		"Working order from tq (local tickets of one)",
		"A ticket named project/KEY is a local ticket",
		"Queue 1: Tasks (table, 2 tickets)",
		"1. one/ONE-2  [Open]  Sooner",
		"2. one/ONE-1  [Open]  Later",
	)
	if strings.Contains(out.String(), "ticketing platform") || strings.Contains(out.String(), "Board") {
		t.Errorf("the order of a folder with local tickets alone:\n%s", out.String())
	}

	// Beside a platform, both notices are printed, and a queue name the
	// two share carries the name of the later source.
	out.Reset()
	platform := fakeSource(t, strings.Replace(orderProfile, `name = "Mine"`, `name = "Tasks"`, 1))
	if err := order(&out, []from{platform, local}, []string{"--queue", "tasks"}); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(),
		"Working order from tq (fake; local tickets of one)",
		"access to the ticketing platform",
		"A ticket named project/KEY is a local ticket",
		"Queue 1: Tasks (table)",
		"DEMO-104",
		"Queue 2: Tasks, local (table, 2 tickets)",
		"one/ONE-2",
	)

	all, err := allSource()
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := order(&out, []from{all}, nil); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(),
		"Working order from tq (local tickets of every project)",
		"Queue 1: All tickets (table, 3 tickets)",
		"1. one/ONE-2  [Open]  Sooner",
		"2. two/TWO-1  [Open]  In the other project",
		"3. one/ONE-1  [Open]  Later",
	)
	if strings.Contains(out.String(), "Finished") {
		t.Errorf("a finished ticket is in the order:\n%s", out.String())
	}

	out.Reset()
	if err := check(&out, []from{platform, all}); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(), "fake\n", "Signed in as", "local tickets of every project\n", "No account", "All tickets (table): 3 tickets")
}

func TestAllNeedsAListedProject(t *testing.T) {
	home(t)
	if _, err := allSource(); err == nil || !strings.Contains(err.Error(), "tq new") {
		t.Fatalf("with no project listed: %v", err)
	}
	// A listed folder that has lost its tickets is left out.
	dir := project(t, "gone")
	newIn(t, dir, "Soon gone")
	if err := os.RemoveAll(filepath.Join(dir, storeFolder)); err != nil {
		t.Fatal(err)
	}
	if _, err := allSource(); err == nil {
		t.Fatal("a folder with no tickets counted as a project")
	}
}

func TestGuideEndsWithTheFolder(t *testing.T) {
	home(t)
	dir := project(t, "guide me")
	var out bytes.Buffer
	if err := guide(&out, dir, nil); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(),
		"# Local tickets",
		"## This folder",
		"This folder has no tickets yet.",
		filepath.Join(dir, storeFolder),
		"The statuses are `Open`, `In progress` and `Done`. A finished ticket has the status `Done`.",
		"an entry in `tickets.toml`",
	)
	if _, err := os.Stat(filepath.Join(dir, storeFolder)); err == nil {
		t.Error("the guide made the .tq folder")
	}
	newIn(t, dir, "Now it has one")
	out.Reset()
	if err := guide(&out, filepath.Join(dir), nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "The tickets of this folder are in") {
		t.Errorf("the guide of a folder with tickets:\n%s", out.String())
	}
	if err := guide(&out, dir, []string{"extra"}); err == nil {
		t.Error("an argument was accepted")
	}
}

func TestTabsReadsTheFolderOfEachSource(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	w := session.Open(b)
	defer w.Close()
	if err := w.Put(1, []session.Tab{{Key: "one/ONE-2", Status: "Open", Title: "Sooner", Shown: true}}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	// The interface of this process is found in the second folder, and is
	// listed once though the folder is given twice.
	if err := tabs(&out, []string{a, b, b}, true, nil); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(), "Tickets open in tq", "A ticket named project/KEY is a local ticket", "* 1. one/ONE-2  [Open]  Sooner")
	if strings.Count(out.String(), "one/ONE-2") != 1 {
		t.Errorf("the interface is listed more than once:\n%s", out.String())
	}
}
