package local

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// The order tq writes the keys of a ticket in. Custom keys follow in
// order of name, then the description, then the comments.
var keyOrder = []string{keyKey, keyTitle, keyStatus, keyPriority, keyTags, keyCreated, keyUpdated}

// The order tq writes the keys of a comment in. Any other key follows in
// order of name, then the text.
var commentOrder = []string{keyAt, keyBy}

// render writes one ticket as tq writes it: an entry of the list file,
// from its [[ticket]] line to the last line of its last comment, or the
// front matter of a ticket file. eol is the newline of the file.
//
// The encoder of the TOML library is not used: it writes every string on
// one line, and a description is read and edited by hand.
func render(raw map[string]any, list bool, eol string) (string, error) {
	var b strings.Builder
	head := "[[" + keyComment + "]]"
	if list {
		b.WriteString("[[" + listTable + "]]" + eol)
		head = "[[" + listTable + "." + keyComment + "]]"
	}
	comments, _ := tableList(raw[keyComment])
	if err := renderKeys(&b, raw, keyOrder, len(comments) > 0, eol); err != nil {
		return "", err
	}
	for _, c := range comments {
		b.WriteString(eol + head + eol)
		if err := renderKeys(&b, c, commentOrder, false, eol); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

// renderKeys writes the keys of a table: those of first, the rest in order
// of name, and the body last. The comments are left out when the caller
// writes them as tables.
func renderKeys(b *strings.Builder, table map[string]any, first []string, tables bool, eol string) error {
	names := slices.Clone(first)
	for _, name := range sortedKeys(table) {
		if !slices.Contains(first, name) && name != keyBody && !(name == keyComment && tables) {
			names = append(names, name)
		}
	}
	for _, name := range append(names, keyBody) {
		v, ok := table[name]
		if !ok {
			continue
		}
		var text string
		if s, isText := v.(string); isText && (name == keyBody || strings.Contains(s, "\n")) {
			text = multiline(s, eol)
		} else {
			var err error
			if text, err = inline(v); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		b.WriteString(keyText(name) + " = " + text + eol)
	}
	return nil
}

// multiline writes a string over several lines, as a TOML multi-line basic
// string. Text that ends with a newline has the closing quotes on a line
// of their own.
func multiline(s, eol string) string {
	s = unix(s)
	var b strings.Builder
	b.WriteString(`"""` + eol)
	quotes := 0
	for i, r := range s {
		if r != '"' {
			quotes = 0
		}
		switch {
		case r == '\n':
			b.WriteString(eol)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '"':
			// Three quotes in a row would close the string, and so would
			// one that stands before the closing three.
			quotes++
			if quotes == 3 || i == len(s)-1 {
				b.WriteString(`\"`)
				quotes = 0
			} else {
				b.WriteByte('"')
			}
		case r == '\r':
			b.WriteString(`\r`)
		case control(r) && r != '\t':
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString(`"""`)
	return b.String()
}

// unix gives text plain newlines: it drops every carriage return that
// stands before a newline. It goes on until none is left, so that text
// written out with either newline and read back gives the same text here.
func unix(s string) string {
	for strings.Contains(s, "\r\n") {
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	return s
}

// newline is the newline a file uses: that of its first line.
func newline(text string) string {
	if i := strings.IndexByte(text, '\n'); i > 0 && text[i-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

// same reports whether two decoded TOML values are the same value. Text
// is compared with plain newlines, since the newlines inside a string
// follow the file. A list of tables is the same list whether its tables
// were written under headers or inline.
func same(a, b any) bool {
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		return ok && unix(x) == unix(y)
	case time.Time:
		y, ok := b.(time.Time)
		if !ok {
			return false
		}
		_, xo := x.Zone()
		_, yo := y.Zone()
		return x.Equal(y) && xo == yo && zoneKind(x) == zoneKind(y)
	case float64:
		y, ok := b.(float64)
		return ok && (x == y || (math.IsNaN(x) && math.IsNaN(y)))
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !same(v, w) {
				return false
			}
		}
		return true
	case []any, []map[string]any:
		xs, _ := items(a)
		ys, ok := items(b)
		if !ok || len(xs) != len(ys) {
			return false
		}
		for i := range xs {
			if !same(xs[i], ys[i]) {
				return false
			}
		}
		return true
	case bool, int64:
		return a == b
	}
	return false
}

// zoneKind tells a date, a time of day, and a date and time written with
// no offset from each other and from a time with an offset.
func zoneKind(t time.Time) string {
	switch name := t.Location().String(); name {
	case zoneDatetime, zoneDate, zoneTime:
		return name
	}
	return ""
}

// items returns a decoded list as a list of values.
func items(v any) ([]any, bool) {
	switch list := v.(type) {
	case []any:
		return list, true
	case []map[string]any:
		out := make([]any, len(list))
		for i, m := range list {
			out[i] = m
		}
		return out, true
	}
	return nil, false
}

// clone copies a decoded TOML value, so that a change to the copy leaves
// the value alone.
func clone(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneTable(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = clone(item)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(x))
		for i, m := range x {
			out[i] = cloneTable(m)
		}
		return out
	}
	return v
}

func cloneTable(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = clone(v)
	}
	return out
}
