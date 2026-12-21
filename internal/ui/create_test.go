package ui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/provider/fake"
	"github.com/lawsmd/tui-q/ticket"
)

func TestNewButtonMakesATicket(t *testing.T) {
	m := newModel(t, 130, 40)
	before := len(m.queues[0].tickets)
	clickLayer(t, m, idNew)
	if m.form == nil {
		t.Fatalf("no form after the new button\n%s", screen(m))
	}
	out := screen(m)
	for _, want := range []string{"New ticket", "Title", "Type", "Priority", "cancel"} {
		if !strings.Contains(out, want) {
			t.Errorf("form lacks %q\n%s", want, out)
		}
	}
	checkFrames(t, m, "form for a new ticket")
	send(t, m, tea.WindowSizeMsg{Width: 130, Height: 40})

	typeText(t, m, "Made from the queue")
	// Enter on the title, then on the type and the priority as they stand.
	for range 3 {
		send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	if m.form != nil {
		t.Fatalf("the form is still open\n%s", screen(m))
	}
	got, err := m.sources[0].prov.Get(context.Background(), "DEMO-113")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Made from the queue" || got.Type != fake.Types[1] || got.Priority != fake.Priorities[1] {
		t.Errorf("made %q, a %s of priority %s", got.Title, got.Type, got.Priority)
	}
	if len(m.queues[0].tickets) != before+1 {
		t.Errorf("the queue has %d tickets, and had %d", len(m.queues[0].tickets), before)
	}
	if m.activeTab != -1 {
		t.Error("the queue did not stay on screen")
	}
	if !strings.Contains(screen(m), "Made DEMO-113") {
		t.Errorf("the status bar does not say what was made\n%s", screen(m))
	}
}

func TestNewKeyOpensTheForm(t *testing.T) {
	m := newModel(t, 130, 40)
	send(t, m, key('n'))
	if m.form == nil {
		t.Fatal("no form after n")
	}
	m.form = nil
	// A ticket on screen has no queue to make one in.
	clickLayer(t, m, layerID(idRow, 0))
	send(t, m, key('n'))
	if m.form != nil {
		t.Error("n opened the form over a ticket")
	}
	m.View()
	if m.comp.GetLayer(idNew) != nil {
		t.Error("the new button is drawn over a ticket")
	}
}

func TestNoNewButtonWithoutACreator(t *testing.T) {
	prof, err := profile.Parse(testProfile)
	if err != nil {
		t.Fatal(err)
	}
	// Wrapped in the interface, the fake provider can no longer make one.
	prov := struct{ provider.Provider }{fake.New(0)}
	m := New(one(prof, prov), Options{})
	send(t, m, tea.WindowSizeMsg{Width: 130, Height: 40})
	drain(t, m, m.Init())
	m.View()
	if m.comp.GetLayer(idNew) != nil {
		t.Error("a platform that makes no tickets has the new button")
	}
	send(t, m, key('n'))
	if m.form != nil {
		t.Error("n opened a form")
	}

	only := New(one(prof, fake.New(0)), Options{Ticket: "DEMO-104"})
	send(t, only, tea.WindowSizeMsg{Width: 130, Height: 40})
	drain(t, only, only.Init())
	only.View()
	if only.comp.GetLayer(idNew) != nil {
		t.Error("an interface started on one ticket has the new button")
	}
}

func TestNewButtonGivesWayToTheQueueTabs(t *testing.T) {
	// In the narrowest pane the tabs need the room, and n still works.
	m := newModel(t, 56, 20)
	m.View()
	if m.comp.GetLayer(idNew) != nil || m.comp.GetLayer(layerID(idQueueTab, 2)) == nil {
		t.Fatal("the new button took the room of a queue tab")
	}
	send(t, m, key('n'))
	if m.form == nil {
		t.Fatal("n opened no form in a narrow pane")
	}
	checkFrames(t, m, "form for a new ticket in a narrow pane")
}

func TestNewButtonLightsUnderTheMouse(t *testing.T) {
	m := newModel(t, 110, 30)
	m.View()
	l := m.comp.GetLayer(idNew)
	if l == nil {
		t.Fatal("no new button")
	}
	if w := lipgloss.Width(l.GetContent()); l.GetX() < 0 || l.GetX()+w > 110 {
		t.Errorf("the button starts at cell %d and is %d wide", l.GetX(), w)
	}
	send(t, m, tea.MouseMotionMsg{X: l.GetX(), Y: l.GetY()})
	m.View()
	if lit, plain := m.comp.GetLayer(idNew).GetContent(), m.styles.Button.Render("new"); lit == plain {
		t.Error("the new button does not light under the mouse")
	}
}

func TestRowMenuSetsThePriority(t *testing.T) {
	m := newModel(t, 130, 40)
	tk := m.queues[0].tickets[0]
	m.openMenu(m.sources[0], tk, 5, 5)
	clickItem(t, m, "Set priority...")
	if m.menu == nil || !strings.Contains(m.menu.title, "Priority of "+tk.Key) {
		t.Fatalf("no menu of priorities\n%s", screen(m))
	}
	want := fake.Priorities[0]
	if tk.Priority == want {
		want = fake.Priorities[2]
	}
	clickItem(t, m, want)
	if got := stored(t, m, tk.ID).Priority; got != want {
		t.Errorf("priority = %q, want %q", got, want)
	}
}

func TestAssignItemsNeedAnAccount(t *testing.T) {
	m := newModel(t, 130, 40)
	labels := func() string {
		var out []string
		for _, it := range m.menu.items {
			out = append(out, it.label)
		}
		return strings.Join(out, "|")
	}
	tk := m.queues[0].tickets[0]
	m.openMenu(m.sources[0], tk, 5, 5)
	if !strings.Contains(labels(), "Assign to...") {
		t.Errorf("no way to assign with an account: %s", labels())
	}
	m.menu = nil
	m.sources[0].me = ticket.User{}
	m.openMenu(m.sources[0], tk, 5, 5)
	if strings.Contains(labels(), "Assign") {
		t.Errorf("a platform with no account offers to assign: %s", labels())
	}
}
