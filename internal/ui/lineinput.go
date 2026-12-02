package ui

import (
	"errors"
	"io"
	"strings"
	"unicode"

	keys "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// linePrompt is drawn before the text of a lineField, as huh draws it
// before its own inputs.
const linePrompt = "> "

// lineField is a field of one line of text in a form. It takes the place
// of huh's Input, which has no selection: text in a lineField can be
// selected with shift and the arrow keys, with ctrl+a, and with the mouse,
// and what is typed replaces what is selected. Text wider than the field is
// wrapped at spaces onto as many as lineRows rows, and scrolls by rows past
// that.
//
// The form box gives it the mouse (Model.formGesture), through the cells
// formLayers found its text drawn in.
type lineField struct {
	title, desc string
	value       *string
	validate    func(string) error
	err         error

	text []rune
	// cur is the cursor and anchor the other end of the selection, both
	// counted in runes. They are equal when nothing is selected.
	cur, anchor int
	// off is the first row in view, when the text needs more than
	// lineRows rows.
	off int

	focused bool
	dark    bool
	width   int
	theme   huh.Theme
	keymap  huh.InputKeyMap
	key     string

	// rows are the lines last drawn for the text, prompt and all, without
	// their styles, and start the cells of the prompt in each. at is where
	// formLayers found the text on the screen, as wide as the room for it.
	// wide is the room each row of the text had when it was last drawn.
	rows  []string
	start int
	at    area
	wide  int
}

// lineRows is the most rows a lineField shows of its text at once.
const lineRows = 6

// newLineField makes a field that edits *value.
func newLineField(title string, value *string) *lineField {
	f := &lineField{title: title, value: value, validate: func(string) error { return nil }, dark: true}
	f.text = []rune(*value)
	f.cur, f.anchor = len(f.text), len(f.text)
	return f
}

// Description sets the faint line under the title.
func (f *lineField) Description(d string) *lineField { f.desc = d; return f }

// Validate sets the check the text must pass before the form moves on.
func (f *lineField) Validate(v func(string) error) *lineField { f.validate = v; return f }

// selection is the selected runes, from lo up to hi.
func (f *lineField) selection() (lo, hi int) {
	return min(f.cur, f.anchor), max(f.cur, f.anchor)
}

// set replaces the runes from lo to hi with s and puts the cursor after it.
func (f *lineField) set(lo, hi int, s []rune) {
	text := make([]rune, 0, len(f.text)-(hi-lo)+len(s))
	text = append(append(append(text, f.text[:lo]...), s...), f.text[hi:]...)
	f.text = text
	f.cur = lo + len(s)
	f.anchor = f.cur
	*f.value = string(f.text)
}

// insert puts s in place of the selection. A line break or tab in pasted
// text is a space.
func (f *lineField) insert(s string) {
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(s)
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	lo, hi := f.selection()
	f.set(lo, hi, []rune(s))
}

// erase deletes the selection, or the runes from the cursor to to when
// nothing is selected. A to before the start or past the end of the text
// stops there, so backspace at the start and delete at the end do nothing.
func (f *lineField) erase(to int) {
	lo, hi := f.selection()
	if lo == hi {
		to = clamp(to, 0, len(f.text))
		lo, hi = min(f.cur, to), max(f.cur, to)
	}
	f.set(lo, hi, nil)
}

// move puts the cursor at i. With extend the selection runs from where it
// began to i; without, nothing is selected.
func (f *lineField) move(i int, extend bool) {
	f.cur = clamp(i, 0, len(f.text))
	if !extend {
		f.anchor = f.cur
	}
}

// wordLeft is where the word before i starts.
func (f *lineField) wordLeft(i int) int {
	for i > 0 && unicode.IsSpace(f.text[i-1]) {
		i--
	}
	for i > 0 && !unicode.IsSpace(f.text[i-1]) {
		i--
	}
	return i
}

// wordRight is where the word after i ends.
func (f *lineField) wordRight(i int) int {
	for i < len(f.text) && unicode.IsSpace(f.text[i]) {
		i++
	}
	for i < len(f.text) && !unicode.IsSpace(f.text[i]) {
		i++
	}
	return i
}

// edit acts on a key that is neither for the form nor for leaving the
// field.
func (f *lineField) edit(msg tea.KeyPressMsg) {
	lo, hi := f.selection()
	switch msg.String() {
	case "ctrl+a":
		f.anchor, f.cur = 0, len(f.text)
	case "left":
		if lo != hi {
			f.move(lo, false)
		} else {
			f.move(f.cur-1, false)
		}
	case "right":
		if lo != hi {
			f.move(hi, false)
		} else {
			f.move(f.cur+1, false)
		}
	case "shift+left":
		f.move(f.cur-1, true)
	case "shift+right":
		f.move(f.cur+1, true)
	case "ctrl+left", "alt+left", "alt+b":
		f.move(f.wordLeft(f.cur), false)
	case "ctrl+right", "alt+right", "alt+f":
		f.move(f.wordRight(f.cur), false)
	case "ctrl+shift+left", "alt+shift+left":
		f.move(f.wordLeft(f.cur), true)
	case "ctrl+shift+right", "alt+shift+right":
		f.move(f.wordRight(f.cur), true)
	case "home":
		f.move(0, false)
	case "end", "ctrl+e":
		f.move(len(f.text), false)
	case "shift+home":
		f.move(0, true)
	case "shift+end":
		f.move(len(f.text), true)
	case "up", "shift+up":
		f.move(f.vertical(-1), msg.String() == "shift+up")
	case "down", "shift+down":
		f.move(f.vertical(1), msg.String() == "shift+down")
	case "backspace", "ctrl+h":
		f.erase(f.cur - 1)
	case "delete", "ctrl+d":
		f.erase(f.cur + 1)
	case "ctrl+backspace", "alt+backspace", "ctrl+w":
		f.erase(f.wordLeft(f.cur))
	case "ctrl+delete", "alt+delete", "alt+d":
		f.erase(f.wordRight(f.cur))
	case "ctrl+u":
		f.erase(0)
	case "ctrl+k":
		f.erase(len(f.text))
	default:
		if msg.Text != "" && msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			f.insert(msg.Text)
		}
	}
}

