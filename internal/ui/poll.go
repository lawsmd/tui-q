package ui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/lawsmd/tui-q/internal/ops"
	"github.com/lawsmd/tui-q/provider"
)

// The tickets of some platforms are changed by other programs while the
// interface shows them: an agent that edits the files a provider keeps its
// tickets in, for one. Such a provider can say cheaply whether anything has
// changed (provider.Watcher). The interface asks it on a timer, and reads
// the queues and the open tickets of its source again when it has.
//
// All of it is quiet (ops.Quiet). The status bar names none of it, a queue
// being read again stays as it is drawn and takes input, and the timer
// coming round with nothing changed draws no frame.

// pollMsg says it is time to ask the sources whether their tickets have
// changed.
type pollMsg struct{}

// stampMsg carries what a source's provider says of the state of its
// tickets, or why it could not say.
type stampMsg struct {
	src   *source
	stamp string
	err   error
}

// pollTick is the wait before the sources are next asked, or nil in an
// interface that never asks.
func (m *Model) pollTick() tea.Cmd {
	if m.poll <= 0 {
		return nil
	}
	watched := false
	for _, src := range m.sources {
		if _, ok := src.prov.(provider.Watcher); ok {
			watched = true
		}
	}
	if !watched {
		return nil
	}
	return tea.Tick(m.poll, func(time.Time) tea.Msg { return pollMsg{} })
}

// held reports whether the user has a button down or is carrying
// something. Tickets that changed under the pointer then would have the
// button come up on another ticket than it went down on.
func (m *Model) held() bool {
	return m.mouse.Pressed() || m.drag != nil || m.tabDrag != nil || m.resize != nil || m.sel != nil
}

// polled handles the messages of the check for outside changes, and
// reports false for any other message. None of them changes what is
// drawn: a read they start does, when its answer comes.
func (m *Model) polled(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case pollMsg:
		return tea.Batch(m.pollTick(), m.askStamps()), true
	case ops.DoneMsg:
		st, ok := msg.Msg.(stampMsg)
		if !ok {
			return nil, false
		}
		m.ops.Finish(msg)
		return m.stamped(st), true
	}
	return nil, false
}

// askStamps asks every source that can tell for the state of its tickets.
// It asks nothing while the user is waiting on a request, has a menu, a
// form or the tag box open, or holds a button down: the answer could only
// be acted on once that is over, and the next time round is soon enough.
func (m *Model) askStamps() tea.Cmd {
	if m.ops.Locked() || m.held() || m.menu != nil || m.form != nil || m.picker != nil {
		return nil
	}
	var cmds []tea.Cmd
	for _, src := range m.sources {
		w, ok := src.prov.(provider.Watcher)
		if !ok || src.stamping {
			continue
		}
		src.stamping = true
		cmds = append(cmds, m.ops.Start("Checking for changes", ops.Quiet, func(ctx context.Context) (tea.Msg, error) {
			stamp, err := w.Stamp(ctx)
			// A check that fails is tried again the next time round, and
			// is no failure to tell the user of.
			return stampMsg{src: src, stamp: stamp, err: err}, nil
		}))
	}
	return tea.Batch(cmds...)
}

// stamped takes the answer of a source. The first answer is followed by a
// read, as a changed one is: the queues were read before it was asked for,
// and a change made in between would otherwise be missed.
func (m *Model) stamped(msg stampMsg) tea.Cmd {
	src := msg.src
	src.stamping = false
	if msg.err != nil {
		return nil
	}
	changed := !src.stamped || msg.stamp != src.stamp || src.unread
	src.stamp, src.stamped = msg.stamp, true
	if !changed {
		return nil
	}
	src.unread = false
	return m.readAgain(src)
}

// readAgain quietly reads the queues of a source and its open tickets.
func (m *Model) readAgain(src *source) tea.Cmd {
	var cmds []tea.Cmd
	if m.only == "" {
		for i, q := range m.queues {
			if q.src == src {
				cmds = append(cmds, m.readQueue(i, true))
			}
		}
	}
	asked := map[string]bool{}
	for _, tab := range m.tabs {
		id := tab.t.ID
		if tab.src != src || id == "" || tab.loading || asked[id] {
			continue
		}
		asked[id] = true
		cmds = append(cmds, m.ops.Start("Reading "+tab.t.Key+" again", ops.Quiet, func(ctx context.Context) (tea.Msg, error) {
			t, trs, err := m.read(src, ctx, id)
			if err != nil {
				return nil, err
			}
			return ticketLoadedMsg{src: src, t: t, trs: trs, quiet: true}, nil
		}))
	}
	return tea.Batch(cmds...)
}
