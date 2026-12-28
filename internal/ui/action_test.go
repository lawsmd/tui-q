package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/lawsmd/tui-q/ext"
	"github.com/lawsmd/tui-q/ticket"
)

// testActions is one action that asks a question and moves the ticket, and
// one that is offered only for tickets in progress and always fails.
func testActions(ran *[]ext.Run) []ext.Action {
	return []ext.Action{
		{
			Name: "hand over",
			Fields: func(ticket.Ticket) []ticket.FieldSpec {
				return []ticket.FieldSpec{{Name: "team", Label: "Team", Kind: ticket.KindSelect, Required: true,
					Options: []ticket.Option{{ID: "1", Name: "Billing"}, {ID: "2", Name: "Platform"}}}}
			},
			Run: func(ctx context.Context, r ext.Run) (string, error) {
				*ran = append(*ran, r)
				r.Progress("moving the ticket")
				trs, err := r.Provider.Transitions(ctx, r.Ticket.ID)
				if err != nil {
					return "", err
				}
				for _, tr := range trs {
					if tr.To == "In progress" {
						return "Handed " + r.Ticket.Key + " to " + r.Values["team"].Text, r.Provider.Transition(ctx, r.Ticket.ID, tr, nil)
					}
				}
				return "", errors.New("no move to In progress")
			},
		},
		{
			Name:    "break",
			Applies: func(t ticket.Ticket, _ ticket.User) bool { return t.Status == "In progress" },
			Run: func(context.Context, ext.Run) (string, error) {
				return "", errors.New("it broke")
			},
		},
	}
}