// Init does nothing: the field needs no command to start.
func (f *lineField) Init() tea.Cmd { return nil }

// Update takes keys and pasted text while the field has the focus.
func (f *lineField) Update(msg tea.Msg) (huh.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		f.dark = msg.IsDark()
	case tea.PasteMsg:
		if f.focused {
			f.insert(msg.Content)
		}
	case tea.KeyPressMsg:
		if !f.focused {
			return f, nil
		}
		f.err = nil
		switch {
		case keys.Matches(msg, f.keymap.Prev):
			return f, huh.PrevField
		case keys.Matches(msg, f.keymap.Next, f.keymap.Submit):
			if f.err = f.validate(string(f.text)); f.err != nil {
				return f, nil
			}
			return f, huh.NextField
		}
		f.edit(msg)
	}
	return f, nil
}

// press puts the cursor at the cell col of row of the text, both counted
// from the top left of the room for it. With extend the selection runs to
// there.
func (f *lineField) press(col, row int, extend bool) {
	f.move(f.runeAt(col, row), extend)
}

// runeAt is the place in the text nearest the cell col of row of the room
// for it. A row above or below the room is the row past that edge, so that
// a drag past the edge brings more of the text into view.
func (f *lineField) runeAt(col, row int) int {
	spans := f.spans(f.wide)
	r := clamp(f.off+row, 0, len(spans)-1)
	lo, hi := spans[r][0], spans[r][1]
	if r < len(spans)-1 && hi > lo {
		// The place after the last rune of a row is the start of the next.
		hi--
	}
	x := 0
	for i := lo; i < hi; i++ {
		w := ansi.StringWidth(string(f.text[i]))
		if col < x+w {
			// The nearer side of a character two cells wide.
			if w > 1 && col >= x+w/2 {
				return i + 1
			}
			return i
		}
		x += w
	}
	return hi
}

// spans are the rows the text is drawn in when each has room cells, as the
// runes from lo up to hi. A row breaks after the last space that fits, or
// inside a word with no space before it. The cursor after the last rune
// needs a cell of its own, on a row of its own when the last is full.
func (f *lineField) spans(room int) [][2]int {
	room = max(room, 2)
	var out [][2]int
	lo := 0
	for lo < len(f.text) {
		used, i, space := 0, lo, -1
		for i < len(f.text) {
			w := ansi.StringWidth(string(f.text[i]))
			if used+w > room && i > lo {
				break
			}
			if unicode.IsSpace(f.text[i]) {
				space = i
			}
			used += w
			i++
		}
		if i < len(f.text) && space >= lo && space+1 < i && !unicode.IsSpace(f.text[i]) {
			i = space + 1
		}
		out = append(out, [2]int{lo, i})
		lo = i
	}
	if n := len(out); n == 0 || ansi.StringWidth(string(f.text[out[n-1][0]:]))+1 > room {
		out = append(out, [2]int{len(f.text), len(f.text)})
	}
	return out
}

// spanRow is the row of spans the rune i is drawn in. The cursor after the
// last rune is on the last row.
func spanRow(spans [][2]int, i int) int {
	for r, sp := range spans {
		if i < sp[1] {
			return r
		}
	}
	return len(spans) - 1
}

// vertical is the place in the text dy rows from the cursor, in the same
// column. Above the first row is the start of the text and below the last
// its end.
func (f *lineField) vertical(dy int) int {
	spans := f.spans(f.wide)
	r := spanRow(spans, f.cur)
	switch {
	case r+dy < 0:
		return 0
	case r+dy >= len(spans):
		return len(f.text)
	}
	col := ansi.StringWidth(string(f.text[spans[r][0]:f.cur]))
	return f.runeAt(col, r+dy-f.off)
}

