package ui

import (
	"github.com/lawsmd/tui-q/ext"
	"github.com/lawsmd/tui-q/internal/attach"
	"github.com/lawsmd/tui-q/internal/drafts"
	"github.com/lawsmd/tui-q/internal/people"
	"github.com/lawsmd/tui-q/internal/prefs"
	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/ticket"
)

// source is one platform the interface shows tickets from: a profile, the
// provider that reads and changes its tickets, and what is kept for it.
// An interface has one source for each platform it was started with. A
// queue and an open ticket each belong to one, and a ticket is known by
// its source and its ID together, since two platforms may use the same ID.
//
// Whatever acts on a ticket is handed the source the ticket came from. A
// read that runs in a command keeps the source it was started with, and
// the message it returns carries that source: by the time it comes back
// the user may be looking at a ticket of another.
type source struct {
	// name tells the queues of this source from another's of the same
	// name. It may be empty in an interface with one source.
	name string
	prof *profile.Profile
	prov provider.Provider
	// prefs are the settings changed from inside the interface.
	prefs *prefs.Store
	// drafts holds the comments started and not sent.
	drafts *drafts.Store
	// people holds the people mentioned in comments sent before.
	people *people.Store
	// files keeps the attachments read from tickets.
	files *attach.Store
	// actions, sections and fields are the instance's own actions on a
	// ticket, sections of the ticket sidebar, and fields of the sidebar.
	actions  []ext.Action
	sections []ext.Section
	fields   []ext.Fields
	// me is the user the credentials belong to, once it is known.
	me ticket.User
	// labels are the platform's names for the profile's fields.
	labels map[string]string
	// kinds holds, per ticket, the kind of comment picked for it where
	// that is not the first the provider lists.
	kinds map[string]string
	// ref names a ticket of the source to another program.
	ref func(ticket.Ticket) string
	// stamp is what the provider last said of the state of its tickets
	// (provider.Watcher), and stamped whether it has said anything yet.
	// stamping says it is being asked now. unread says the tickets are
	// known to have changed since they were read, and are to be read again
	// at the next chance.
	stamp    string
	stamped  bool
	stamping bool
	unread   bool
}

// label is the heading for a field: the profile's label when it gives
// one, then the platform's name for the field, then the field name.
func (src *source) label(name string) string {
	if f, ok := src.prof.Fields[name]; ok && f.Label != "" {
		return f.Label
	}
	if l := src.labels[name]; l != "" {
		return l
	}
	return src.prof.Label(name)
}

// is reports whether a tab shows the ticket of a source with this ID.
func (tab *ticketTab) is(src *source, id string) bool {
	return tab.src == src && tab.t.ID == id
}

// shownSource returns the source of what is on screen: the open ticket's,
// or the queue's.
func (m *Model) shownSource() *source {
	if m.activeTab >= 0 && m.activeTab < len(m.tabs) {
		return m.tabs[m.activeTab].src
	}
	if m.only != "" {
		return m.onlySrc
	}
	return m.queues[m.activeQueue].src
}