func TestActionAsksThenRunsFromTheTicketView(t *testing.T) {
	m := newModel(t, 110, 30)
	var ran []ext.Run
	m.sources[0].actions = testActions(&ran)
	key := m.queues[0].tickets[0].Key
	clickLayer(t, m, layerID(idRow, 0))

	out := screen(m)
	if !strings.Contains(out, "hand over") || strings.Contains(out, "break") {
		t.Fatalf("buttons for an open ticket:\n%s", out)
	}
	clickLayer(t, m, layerID(idAction, 0))
	if m.form == nil || len(ran) != 0 {
		t.Fatalf("form=%v runs=%d, want a form and no run yet", m.form != nil, len(ran))
	}
	checkFrames(t, m, "action form")

	// The second option, then save.
	send(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(ran) != 1 || ran[0].Ticket.Key != key || ran[0].Values["team"].Text != "Platform" {
		t.Fatalf("runs = %+v", ran)
	}
	if got := stored(t, m, key).Status; got != "In progress" {
		t.Fatalf("status = %q", got)
	}
	if m.notice != "Handed "+key+" to Platform" {
		t.Fatalf("notice = %q", m.notice)
	}
	// The ticket was read back, so the second action is now offered, and
	// the Open queue no longer holds the ticket.
	if !strings.Contains(screen(m), "break") {
		t.Fatalf("no button for the second action:\n%s", screen(m))
	}
	for _, tk := range m.queues[0].tickets {
		if tk.Key == key {
			t.Fatal("the queues did not reload")
		}
	}

	clickLayer(t, m, layerID(idAction, 1))
	failed, ok := m.ops.Failed()
	if !ok || !strings.Contains(failed.Err.Error(), "break: "+key+": it broke") {
		t.Fatalf("failure = %v (%v)", failed.Err, ok)
	}
	if m.ops.Locked() {
		t.Fatal("input stayed locked after the action failed")
	}
}

func TestActionCancelledInTheFormDoesNotRun(t *testing.T) {
	m := newModel(t, 110, 30)
	var ran []ext.Run
	m.sources[0].actions = testActions(&ran)

	clickLayer(t, m, layerID(idMore, 0))
	for _, it := range m.menu.items {
		if it.label == "break" {
			t.Fatal("the menu offers an action that does not apply")
		}
	}
	clickItem(t, m, "hand over")
	if m.form == nil {
		t.Fatal("no form")
	}
	send(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.form != nil || len(ran) != 0 || m.ops.Busy() {
		t.Fatalf("after esc: form=%v runs=%d busy=%v", m.form != nil, len(ran), m.ops.Busy())
	}
}

func TestStatusBarShowsTheStepOfARunningAction(t *testing.T) {
	m := newModel(t, 110, 30)
	step := make(chan struct{})
	finish := make(chan struct{})
	m.sources[0].actions = []ext.Action{{Name: "copy", Run: func(_ context.Context, r ext.Run) (string, error) {
		r.Progress("file 2 of 3")
		close(step)
		<-finish
		return "", nil
	}}}
	cmd := m.runAction(m.sources[0], m.sources[0].actions[0], m.queues[0].tickets[0])
	done := make(chan struct{})
	go func() {
		defer close(done)
		drain(t, m, cmd)
	}()
	<-step
	if out := screen(m); !strings.Contains(out, "copy: DEMO-101: file 2 of 3") {
		t.Errorf("status bar while the action runs:\n%s", out)
	}
	close(finish)
	<-done
	if m.ops.Busy() {
		t.Error("still busy after the action ended")
	}
}

// An action placed under a sidebar section has its button there and not in
// the row over the title. One placed under a section the ticket does not
// show stays in the row.
func TestActionButtonSitsUnderItsSidebarSection(t *testing.T) {
	for _, w := range []int{110, 60} {
		m := newModel(t, w, 40)
		var ran []string
		run := func(name string) func(context.Context, ext.Run) (string, error) {
			return func(context.Context, ext.Run) (string, error) { ran = append(ran, name); return "", nil }
		}
		m.sources[0].actions = []ext.Action{
			{Name: "close and hand back", Section: ext.DetailsSection, Run: run("details")},
			{Name: "elsewhere", Section: "no such section", Run: run("row")},
		}
		clickLayer(t, m, layerID(idRow, 0))
		m.View()
		tab := m.tabs[0]
		button := m.comp.GetLayer(layerID(idAction, 0))
		if button == nil {
			t.Fatalf("width %d: no button for the sidebar action\n%s", w, screen(m))
		}
		// A narrow pane has no room left in the row for it.
		if row := m.comp.GetLayer(layerID(idAction, 1)); w >= sideBySideWidth && (row == nil || row.GetY() >= button.GetY()) {
			t.Fatalf("width %d: the other action is not in the row over the title", w)
		}
		if w >= sideBySideWidth && button.GetX() != tab.sideX {
			t.Errorf("width %d: button at column %d, sidebar at %d", w, button.GetX(), tab.sideX)
		}
		out := screen(m)
		if details := strings.Index(out, "Details"); details < 0 || details > strings.Index(out, "close") {
			t.Errorf("width %d: button not under Details\n%s", w, out)
		}
		checkFrames(t, m, "ticket with a sidebar button")
		clickLayer(t, m, layerID(idAction, 0))
		if len(ran) != 1 || ran[0] != "details" {
			t.Fatalf("width %d: runs = %q", w, ran)
		}
	}
}

// Two actions whose Applies never both hold make one button that flips:
// each is offered by who the signed-in user is, and running one draws the
// other in the same place.
func TestActionPairFlipsOnTheSignedInUser(t *testing.T) {
	m := newModel(t, 110, 40)
	if m.sources[0].me.ID == "" {
		t.Fatal("the account was not read")
	}
	mine := func(t ticket.Ticket, me ticket.User) bool { return me.Name != "" && t.Assignee == me.Name }
	var runs []ext.Run
	m.sources[0].actions = []ext.Action{
		{
			Name: "take it", Section: ext.DetailsSection,
			Applies: func(t ticket.Ticket, me ticket.User) bool { return !mine(t, me) },
			Run: func(ctx context.Context, r ext.Run) (string, error) {
				runs = append(runs, r)
				return "", r.Provider.Assign(ctx, r.Ticket.ID, r.Me.ID)
			},
		},
		{
			Name: "give it back", Section: ext.DetailsSection,
			Applies: mine,
			Run: func(ctx context.Context, r ext.Run) (string, error) {
				runs = append(runs, r)
				return "", r.Provider.Assign(ctx, r.Ticket.ID, "")
			},
		},
	}
	key := m.queues[0].tickets[0].Key
	if err := m.sources[0].prov.Assign(context.Background(), m.queues[0].tickets[0].ID, ""); err != nil {
		t.Fatal(err)
	}
	clickLayer(t, m, layerID(idRow, 0))

	m.View()
	take := m.comp.GetLayer(layerID(idAction, 0))
	if take == nil || m.comp.GetLayer(layerID(idAction, 1)) != nil {
		t.Fatalf("an unassigned ticket shows the wrong button\n%s", screen(m))
	}
	x, y := take.GetX(), take.GetY()
	clickLayer(t, m, layerID(idAction, 0))
	if len(runs) != 1 || runs[0].Me != m.sources[0].me {
		t.Fatalf("runs = %+v, want one with the user %+v", runs, m.sources[0].me)
	}
	if got := stored(t, m, key).Assignee; got != m.sources[0].me.Name {
		t.Fatalf("assignee = %q", got)
	}
	m.View()
	back := m.comp.GetLayer(layerID(idAction, 1))
	if back == nil || m.comp.GetLayer(layerID(idAction, 0)) != nil {
		t.Fatalf("an assigned ticket shows the wrong button\n%s", screen(m))
	}
	if back.GetX() != x || back.GetY() != y {
		t.Errorf("the button moved from %d,%d to %d,%d", x, y, back.GetX(), back.GetY())
	}
	clickLayer(t, m, layerID(idAction, 1))
	if got := stored(t, m, key).Assignee; got != "" {
		t.Fatalf("assignee after giving back = %q", got)
	}
}

// The sidebar is as wide as what it holds, within its bounds.
func TestSidebarWidthFollowsItsContent(t *testing.T) {
	m := newModel(t, 120, 40)
	clickLayer(t, m, layerID(idRow, 0))
	tab := m.tabs[0]
	w := tab.sideWidth(m)
	if w < sidebarMinWidth || w >= sidebarMaxWidth {
		t.Fatalf("width %d for the demo ticket", w)
	}
	lines, _ := tab.sidebarLines(m, w)
	for _, l := range lines {
		if lipgloss.Width(l) > w {
			t.Errorf("line %q is wider than %d", ansi.Strip(l), w)
		}
	}
	tab.t.Fields = map[string]ticket.Value{"labels": ticket.Text(strings.Repeat("x", 80))}
	if got := tab.sideWidth(m); got != sidebarMaxWidth {
		t.Errorf("width %d with a long word, want %d", got, sidebarMaxWidth)
	}
	// A long value of short words wraps and does not widen the sidebar.
	long := strings.Repeat("North Region Office ", 10)
	tab.t.Fields = map[string]ticket.Value{"labels": ticket.Text(long)}
	if got := tab.sideWidth(m); got != w {
		t.Errorf("width %d with a long value of short words, want %d", got, w)
	}
	lines, _ = tab.sidebarLines(m, w)
	text := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(text, "North") || !strings.Contains(text, "…") {
		t.Errorf("the long value is not wrapped and cut\n%s", text)
	}
}

func TestWrapCutStopsAtItsRows(t *testing.T) {
	for _, c := range []struct {
		text string
		w    int
		want string
	}{
		{"", 10, ""},
		{"short", 10, "short"},
		{"one two three", 8, "one two|three"},
		{"one two three four five six", 8, "one two|three…"},
		{"abcdefghij abcdefghij", 5, "abcde|fghi…"},
	} {
		if got := strings.Join(wrapCut(c.text, c.w, 2), "|"); got != c.want {
			t.Errorf("wrapCut(%q, %d) = %q, want %q", c.text, c.w, got, c.want)
		}
	}
}

// An action that fills in its form shows the whole draft, wrapped over
// several rows, and Enter runs it with the draft as written. A click on a
// later row puts the cursor there, and up and down move between rows.
func TestActionFormShowsItsDraftWrapped(t *testing.T) {
	m := newModel(t, 110, 40)
	draft := "Closing: the export finished on the second try and the reporter confirmed the file opens. No defect; the first failure was a timeout during the nightly backup window."
	var got string
	m.sources[0].actions = []ext.Action{{
		Name: "done",
		Fields: func(ticket.Ticket) []ticket.FieldSpec {
			return []ticket.FieldSpec{{Name: "resolution", Label: "Resolution", Kind: ticket.KindText, Required: true}}
		},
		Values: func(ticket.Ticket) map[string]ticket.Value {
			return map[string]ticket.Value{"resolution": {Text: draft}}
		},
		Run: func(_ context.Context, r ext.Run) (string, error) {
			got = r.Values["resolution"].Text
			return "", nil
		},
	}}
	drain(t, m, m.runAction(m.sources[0], m.sources[0].actions[0], m.queues[0].tickets[0]))
	m.View()
	f := m.form.lines[0]
	if len(f.rows) < 3 {
		t.Fatalf("the draft is drawn on %d rows: %q", len(f.rows), f.rows)
	}
	out := screen(m)
	for _, w := range strings.Fields(draft) {
		if !strings.Contains(out, w) {
			t.Fatalf("the form does not show %q:\n%s", w, out)
		}
	}
	if f.at.h != len(f.rows) {
		t.Fatalf("the text is placed on %d rows for the mouse, drawn on %d", f.at.h, len(f.rows))
	}

	// The second row starts where the spans say; a click there puts the
	// cursor on its first rune.
	second := f.spans(f.wide)[1][0]
	send(t, m, tea.MouseClickMsg{X: f.at.x, Y: f.at.y + 1, Button: tea.MouseLeft})
	send(t, m, tea.MouseReleaseMsg{X: f.at.x, Y: f.at.y + 1, Button: tea.MouseLeft})
	if f.cur != second {
		t.Fatalf("a click on the second row put the cursor at %d, want %d", f.cur, second)
	}
	send(t, m, tea.KeyPressMsg{Code: tea.KeyUp})
	if f.cur != 0 {
		t.Fatalf("up from the start of the second row put the cursor at %d", f.cur)
	}
	send(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	if f.cur != second {
		t.Fatalf("down from the start put the cursor at %d, want %d", f.cur, second)
	}

	send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if got != draft {
		t.Fatalf("the action ran with %q", got)
	}
}

// Text typed into an empty field of a form shows on every row it wraps
// onto, and the form grows to hold them.
func TestTypedTextWrapsInTheForm(t *testing.T) {
	m := newModel(t, 110, 40)
	m.sources[0].actions = []ext.Action{{
		Name: "park",
		Fields: func(ticket.Ticket) []ticket.FieldSpec {
			return []ticket.FieldSpec{{Name: "note", Label: "Note", Kind: ticket.KindText}}
		},
		Run: func(context.Context, ext.Run) (string, error) { return "", nil },
	}}
	drain(t, m, m.runAction(m.sources[0], m.sources[0].actions[0], m.queues[0].tickets[0]))
	words := strings.Fields("waiting on the customer to send the export they ran last night, then compare the totals with the report and close it out if they agree")
	for i, w := range words {
		if i > 0 {
			w = " " + w
		}
		send(t, m, tea.KeyPressMsg{Code: []rune(w)[0], Text: w})
	}
	m.View()
	f := m.form.lines[0]
	if len(f.rows) < 3 {
		t.Fatalf("the note is drawn on %d rows: %q", len(f.rows), f.rows)
	}
	out := screen(m)
	for _, w := range words {
		if !strings.Contains(out, strings.Trim(w, ",")) {
			t.Fatalf("the form does not show %q:\n%s", w, out)
		}
	}
	if f.at.h != len(f.rows) {
		t.Fatalf("the text is placed on %d rows for the mouse, drawn on %d", f.at.h, len(f.rows))
	}
}

// Text longer than lineRows rows shows the rows around the cursor, and the
// cursor at the end of a full row goes on a row of its own.
func TestLineFieldScrollsByRows(t *testing.T) {
	text := strings.Repeat("word ", 60)
	f := newLineField("Note", &text)
	f.WithWidth(30)
	f.Focus()
	f.View()
	if len(f.rows) != lineRows {
		t.Fatalf("drew %d rows, want %d", len(f.rows), lineRows)
	}
	spans := f.spans(f.wide)
	if f.off != len(spans)-lineRows {
		t.Fatalf("with the cursor at the end the first row in view is %d of %d", f.off, len(spans))
	}
	f.move(0, false)
	f.View()
	if f.off != 0 || !strings.HasPrefix(f.rows[0], linePrompt+"word") {
		t.Fatalf("with the cursor at the start: off %d, first row %q", f.off, f.rows[0])
	}
	full := strings.Repeat("x", f.wide)
	g := newLineField("Note", &full)
	g.WithWidth(30)
	g.Focus()
	g.View()
	if len(g.rows) != 2 || strings.TrimSpace(g.rows[1]) != "" {
		t.Fatalf("a full row and the cursor: %q", g.rows)
	}
}

// One click on a sidebar button runs its action while a comment is being
// written, and after the comment was sent. A comment not sent stays.
func TestSidebarButtonTakesOneClickFromTheCommentBox(t *testing.T) {
	for _, size := range [][2]int{{130, 50}, {110, 24}} {
		for _, sent := range []bool{false, true} {
			m, eds := newCommenting(t, size[0], size[1], Options{})
			ran := 0
			var comments int
			m.sources[0].actions = []ext.Action{{
				Name: "looked at", Section: ext.DetailsSection,
				Run: func(ctx context.Context, r ext.Run) (string, error) {
					ran++
					now, err := r.Provider.Get(ctx, r.Ticket.ID)
					comments = len(now.Comments)
					return "", err
				},
			}}
			b := openBox(t, m, eds)
			before := len(m.tabs[0].t.Comments)
			m.focusComposer(true)
			b.text = "It is too low."
			if sent {
				send(t, m, ctrlS)
				before++
			}
			clickLayer(t, m, layerID(idAction, 0))
			if ran != 1 || comments != before {
				t.Errorf("%v, sent %v: %d runs with %d comments, want 1 with %d\n%s", size, sent, ran, comments, before, screen(m))
			}
			if !sent && eds.box(t).text != "It is too low." {
				t.Errorf("%v: the comment not sent is now %q", size, eds.box(t).text)
			}
			checkFrames(t, m, "sidebar button beside the comment box")
		}
	}
}
