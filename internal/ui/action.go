package ui

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/lawsmd/tui-q/ext"
	"github.com/lawsmd/tui-q/internal/ops"
	"github.com/lawsmd/tui-q/ticket"
)

// actionsFor lists the instance's actions that are offered for a ticket,
// by their place in the model's list.
func (m *Model) actionsFor(src *source, t ticket.Ticket) []int {
	var out []int
	for i, a := range src.actions {
		if a.Applies == nil || a.Applies(t, src.me) {
			out = append(out, i)
		}
	}
	return out
}

// runAction starts an action on a ticket. When the action has questions,
// a form asks them first, holding any values the action fills in, and
// saving the form starts the action.
func (m *Model) runAction(src *source, a ext.Action, t ticket.Ticket) tea.Cmd {
	var specs []ticket.FieldSpec
	if a.Fields != nil {
		specs = a.Fields(t)
	}
	if len(specs) == 0 {
		return m.doAction(src, a, t, nil)
	}
	for _, spec := range specs {
		if !formable(spec) {
			m.notice = fmt.Sprintf("%s asks for %s, which cannot be entered here.", a.Name, spec.Name)
			return nil
		}
	}
	var values map[string]ticket.Value
	if a.Values != nil {
		values = a.Values(t)
	}
	return m.openForm(src, a.Name+": "+t.Key, specs, values, func(values map[string]ticket.Value) tea.Cmd {
		return m.doAction(src, a, t, values)
	})
}

// doAction runs an action as a write: input is locked until it ends, its
// steps are shown in the status bar, and the ticket is read back after it.
func (m *Model) doAction(src *source, a ext.Action, t ticket.Ticket, values map[string]ticket.Value) tea.Cmd {
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = ext.DefaultTimeout
	}
	m.undo = nil
	label, me := a.Name+": "+t.Key, src.me
	return m.spinWith(m.ops.StartSteps(label, ops.Write, timeout, func(ctx context.Context, report func(string)) (tea.Msg, error) {
		note, err := a.Run(ctx, ext.Run{Ticket: t, Values: values, Me: me, Provider: src.prov, Progress: report})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		if note == "" {
			note = label + " finished"
		}
		return m.reloaded(src, ctx, report, t.ID, note), nil
	}))
}
