package ui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/lawsmd/tui-q/ext"
	"github.com/lawsmd/tui-q/internal/session"
	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/provider/fake"
	"github.com/lawsmd/tui-q/ticket"
)

// counted is a fake provider that counts the searches made of it.
type counted struct {
	*fake.Provider
	mu       sync.Mutex
	searches int
}

func (c *counted) Search(ctx context.Context, query string) ([]ticket.Ticket, error) {
	c.mu.Lock()
	c.searches++
	c.mu.Unlock()
	return c.Provider.Search(ctx, query)
}

func (c *counted) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.searches
}

// owner is a fake provider that owns the keys of one project and takes no
// other.
type owner struct {
	*counted
	prefix string
}

func (o owner) Owns(input string) bool { return strings.HasPrefix(input, o.prefix) }

func (o owner) Resolve(input string) (string, error) {
	if !o.Owns(input) {
		return "", fmt.Errorf("%s is not a key of this project", input)
	}
	return o.counted.Resolve("DEMO-" + strings.TrimPrefix(input, o.prefix))
}

// newTwo builds a model with two sources, each a fake provider of its own
// that holds the same tickets under the same IDs. The second is named.
func newTwo(t *testing.T, w, h int, opts Options, second Source) (*Model, *counted, *counted) {
	t.Helper()
	parse := func() *profile.Profile {
		prof, err := profile.Parse(testProfile)
		if err != nil {
			t.Fatal(err)
		}
		return prof
	}
	a, b := &counted{Provider: fake.New(0)}, &counted{Provider: fake.New(0)}
	second.Profile, second.Provider = parse(), b
	if second.Name == "" {
		second.Name = "second"
	}
	m := New([]Source{{Profile: parse(), Provider: a}, second}, opts)
	send(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	drain(t, m, m.Init())
	return m, a, b
}

func TestQueuesOfEverySourceAreTabs(t *testing.T) {
	m, _, _ := newTwo(t, 160, 30, Options{}, Source{})
	if len(m.queues) != 6 {
		t.Fatalf("%d queues from two sources of three each", len(m.queues))
	}
	for i, q := range m.queues {
		if want := m.sources[i/3]; q.src != want {
			t.Errorf("queue %d belongs to the wrong source", i)
		}
	}
	out := screen(m)
	// A name two sources share is told apart on the tab of the later one.
	for _, want := range []string{"Open (5)", "Open, second (5)", "Board, second"} {
		if !strings.Contains(out, want) {
			t.Errorf("screen lacks %q\n%s", want, out)
		}
	}
}

func TestTheSameIDInTwoSourcesIsTwoTickets(t *testing.T) {
	m, a, b := newTwo(t, 160, 30, Options{}, Source{})
	clickLayer(t, m, layerID(idRow, 0))
	m.activeTab, m.activeQueue = -1, 3
	clickLayer(t, m, layerID(idRow, 0))
	if len(m.tabs) != 2 {
		t.Fatalf("%d tabs after opening %s from each source", len(m.tabs), m.tabs[0].t.Key)
	}
	if m.tabs[0].t.ID != m.tabs[1].t.ID || m.tabs[0].src == m.tabs[1].src {
		t.Fatalf("the tabs are %s of %p and %s of %p", m.tabs[0].t.ID, m.tabs[0].src, m.tabs[1].t.ID, m.tabs[1].src)
	}
	// Opening it again from the first source shows the tab it has.
	m.activeTab, m.activeQueue = -1, 0
	clickLayer(t, m, layerID(idRow, 0))
	if len(m.tabs) != 2 || m.activeTab != 0 {
		t.Fatalf("%d tabs, tab %d shown", len(m.tabs), m.activeTab)
	}

	// A change to the ticket of the second source leaves the first alone,
	// and reads only the queues of the second again.
	second := m.sources[1]
	id := m.tabs[1].t.ID
	wasA, wasB := a.count(), b.count()
	drain(t, m, m.setField(second, m.tabs[1].t, ticket.FieldTitle, ticket.Text("Renamed in the second"), nil))
	if got := m.tabs[1].t.Title; got != "Renamed in the second" {
		t.Errorf("the tab of the second source shows %q", got)
	}
	if got := m.tabs[0].t.Title; got == "Renamed in the second" {
		t.Error("the tab of the first source took the change")
	}
	if got, _ := a.Get(context.Background(), id); got.Title == "Renamed in the second" {
		t.Error("the provider of the first source was written to")
	}
	if a.count() != wasA {
		t.Errorf("the first source was searched %d times after a change to the second", a.count()-wasA)
	}
	if b.count() == wasB {
		t.Error("the queues of the second source were not read again")
	}
	for _, q := range m.queues {
		for _, tk := range q.tickets {
			if renamed := tk.Title == "Renamed in the second"; renamed != (q.src == second && tk.ID == id) {
				t.Errorf("queue %q of source %q holds %s as %q", q.cfg.Name, q.src.name, tk.ID, tk.Title)
			}
		}
	}
}

func TestActionsBelongToTheirSource(t *testing.T) {
	var ran []provider.Provider
	act := ext.Action{Name: "Escalate", Run: func(_ context.Context, r ext.Run) (string, error) {
		ran = append(ran, r.Provider)
		return "", nil
	}}
	m, _, b := newTwo(t, 160, 30, Options{}, Source{Actions: []ext.Action{act}})
	names := func() string {
		var out []string
		for _, it := range m.menu.items {
			out = append(out, it.label)
		}
		return strings.Join(out, "|")
	}
	m.openMenu(m.queues[0].src, m.queues[0].tickets[0], 5, 5)
	if strings.Contains(names(), "Escalate") {
		t.Errorf("a ticket of the first source is offered the action of the second: %s", names())
	}
	m.menu = nil
	m.openMenu(m.queues[3].src, m.queues[3].tickets[0], 5, 5)
	if !strings.Contains(names(), "Escalate") {
		t.Fatalf("a ticket of the second source is not offered its action: %s", names())
	}
	for _, it := range m.menu.items {
		if it.label == "Escalate" {
			m.menu = nil
			drain(t, m, it.run())
		}
	}
	if len(ran) != 1 || ran[0] != provider.Provider(b) {
		t.Errorf("the action ran %d times, with %v", len(ran), ran)
	}
}

func TestJumpAsksTheSourceThatOwnsTheKey(t *testing.T) {
	m, _, b := newTwo(t, 160, 30, Options{}, Source{})
	second := m.sources[1]
	second.prov = owner{counted: b, prefix: "LOCAL-"}
	src, id, err := m.resolve("LOCAL-104")
	if err != nil || src != second || id != "DEMO-104" {
		t.Fatalf("resolve = %p, %q, %v; want the second source", src, id, err)
	}
	// A key nobody owns goes to the source on screen, then to the rest.
	if src, _, err := m.resolve("DEMO-104"); err != nil || src != m.sources[0] {
		t.Fatalf("resolve = %p, %v; want the first source", src, err)
	}
	m.activeQueue = 3
	// The second source is on screen now, and takes no key but its own.
	if src, _, err := m.resolve("DEMO-104"); err != nil || src != m.sources[0] {
		t.Fatalf("resolve with the second source shown = %p, %v; want the first, which takes the key", src, err)
	}
	if _, _, err := m.resolve("no ticket"); err == nil {
		t.Error("text that names no ticket was resolved")
	}

	send(t, m, key('/'))
	for _, r := range "LOCAL-104" {
		send(t, m, key(r))
	}
	send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(m.tabs) != 1 || m.tabs[0].src != second || m.tabs[0].t.Key != "DEMO-104" {
		t.Fatalf("the jump box opened %d tabs", len(m.tabs))
	}
}

func TestSessionNamesATicketAsItsSourceDoes(t *testing.T) {
	dir := t.TempDir()
	ref := func(tk ticket.Ticket) string { return "second/" + tk.Key }
	m, _, _ := newTwo(t, 160, 30, Options{Session: session.Open(dir)}, Source{Ref: ref})
	clickLayer(t, m, layerID(idRow, 0))
	m.activeTab, m.activeQueue = -1, 3
	clickLayer(t, m, layerID(idRow, 0))
	states, err := session.List(dir)
	if err != nil || len(states) != 1 || len(states[0].Tabs) != 2 {
		t.Fatalf("session = %+v, %v", states, err)
	}
	key := m.tabs[0].t.Key
	if got := states[0].Tabs[0].Key; got != key {
		t.Errorf("the ticket of the first source is listed as %q", got)
	}
	if got := states[0].Tabs[1].Key; got != "second/"+key {
		t.Errorf("the ticket of the second source is listed as %q", got)
	}
}

func TestFrameMatchesPaneWithTwoSources(t *testing.T) {
	m, _, _ := newTwo(t, 110, 30, Options{}, Source{})
	checkFrames(t, m, "table of the first source")
	m.activeQueue = 5
	checkFrames(t, m, "board of the second source")
	m.activeQueue = 3
	clickLayer(t, m, layerID(idRow, 0))
	checkFrames(t, m, "ticket of the second source")
}

func TestStartingOnATicketOfTheSecondSource(t *testing.T) {
	m, a, _ := newTwo(t, 110, 30, Options{Ticket: "DEMO-104", TicketSource: 1}, Source{})
	if len(m.tabs) != 1 || m.tabs[0].src != m.sources[1] {
		t.Fatalf("%d tabs", len(m.tabs))
	}
	if a.count() != 0 {
		t.Error("a queue was read in an interface started on one ticket")
	}
}
