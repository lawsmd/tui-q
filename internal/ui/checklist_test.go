package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/lawsmd/tui-q/internal/checklist"
	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/provider/fake"
)

// newChecklist is a model with a queue of tickets and a checklist kept in
// file, on the checklist.
func newChecklist(t *testing.T, file string, w, h int) *Model {
	t.Helper()
	prof, err := profile.Parse(`
[provider]
kind = "fake"

[[queue]]
name = "Open"
query = "status=Open"

[[queue]]
name = "Todo"
layout = "checklist"
`)
	if err != nil {
		t.Fatal(err)
	}
	prof.Queues[1].File = file
	m := New(one(prof, fake.New(0)), Options{})
	send(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	drain(t, m, m.Init())
	clickLayer(t, m, layerID(idQueueTab, 1))
	return m
}

// ask fills in the one line of the open form and saves it.
func ask(t *testing.T, m *Model, text string) {
	t.Helper()
	if m.form == nil {
		t.Fatal("no form open")
	}
	typeText(t, m, text)
	send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.form != nil {
		t.Fatal("the form stayed open")
	}
}

func TestChecklistBucketsAndItems(t *testing.T) {
	file := filepath.Join(t.TempDir(), "todo.json")
	m := newChecklist(t, file, 100, 30)
	if !strings.Contains(screen(m), "No buckets yet") {
		t.Fatalf("empty checklist:\n%s", screen(m))
	}

	clickLayer(t, m, idCheckNew)
	ask(t, m, "Home")
	clickLayer(t, m, idCheckNew)
	ask(t, m, "Work")
	clickLayer(t, m, layerID(idCheckAdd, 0))
	ask(t, m, "Fix the gate")
	clickLayer(t, m, layerID(idCheckAdd, 0))
	ask(t, m, "Paint the shed")
	clickLayer(t, m, layerID(idCheckAdd, 1))
	ask(t, m, "Write the report")

	out := screen(m)
	for _, want := range []string{"Home (2)", "Work (1)", "[ ] Fix the gate", "[ ] Paint the shed", "[ ] Write the report"} {
		if !strings.Contains(out, want) {
			t.Fatalf("no %q on screen:\n%s", want, out)
		}
	}
	if got := m.queues[1].count(); got != 3 {
		t.Fatalf("count = %d", got)
	}

	// Checking an item off hides it, and the bucket can show it again.
	clickLayer(t, m, layerID(idCheckBox, 0))
	if out := screen(m); strings.Contains(out, "Fix the gate") || !strings.Contains(out, "Home (1)") {
		t.Fatalf("after check:\n%s", out)
	}
	clickLayer(t, m, layerID(idCheckDone, 0))
	if out := screen(m); !strings.Contains(out, "[x] Fix the gate") {
		t.Fatalf("done shown:\n%s", out)
	}
	clickLayer(t, m, layerID(idCheckSort, 0))
	if b := m.queues[1].list.data.Buckets[0]; b.Order() != checklist.ByUpdated || !b.ShowDone {
		t.Fatalf("bucket: %+v", b)
	}

	// Every change is in the file.
	var l checklist.List
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &l); err != nil {
		t.Fatal(err)
	}
	if len(l.Buckets) != 2 || len(l.Buckets[0].Items) != 2 || l.Open() != 2 || !l.Buckets[0].ShowDone {
		t.Fatalf("file: %s", data)
	}
}

func TestChecklistMenus(t *testing.T) {
	m := newChecklist(t, "", 100, 30)
	clickLayer(t, m, idCheckNew)
	ask(t, m, "Home")
	clickLayer(t, m, idCheckNew)
	ask(t, m, "Work")
	clickLayer(t, m, layerID(idCheckAdd, 0))
	ask(t, m, "Fix the gate")

	clickLayer(t, m, layerID(idCheckMore, 0))
	clickItem(t, m, "Edit...")
	send(t, m, tea.KeyPressMsg{Code: tea.KeyEnd})
	ask(t, m, " today")
	clickLayer(t, m, layerID(idCheckItem, 0))
	clickItem(t, m, "Move to Work")
	l := m.queues[1].list.data
	if len(l.Buckets[0].Items) != 0 || len(l.Buckets[1].Items) != 1 || l.Buckets[1].Items[0].Title != "Fix the gate today" {
		t.Fatalf("after edit and move: %+v", l.Buckets)
	}

	clickLayer(t, m, layerID(idCheckMenu, 1))
	clickItem(t, m, "Move up")
	clickLayer(t, m, layerID(idCheckMenu, 0))
	clickItem(t, m, "Rename...")
	send(t, m, tea.KeyPressMsg{Code: tea.KeyEnd})
	ask(t, m, " stuff")
	if got := m.queues[1].list.data.Buckets[0].Name; got != "Work stuff" {
		t.Fatalf("first bucket = %q", got)
	}

	// A bucket with items asks before it is deleted.
	clickLayer(t, m, layerID(idCheckMenu, 0))
	clickItem(t, m, "Delete...")
	clickItem(t, m, "Keep")
	if len(m.queues[1].list.data.Buckets) != 2 {
		t.Fatal("Keep deleted the bucket")
	}
	clickLayer(t, m, layerID(idCheckMenu, 0))
	clickItem(t, m, "Delete...")
	clickItem(t, m, "Delete")
	if l := m.queues[1].list.data; len(l.Buckets) != 1 || l.Buckets[0].Name != "Home" {
		t.Fatalf("after delete: %+v", l.Buckets)
	}
}

