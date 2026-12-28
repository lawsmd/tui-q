package local

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/lawsmd/tui-q/ext"
	"github.com/lawsmd/tui-q/ticket"
)

// Actions returns the buttons a project names in its settings, as actions
// on its tickets.
func (s Settings) Actions() []ext.Action {
	var out []ext.Action
	for _, b := range s.Buttons {
		out = append(out, b.action())
	}
	return out
}

// action is the button as an action. It is offered for a ticket with
// another status than the one it sets. A ticket tq cannot read has no
// status and gets no button: tq does not write to it.
//
// The note it leaves says so when the ticket has no comment by the person
// at the keyboard, since a status alone may tell the reader too little.
func (b Button) action() ext.Action {
	return ext.Action{
		Name: b.Name,
		// Details is the last section of the sidebar: a local ticket has
		// no links, whose section would come after it.
		Section: ext.DetailsSection,
		Applies: func(t ticket.Ticket, _ ticket.User) bool {
			return t.Status != "" && !strings.EqualFold(t.Status, b.Status)
		},
		Run: func(ctx context.Context, r ext.Run) (string, error) {
			r.Progress("setting the status")
			if err := r.Provider.Transition(ctx, r.Ticket.ID, ticket.Transition{To: b.Status}, nil); err != nil {
				return "", err
			}
			note := fmt.Sprintf("Set %s to %s", r.Ticket.Key, b.Status)
			// A ticket taken from a queue comes without its comments.
			t, err := r.Provider.Get(ctx, r.Ticket.ID)
			if err == nil && !slices.ContainsFunc(t.Comments, func(c ticket.Comment) bool { return c.Author == author }) {
				note += ". It has no comment of yours"
			}
			return note, nil
		},
	}
}
