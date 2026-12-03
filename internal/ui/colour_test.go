package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// coloured gives every ticket of every queue a colour, as a platform that
// shows the tickets of several groups together does.
func coloured(m *Model) {
	colours := []string{"#3d8bff", "#7ee787", "#ff7b72"}
	for _, q := range m.queues {
		for i := range q.tickets {
			q.tickets[i].Colour = colours[i%len(colours)]
		}
	}
}

func TestRowAndCardShowTheColourOfTheirTicket(t *testing.T) {
	m := newModel(t, 110, 30)
	m.View()
	plain := m.comp.GetLayer(layerID(idRow, 0)).GetContent()
	coloured(m)
	m.View()
	row := m.comp.GetLayer(layerID(idRow, 0)).GetContent()
	if got, want := lipgloss.Width(row), lipgloss.Width(plain); got != want {
		t.Errorf("a row with a colour is %d cells wide, and one without %d", got, want)
	}
	if ansi.Strip(row) != ansi.Strip(plain) {
		t.Errorf("the colour changed the text of the row:\n%q\n%q", ansi.Strip(row), ansi.Strip(plain))
	}
	// 3d8bff is 61, 139, 255: once behind the first cell, once in the key.
	if n := strings.Count(row, "61;139;255"); n != 2 {
		t.Errorf("the row names its colour %d times, want 2: %q", n, row)
	}

	m.activeQueue = 2
	for i := range m.queues[2].tickets {
		m.queues[2].tickets[i].Colour = ""
	}
	m.View()
	plain = m.comp.GetLayer(layerID(idCard, 0)).GetContent()
	coloured(m)
	m.View()
	card := m.comp.GetLayer(layerID(idCard, 0)).GetContent()
	if lipgloss.Width(card) != lipgloss.Width(plain) || lipgloss.Height(card) != lipgloss.Height(plain) {
		t.Errorf("a card with a colour is %dx%d, and one without %dx%d",
			lipgloss.Width(card), lipgloss.Height(card), lipgloss.Width(plain), lipgloss.Height(plain))
	}
	if !strings.Contains(card, "61;139;255") {
		t.Errorf("the card does not show its colour: %q", card)
	}
}

func TestFrameMatchesPaneWithColouredTickets(t *testing.T) {
	m := newModel(t, 110, 30)
	coloured(m)
	checkFrames(t, m, "table of coloured tickets")
	// Columns scrolled sideways take the key out of the table.
	m.queues[0].colOffset = 2
	checkFrames(t, m, "table of coloured tickets scrolled sideways")
	m.activeQueue = 2
	checkFrames(t, m, "board of coloured tickets")
	m.drag = &drag{index: 0, x: 159, y: 39}
	checkFrames(t, m, "coloured card being dragged")
}
