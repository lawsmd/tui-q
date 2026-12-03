package query

import (
	"testing"

	"github.com/lawsmd/tui-q/ticket"
)

func TestMatch(t *testing.T) {
	tk := ticket.Ticket{
		Key: "DEMO-101", Status: "Open", Priority: "2",
		Fields: map[string]ticket.Value{"labels": ticket.List("backend", "urgent")},
	}
	for _, c := range []struct {
		query string
		want  bool
	}{
		{"", true},
		{"status=open", true},
		{"status=Done", false},
		{"status!=Done", true},
		{"status!=open", false},
		{"status=Open and priority=2", true},
		{"status=Open and priority=3", false},
		{"assignee=", true},
		{"assignee=*", false},
		{"assignee!=*", true},
		{"status=*", true},
		{"labels=urgent", true},
		{"labels=frontend", false},
		{"labels!=frontend", true},
		{"labels!=urgent", false},
		{"labels=*", true},
	} {
		terms, err := Parse(c.query)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.query, err)
		}
		if got := Match(tk, terms); got != c.want {
			t.Errorf("Match(%q) = %v, want %v", c.query, got, c.want)
		}
	}
}

func TestParseRefusesATermWithNoTest(t *testing.T) {
	for _, q := range []string{"status", "status=Open and done", "=Open", "!=Open"} {
		if _, err := Parse(q); err == nil {
			t.Errorf("Parse(%q) gave no error", q)
		}
	}
}
