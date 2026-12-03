package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/provider/fake"
	"github.com/lawsmd/tui-q/ticket"
)

// newWatched builds a model on a fake provider the test keeps, and asks
// the provider once for the state of its tickets, as the interface does
// soon after it starts.
func newWatched(t *testing.T, w, h int) (*Model, *fake.Provider) {
	t.Helper()
	prof, err := profile.Parse(testProfile)
	if err != nil {
		t.Fatal(err)
	}
	prov := fake.New(0)
	m := New(one(prof, prov), Options{})
	send(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	drain(t, m, m.Init())
	send(t, m, pollMsg{})
	return m, prov
}

func rename(t *testing.T, prov *fake.Provider, id, title string) {
	t.Helper()
	if err := prov.Edit(id, func(tk *ticket.Ticket) { tk.Title = title }); err != nil {
		t.Fatal(err)
	}
}

func TestPollWithNothingChangedDrawsNoFrame(t *testing.T) {
	m, _ := newWatched(t, 110, 30)
	m.View()
	comp := m.comp
	send(t, m, pollMsg{})
	m.View()
	if m.comp != comp {
		t.Error("a check that found nothing changed drew a frame")
	}
	// A message that does change the frame still draws one.
	send(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	m.View()
	if m.comp == comp {
		t.Error("no frame was drawn after a key")
	}
}

func TestOutsideChangeIsReadWithoutStoppingTheUser(t *testing.T) {
	m, prov := newWatched(t, 110, 30)
	rename(t, prov, "DEMO-101", "Changed by another program")

	// The check, then its answer, which starts the reads.
	_, cmd := m.Update(pollMsg{})
	if cmd == nil {
		t.Fatal("nothing was asked")
	}
	_, reads := m.Update(cmd())
	if reads == nil {
		t.Fatal("a changed stamp started no read")
	}
	q := m.queues[0]
	if m.blocked() || q.loading || len(q.loads) != 0 {
		t.Errorf("a quiet read stops the user: blocked=%v loading=%v loads=%d", m.blocked(), q.loading, len(q.loads))
	}
	if _, busy := m.ops.Current(); busy || m.ops.Busy() {
		t.Error("the status bar would name a quiet read")
	}
	if strings.Contains(screen(m), "Changed by another program") {
		t.Fatal("the change is on screen before it was read")
	}
	drain(t, m, reads)
	if !strings.Contains(screen(m), "Changed by another program") {
		t.Errorf("the change is not on screen\n%s", screen(m))
	}
	if _, failed := m.ops.Failed(); failed || len(m.ops.Log()) > 8 {
		t.Errorf("quiet reads are in the log: %d entries", len(m.ops.Log()))
	}
}

func TestOutsideChangeReachesAnOpenTicket(t *testing.T) {
	m, prov := newWatched(t, 110, 30)
	clickLayer(t, m, layerID(idRow, 0))
	id := m.tabs[0].t.ID
	rename(t, prov, id, "Changed while it was open")
	send(t, m, pollMsg{})
	if got := m.tabs[0].t.Title; got != "Changed while it was open" {
		t.Errorf("the open ticket shows %q", got)
	}
	if !strings.Contains(screen(m), "Changed while it was open") {
		t.Errorf("the change is not on screen\n%s", screen(m))
	}
}

func TestNothingIsAskedWhileTheUserIsBusy(t *testing.T) {
	m, prov := newWatched(t, 110, 30)
	rename(t, prov, "DEMO-101", "Changed under a menu")
	asked := func() bool {
		_, cmd := m.Update(pollMsg{})
		return cmd != nil
	}
	m.openMenu(m.sources[0], m.queues[0].tickets[0], 5, 5)
	if asked() {
		t.Error("the provider was asked under a menu")
	}
	m.menu = nil
	m.drag = &drag{}
	if asked() {
		t.Error("the provider was asked during a drag")
	}
	m.drag = nil
	drain(t, m, m.openForm(m.sources[0], "A form", []ticket.FieldSpec{{Name: "name", Kind: ticket.KindText}}, nil, func(map[string]ticket.Value) tea.Cmd { return nil }))
	if asked() {
		t.Error("the provider was asked under a form")
	}
	m.form = nil
	send(t, m, pollMsg{})
	if !strings.Contains(screen(m), "Changed under a menu") {
		t.Error("the change was not read once the user was free")
	}
}

func TestQuietReadIsDroppedWhileAButtonIsDown(t *testing.T) {
	m, prov := newWatched(t, 110, 30)
	rename(t, prov, "DEMO-101", "Changed under the pointer")
	_, cmd := m.Update(pollMsg{})
	_, reads := m.Update(cmd())

	// The button goes down on a row before the answers come.
	m.View()
	row := m.comp.GetLayer(layerID(idRow, 0))
	m.Update(tea.MouseClickMsg{X: row.GetX() + 20, Y: row.GetY(), Button: tea.MouseLeft})
	drain(t, m, reads)
	if strings.Contains(screen(m), "Changed under the pointer") {
		t.Fatal("the tickets changed under a button that was down")
	}
	if !m.sources[0].unread {
		t.Fatal("the source does not know its tickets are to be read again")
	}
	send(t, m, tea.MouseReleaseMsg{X: row.GetX() + 20, Y: row.GetY(), Button: tea.MouseLeft})
	m.activeTab = -1

	// Nothing has changed since, and the next time round still reads.
	send(t, m, pollMsg{})
	if !strings.Contains(screen(m), "Changed under the pointer") {
		t.Errorf("the change was not read once the button was up\n%s", screen(m))
	}
}
