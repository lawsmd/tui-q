package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/lawsmd/tui-q/ticket"
)

// menu is a list of things to click, drawn over everything else. The
// context menu of a ticket is one; so are the lists of moves, of people to
// assign to, and of the options of a field.
type menu struct {
	// x and y are where the pointer was when the menu opened.
	x, y  int
	title string
	items []menuItem
	// offset is the first item drawn when the pane is too short for all
	// of them.
	offset int
}

// menuItem is one line of a menu. A line with no run is a heading: it is
// drawn faint and a click on it does nothing.
type menuItem struct {
	label string
	run   func() tea.Cmd
}

// showMenu opens a menu at a screen position.
func (m *Model) showMenu(title string, x, y int, items []menuItem) {
	if len(items) > 0 {
		m.menu = &menu{x: x, y: y, title: title, items: items}
	}
}

// openMenu opens the context menu of a ticket: by a right-click or
// middle-click on a row or card, or by a click on the menu button.
func (m *Model) openMenu(src *source, t ticket.Ticket, x, y int) {
	items := []menuItem{
		{"Open", func() tea.Cmd { return m.openTicket(src, t) }},
	}
	if t.URL != "" {
		items = append(items,
			menuItem{openName(t), func() tea.Cmd { return m.openURL(t) }},
			menuItem{"Copy link", func() tea.Cmd { return m.copy(t.URL, "link to "+t.Key) }},
		)
	}
	items = append(items,
		menuItem{"Copy key", func() tea.Cmd { return m.copy(t.Key, t.Key) }},
		menuItem{"Move to...", func() tea.Cmd { return m.loadTransitions(src, t, x, y) }},
	)
	items = append(items, menuItem{"Set priority...", func() tea.Cmd { return m.loadField(src, t, ticket.FieldPriority, x, y) }})
	// A platform with no account has nobody to give a ticket to.
	if src.me.ID != "" {
		if !strings.EqualFold(t.Assignee, src.me.Name) {
			items = append(items, menuItem{"Assign to me", func() tea.Cmd { return m.assign(src, t, src.me) }})
		}
		items = append(items, menuItem{"Assign to...", func() tea.Cmd { m.assignMenu(src, t, x, y); return nil }})
	}
	for _, i := range m.actionsFor(src, t) {
		items = append(items, menuItem{src.actions[i].Name, func() tea.Cmd { return m.runAction(src, src.actions[i], t) }})
	}
	m.showMenu(t.Key, x, y, items)
}

// copy puts text on the clipboard through the terminal.
func (m *Model) copy(text, what string) tea.Cmd {
	m.notice = "Copied " + what
	return tea.SetClipboard(text)
}

// commentText is a comment as it is copied: its Markdown, with the name of
// a file where the comment shows one. The address of the file means
// nothing outside tq.
func commentText(c ticket.Comment) string {
	body := c.Body
	refs := ticket.Refs(body)
	for i := len(refs) - 1; i >= 0; i-- {
		body = body[:refs[i].Start] + refs[i].Name + body[refs[i].End:]
	}
	return strings.TrimSpace(body)
}

// menuLayers draws the menu as a box over everything else, moved as needed
// to stay inside the pane. The box takes clicks on its border and title;
// each item is its own layer above it. A menu taller than the pane shows
// part of its items and scrolls with the wheel.
func (m *Model) menuLayers() []*lipgloss.Layer {
	s := m.styles
	mn := m.menu
	items := 0
	for _, it := range mn.items {
		items = max(items, lipgloss.Width(it.label))
	}
	room := max(m.w-4, 1)
	wrap := min(max(items, menuTitleWidth), room)
	heads := menuTitle(mn.title, wrap)
	visible := clamp(m.floor()-2-len(heads), 1, len(mn.items))
	mn.offset = clamp(mn.offset, 0, len(mn.items)-visible)
	if visible < len(mn.items) {
		heads = menuTitle(mn.title+fmt.Sprintf("  %d-%d of %d", mn.offset+1, mn.offset+visible, len(mn.items)), wrap)
	}
	inner := items
	for _, h := range heads {
		inner = max(inner, lipgloss.Width(h))
	}
	inner = min(inner, room)
	w := inner + 4
	var lines []string
	for _, h := range heads {
		lines = append(lines, s.MenuTitle.Render(fit(h, inner)))
	}
	for range visible {
		lines = append(lines, s.MenuItem.Render(blank(inner, 1)))
	}
	rows := box(lines, w, s.MenuBorder)

	x := clamp(mn.x, 0, m.w-w)
	y := clamp(mn.y, 0, m.floor()-len(rows))
	layers := []*lipgloss.Layer{lipgloss.NewLayer(strings.Join(rows, "\n")).ID(idMenu).X(x).Y(y).Z(zMenu)}
	for i := 0; i < visible; i++ {
		n := mn.offset + i
		style := s.MenuItem
		if mn.items[n].run == nil {
			style = s.MenuTitle
		}
		item := style.Render(fit(" "+mn.items[n].label, w-2))
		layers = append(layers, lipgloss.NewLayer(item).ID(layerID(idMenuItem, n)).X(x+1).Y(y+1+len(heads)+i).Z(zMenuItem))
	}
	return layers
}

// openName names the control that opens the link of a ticket. A ticket
// kept in a file on this machine has the file as its link, and the file
// opens in the program for its type.
func openName(t ticket.Ticket) string {
	if strings.HasPrefix(t.URL, "file:") {
		return "Open file"
	}
	return "Open in browser"
}

// menuTitleWidth is the widest a menu's title is drawn before it wraps,
// unless an item of the menu is wider.
const menuTitleWidth = 32

// menuTitle is the title of a menu wrapped at spaces to w cells, with any
// word wider than that cut.
func menuTitle(title string, w int) []string {
	return strings.Split(lipgloss.Wrap(title, w, ""), "\n")
}
