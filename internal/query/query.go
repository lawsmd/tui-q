// Package query is the small query language of the providers that hold
// their tickets themselves: terms joined by "and", each a field name, "="
// or "!=", and a value.
package query

import (
	"fmt"
	"strings"

	"github.com/lawsmd/tui-q/ticket"
)

// Term is one test of a field.
type Term struct {
	Name, Value string
	// Not turns the test round: the term holds when the field does not
	// match the value.
	Not bool
}

// Parse reads a query. An empty query has no terms and matches every
// ticket.
func Parse(text string) ([]Term, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	var terms []Term
	for _, part := range strings.Split(text, " and ") {
		name, value, ok := strings.Cut(part, "=")
		if !ok {
			return nil, fmt.Errorf("query: %q is not name=value", strings.TrimSpace(part))
		}
		t := Term{Value: strings.TrimSpace(value)}
		if rest, not := strings.CutSuffix(name, "!"); not {
			name, t.Not = rest, true
		}
		t.Name = strings.TrimSpace(name)
		if t.Name == "" {
			return nil, fmt.Errorf("query: %q names no field", strings.TrimSpace(part))
		}
		terms = append(terms, t)
	}
	return terms, nil
}

// Match reports whether a ticket passes every term. Values are compared
// without regard to case. A value of "*" matches a field that holds
// anything, and an empty value a field that holds nothing. A field that
// holds a list matches a value that is one of its items.
func Match(t ticket.Ticket, terms []Term) bool {
	for _, tm := range terms {
		if holds(t.Field(tm.Name), tm.Value) == tm.Not {
			return false
		}
	}
	return true
}

func holds(v ticket.Value, want string) bool {
	got := v.String()
	switch {
	case want == "*":
		return got != ""
	case strings.EqualFold(got, want):
		return true
	}
	for _, item := range v.Items {
		if strings.EqualFold(item, want) {
			return true
		}
	}
	return false
}