func TestChecklistReadsTheFileAgainOnRefresh(t *testing.T) {
	file := filepath.Join(t.TempDir(), "todo.json")
	m := newChecklist(t, file, 100, 30)
	checklist.Open(file).Change(func(l *checklist.List) error {
		_, err := l.AddBucket("Synced")
		return err
	})
	clickLayer(t, m, idRefresh)
	if !strings.Contains(screen(m), "Synced (0)") {
		t.Fatalf("after refresh:\n%s", screen(m))
	}
}

func TestChecklistFitsEveryPane(t *testing.T) {
	m := newChecklist(t, "", 110, 30)
	checkFrames(t, m, "empty checklist")
	for _, name := range []string{"Home", "A bucket with a long name that runs on"} {
		clickLayer(t, m, idCheckNew)
		ask(t, m, name)
	}
	for range 12 {
		clickLayer(t, m, layerID(idCheckAdd, 0))
		ask(t, m, "An item with a title long enough to be cut at the edge of a narrow pane")
	}
	clickLayer(t, m, layerID(idCheckBox, 0))
	clickLayer(t, m, layerID(idCheckDone, 0))
	checkFrames(t, m, "checklist")
	m.queues[1].offset = 1000
	checkFrames(t, m, "checklist scrolled to the end")
}

func TestChecklistSettingsNameTheFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "todo.json")
	m := newChecklist(t, file, 100, 30)
	if strings.Contains(screen(m), "todo.json") {
		t.Fatalf("the path is on screen:\n%s", screen(m))
	}
	clickLayer(t, m, idGear)
	if m.menu == nil || m.menu.items[1].label != file {
		t.Fatalf("menu: %+v", m.menu)
	}
	clickItem(t, m, "Copy file path")
	if !strings.Contains(m.notice, "path of the checklist") {
		t.Fatalf("notice = %q", m.notice)
	}
}

func TestChecklistNotes(t *testing.T) {
	m := newChecklist(t, "", 60, 30)
	clickLayer(t, m, idCheckNew)
	ask(t, m, "Home")
	clickLayer(t, m, layerID(idCheckAdd, 0))
	ask(t, m, "Fix the gate")
	clickLayer(t, m, layerID(idCheckAdd, 0))
	ask(t, m, "Paint the shed")

	clickLayer(t, m, layerID(idCheckMore, 0))
	clickItem(t, m, "Add note...")
	ask(t, m, "Buy hinges")
	clickLayer(t, m, layerID(idCheckMore, 0))
	clickItem(t, m, "Add note...")
	ask(t, m, "Ask next door whether the post on their side is theirs or ours to replace")
	out := screen(m)
	for _, want := range []string{"[ ] Fix the gate", "  • Buy hinges", "  • Ask next door", "[ ] Paint the shed"} {
		if !strings.Contains(out, want) {
			t.Fatalf("no %q on screen:\n%s", want, out)
		}
	}
	// The long note wraps onto a second line under its text.
	if !strings.Contains(out, "       theirs") && !strings.Contains(out, "       ours") && !strings.Contains(out, "       replace") {
		t.Fatalf("the long note did not wrap:\n%s", out)
	}

	// A click on a note opens its menu, and the second note moves up.
	clickLayer(t, m, layerID(idCheckNote, 1))
	clickItem(t, m, "Move up")
	clickLayer(t, m, layerID(idCheckNote, 1))
	clickItem(t, m, "Delete note")
	it := m.queues[1].list.data.Buckets[0].Items[0]
	if len(it.Notes) != 1 || !strings.HasPrefix(it.Notes[0], "Ask next door") {
		t.Fatalf("notes: %q", it.Notes)
	}
	// The other item's menu still acts on that item.
	clickLayer(t, m, layerID(idCheckBox, 1))
	if l := m.queues[1].list.data; !l.Buckets[0].Items[1].Done {
		t.Fatalf("the wrong item was checked: %+v", l.Buckets[0].Items)
	}
	checkFrames(t, m, "checklist with notes")
}
