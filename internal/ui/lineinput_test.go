package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestLineFieldEraseAtEnds checks that backspace at the start of the text and
// delete at its end leave the field as it is.
func TestLineFieldEraseAtEnds(t *testing.T) {
	v := "Fix the login page"
	f := newLineField("Title", &v)
	f.edit(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	f.edit(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if v != "" {
		t.Fatalf("after ctrl+a and backspace the value is %q", v)
	}
	f.edit(tea.KeyPressMsg{Code: tea.KeyBackspace})
	f.edit(tea.KeyPressMsg{Code: tea.KeyDelete})
	if v != "" || f.cur != 0 {
		t.Fatalf("on an empty field the value is %q and the cursor %d", v, f.cur)
	}

	v = "ab"
	f = newLineField("Title", &v)
	f.edit(tea.KeyPressMsg{Code: tea.KeyDelete})
	f.edit(tea.KeyPressMsg{Code: tea.KeyHome})
	f.edit(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if v != "ab" {
		t.Fatalf("delete at the end and backspace at the start left %q", v)
	}
}
