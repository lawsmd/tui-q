package ui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/lawsmd/tui-q/internal/ops"
)

// quits sends a left press and release on a cell and reports whether one of
// them closed the program.
func quits(m *Model, x, y int) bool {
	for _, msg := range []tea.Msg{
		tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft},
	} {
		if _, cmd := m.Update(msg); ended(cmd) {
			return true
		}
	}
	return false
}

func ended(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	switch msg := cmd().(type) {
	case tea.QuitMsg:
		return true
	case tea.BatchMsg:
		for _, c := range msg {
			if ended(c) {
				return true
			}
		}
	}
	return false
}

func TestQuitButtonIsInTheCorner(t *testing.T) {
	for _, w := range []int{60, 110, 200} {
		m := newModel(t, w, 30)
		m.View()
		quit, refresh := m.comp.GetLayer(idQuit), m.comp.GetLayer(idRefresh)
		if quit == nil || refresh == nil {
			t.Fatalf("width %d: the corner lacks a button", w)
		}
		if quit.GetY() != 0 || quit.GetX()+lipgloss.Width(quit.GetContent()) != w {
			t.Errorf("width %d: the button is at %d,%d, not in the corner", w, quit.GetX(), quit.GetY())
		}
		if end := refresh.GetX() + lipgloss.Width(refresh.GetContent()); end != quit.GetX()-1 {
			t.Errorf("width %d: refresh ends at %d and the button begins at %d", w, end, quit.GetX())
		}
		if quits(m, refresh.GetX(), 0) {
			t.Errorf("width %d: refresh closed the program", w)
		}
	}
}

func TestQuitButtonClosesTheProgram(t *testing.T) {
	m := newModel(t, 110, 30)
	m.View()
	if !quits(m, 109, 0) {
		t.Error("a click in the corner did not close the program")
	}

	// It works while a request is waited on.
	m = newModel(t, 110, 30)
	m.View()
	m.start("Moving DEMO-101", ops.Write, func(context.Context) (tea.Msg, error) { return nil, nil })
	m.View()
	if !quits(m, 109, 0) {
		t.Error("a click in the corner did not close the program during a write")
	}
}
