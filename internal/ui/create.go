package ui

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/lawsmd/tui-q/internal/ops"
	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/ticket"
)

// newFieldsMsg carries what a platform asks for a new ticket.
type newFieldsMsg struct {
	src      *source
	specs    []ticket.FieldSpec
	defaults map[string]ticket.Value
}

// fieldMenuMsg carries a ticket read in full for a menu of the values one
// of its fields can take, asked for at x, y.
type fieldMenuMsg struct {
	src  *source
	t    ticket.Ticket
	name string
	x, y int
}

// creator returns the way to make a ticket in the queue on screen, or nil
// when a ticket is on screen or the platform of the queue makes none.
func (m *Model) creator() (*source, provider.Creator) {
	if m.activeTab >= 0 || m.only != "" {
		return nil, nil
	}
	src := m.queues[m.activeQueue].src
	cr, _ := src.prov.(provider.Creator)
	return src, cr
}

// newTicket starts a new ticket in the platform of the queue on screen: it
// reads what the platform asks for one, which a form then asks the user.
func (m *Model) newTicket() tea.Cmd {
	src, cr := m.creator()
	if cr == nil {
		return nil
	}
	return m.start("Reading what a new ticket takes", ops.Wait, func(ctx context.Context) (tea.Msg, error) {
		specs, defaults, err := cr.NewFields(ctx)
		if err != nil {
			return nil, fmt.Errorf("new ticket: %w", err)
		}
		return newFieldsMsg{src: src, specs: specs, defaults: defaults}, nil
	})
}

// askNew opens the form for a new ticket, and makes the ticket when the
// form is saved.
func (m *Model) askNew(msg newFieldsMsg) tea.Cmd {
	src := msg.src
	cr, ok := src.prov.(provider.Creator)
	if !ok {
		return nil
	}
	for _, spec := range msg.specs {
		if !formable(spec) {
			m.notice = fmt.Sprintf("A new ticket needs %s, which cannot be entered here.", spec.Label)
			return nil
		}
	}
	return m.openForm(src, "New ticket", msg.specs, msg.defaults, func(values map[string]ticket.Value) tea.Cmd {
		return m.write("Making a ticket", nil, func(ctx context.Context, report func(string)) (tea.Msg, error) {
			report("writing it")
			t, err := cr.Create(ctx, values)
			if err != nil {
				return nil, fmt.Errorf("new ticket: %w", err)
			}
			return m.reloaded(src, ctx, report, t.ID, "Made "+t.Key), nil
		})
	})
}

// loadField reads a ticket of a queue in full, for a menu of the values
// its field name can take. A ticket of a queue comes without them.
func (m *Model) loadField(src *source, t ticket.Ticket, name string, x, y int) tea.Cmd {
	label := src.label(name)
	return m.start("Loading the values of "+label+" for "+t.Key, ops.Wait, func(ctx context.Context) (tea.Msg, error) {
		full, _, err := m.read(src, ctx, t.ID)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.Key, err)
		}
		return fieldMenuMsg{src: src, t: full, name: name, x: x, y: y}, nil
	})
}

// fieldMenu lists the values a field of a ticket can take. A click on one
// writes it.
func (m *Model) fieldMenu(msg fieldMenuMsg) {
	src, t, name := msg.src, msg.t, msg.name
	label := src.label(name)
	spec, ok := t.Spec(name)
	if !ok || spec.Kind != ticket.KindSelect || len(spec.Options) == 0 {
		m.notice = label + " of " + t.Key + " cannot be changed here."
		return
	}
	var items []menuItem
	for _, o := range spec.Options {
		items = append(items, menuItem{o.Name, func() tea.Cmd { return m.setField(src, t, name, ticket.Text(o.Name), nil) }})
	}
	m.showMenu(label+" of "+t.Key, msg.x, msg.y, items)
}