// scroll moves the rows in view so that the cursor's is, and so that no row
// is left empty at the end while rows are out of view at the start.
func (f *lineField) scroll(spans [][2]int) {
	r := spanRow(spans, f.cur)
	f.off = clamp(f.off, r-lineRows+1, r)
	f.off = clamp(f.off, 0, max(len(spans)-lineRows, 0))
}

// styles are the theme's styles for the field as it is now.
func (f *lineField) styles() *huh.FieldStyles {
	theme := f.theme
	if theme == nil {
		theme = huh.ThemeFunc(huh.ThemeCharm)
	}
	if f.focused {
		return &theme.Theme(f.dark).Focused
	}
	return &theme.Theme(f.dark).Blurred
}

// room is the cells each row of the text has: the width of the field less
// its frame and the prompt.
func (f *lineField) room(st *huh.FieldStyles) int {
	return max(f.width-st.Base.GetHorizontalFrameSize()-ansi.StringWidth(linePrompt), 2)
}

// View draws the title, the description and the rows of text, with the
// selection in reverse video and the cursor as a block.
func (f *lineField) View() string {
	st := f.styles()
	inner := f.width - st.Base.GetHorizontalFrameSize()
	var sb strings.Builder
	if f.title != "" {
		sb.WriteString(st.Title.Render(ansi.Wordwrap(f.title, inner, "")) + "\n")
	}
	if f.desc != "" {
		sb.WriteString(st.Description.Render(ansi.Wordwrap(f.desc, inner, "")) + "\n")
	}

	f.wide = f.room(st)
	spans := f.spans(f.wide)
	f.scroll(spans)
	text := st.TextInput.Text
	cursor := lipgloss.NewStyle().Foreground(st.TextInput.Cursor.GetForeground()).Reverse(true)
	sel := text.Reverse(true)
	lo, hi := f.selection()
	show := f.focused && lo == hi
	f.start = ansi.StringWidth(linePrompt)
	indent := strings.Repeat(" ", f.start)

	f.rows = f.rows[:0]
	for r := f.off; r < min(f.off+lineRows, len(spans)); r++ {
		var line, plain strings.Builder
		if r == 0 {
			line.WriteString(st.TextInput.Prompt.Render(linePrompt))
			plain.WriteString(linePrompt)
		} else {
			line.WriteString(indent)
			plain.WriteString(indent)
		}
		for i := spans[r][0]; i < spans[r][1]; i++ {
			ch := string(f.text[i])
			style := text
			switch {
			case f.focused && i >= lo && i < hi:
				style = sel
			case show && i == f.cur:
				style = cursor
			}
			line.WriteString(style.Render(ch))
			plain.WriteString(ch)
		}
		if show && f.cur == len(f.text) && r == len(spans)-1 {
			line.WriteString(cursor.Render(" "))
			plain.WriteString(" ")
		}
		if r > f.off {
			sb.WriteString("\n")
		}
		f.rows = append(f.rows, plain.String())
		sb.WriteString(line.String())
	}
	return st.Base.Width(f.width).Render(sb.String())
}

// Focus gives the field the keyboard.
func (f *lineField) Focus() tea.Cmd {
	f.focused = true
	return nil
}

// Blur takes the keyboard away and checks the text.
func (f *lineField) Blur() tea.Cmd {
	f.focused = false
	f.anchor = f.cur
	*f.value = string(f.text)
	f.err = f.validate(*f.value)
	return nil
}

// Error is what the last check of the text found wrong.
func (f *lineField) Error() error { return f.err }

// Run runs the field as a form of its own.
func (f *lineField) Run() error { return huh.NewForm(huh.NewGroup(f)).Run() }

// RunAccessible is not offered: tui-q runs its forms inside its interface.
func (f *lineField) RunAccessible(io.Writer, io.Reader) error {
	return errors.New("lineField has no accessible mode")
}

// Skip reports that the field takes the focus in its turn.
func (f *lineField) Skip() bool { return false }

// Zoom reports that the field takes no more room than it needs.
func (f *lineField) Zoom() bool { return false }

// KeyBinds are the keys huh lists in its help.
func (f *lineField) KeyBinds() []keys.Binding {
	return []keys.Binding{f.keymap.Prev, f.keymap.Submit, f.keymap.Next}
}

// WithTheme sets the theme.
func (f *lineField) WithTheme(t huh.Theme) huh.Field {
	if f.theme == nil {
		f.theme = t
	}
	return f
}

// WithKeyMap takes the keys for an input from the form's keymap.
func (f *lineField) WithKeyMap(k *huh.KeyMap) huh.Field {
	f.keymap = k.Input
	return f
}

// WithWidth sets the width.
func (f *lineField) WithWidth(w int) huh.Field { f.width = w; return f }

// WithHeight does nothing: the field is as high as its lines.
func (f *lineField) WithHeight(int) huh.Field { return f }

// WithPosition does nothing: the field draws the same wherever it is.
func (f *lineField) WithPosition(huh.FieldPosition) huh.Field { return f }

// GetKey is the field's key.
func (f *lineField) GetKey() string { return f.key }

// GetValue is the text.
func (f *lineField) GetValue() any { return string(f.text) }
