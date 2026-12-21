package local

import (
	"errors"
	"strings"

	"github.com/BurntSushi/toml"
)

// span is the bytes of one ticket in the text of the list file.
type span struct {
	// start is where the line of [[ticket]] begins. end is past the last
	// line of the ticket that is neither blank nor a comment, so that the
	// comments and blank lines between two tickets belong to neither.
	start, end int
}

// errForm is why tq will not write to a list file it can read.
var errForm = errors.New("tq changes a list only when every ticket is a [[" + listTable + "]] table " +
	"with its own keys and its [[" + listTable + "." + keyComment + "]] tables under it, and no other table between them: " +
	"this file holds its tickets in another form")

// spans finds the ticket tables in the text of a list file, in order. It
// returns errForm for text whose tickets it cannot tell apart: a ticket
// table with a header it cannot read, or a table of a ticket that does not
// follow the ticket.
func spans(text string) ([]span, error) {
	var out []span
	// open is set while the lines read belong to the last ticket.
	open := false
	for _, ln := range scanLines(text) {
		switch {
		case ln.inside:
		case ln.kind == lineBlank, ln.kind == lineComment:
			continue
		case ln.kind == lineHeader:
			path, array, ok := header(text[ln.start:ln.end])
			switch {
			case !ok:
				return nil, errForm
			case path[0] != listTable:
				open = false
			case len(path) == 1 && array:
				start := ln.start
				if start == 0 && strings.HasPrefix(text, bom) {
					// The mark stays where it is when the ticket is
					// written again.
					start = len(bom)
				}
				out = append(out, span{start: start})
				open = true
			case len(path) == 1 || !open:
				return nil, errForm
			}
		}
		if open {
			out[len(out)-1].end = ln.end
		}
	}
	return out, nil
}

// blocks returns the span of each ticket of a list file that decodes into
// n tickets. It returns errForm when the spans are not those tickets, as
// for tickets written as an inline array.
func blocks(text string, n int) ([]span, error) {
	out, err := spans(text)
	if err != nil {
		return nil, err
	}
	if len(out) != n {
		return nil, errForm
	}
	return out, nil
}

// alone reports whether the text of a span, decoded with nothing around
// it, is the one ticket want.
func alone(text string, want map[string]any) bool {
	var root map[string]any
	if _, err := toml.Decode(text, &root); err != nil || len(root) != 1 {
		return false
	}
	list, ok := tableList(root[listTable])
	return ok && len(list) == 1 && same(list[0], want)
}
