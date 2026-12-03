package local

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lawsmd/tui-q/ticket"
)

// The keys of a ticket on disk that tq knows. Any other key is a custom
// field.
const (
	keyKey      = "key"
	keyTitle    = "title"
	keyStatus   = "status"
	keyPriority = "priority"
	keyTags     = "tags"
	keyCreated  = "created"
	keyUpdated  = "updated"
	keyBody     = "body"
	keyComment  = "comment"
)

// The keys of a comment.
const (
	keyAt = "at"
	keyBy = "by"
)

// The fields tq works out for a ticket, which no file holds.
const (
	// FieldTags is the field that holds the tags of a ticket.
	FieldTags = "tags"
	// FieldState is "open", or "done" for a ticket whose status the
	// settings count as finished.
	FieldState = "state"
	// FieldProject is the name of the project a ticket belongs to. Only a
	// provider made with All sets it.
	FieldProject = "project"
)

// The values of FieldState.
const (
	StateOpen = "open"
	StateDone = "done"
)

// defaultPriority is the priority of a ticket that names none.
const defaultPriority = 3

// author is who wrote a comment that names nobody.
const author = "me"

// keyPattern is a ticket key: a prefix and a number.
var keyPattern = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_]*)-([0-9]+)$`)

// splitKey returns the prefix and the number of a ticket key.
func splitKey(key string) (prefix string, number int, ok bool) {
	m := keyPattern.FindStringSubmatch(key)
	if m == nil {
		return "", 0, false
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return "", 0, false
	}
	return strings.ToUpper(m[1]), n, true
}

// source is one file as it was read.
type source struct {
	path string
	data []byte
	// size and mod are what the file system said before the file was
	// read, so that a later change to the file can be told.
	size int64
	mod  time.Time
	// list is set for the list file, and tickets are its entries.
	list    bool
	tickets []map[string]any
	// fault is why the file could not be read as a whole.
	fault string
}

// record is one ticket as a file holds it.
type record struct {
	// key is the key in upper case. A ticket tq cannot read has the name
	// of its file here, or the name of the list file and its place in it.
	key string
	// claims is the key the entry or file gives, in upper case, even when
	// the ticket cannot be read. A new ticket never takes it.
	claims string
	// fault says what is wrong with a ticket tq cannot read. Such a ticket
	// is shown and never written.
	fault string

	src *source
	// index is the place of a list entry among the entries of its file.
	index int
	// raw is the decoded table: a list entry, or the front matter of a
	// ticket file.
	raw map[string]any

	title, status    string
	priority         int
	tags             []string
	created, updated time.Time
	body             string
	comments         []ticket.Comment
}

// number is the number in the key, or zero.
func (r *record) number() int {
	_, n, _ := splitKey(r.key)
	return n
}

// read fills in the record from its decoded table and returns what is
// wrong with the table, or nothing. Times the table leaves out are the
// time the file was last changed.
func (r *record) read() string {
	raw := r.raw
	r.priority = defaultPriority
	r.created, r.updated = r.src.mod, r.src.mod
	if _, ok := raw[keyBody]; ok && !r.src.list {
		return "body is in the front matter: the description of a ticket file goes after the closing +++"
	}
	for _, name := range []string{keyTitle, keyStatus, keyBody} {
		v, ok := raw[name]
		if !ok {
			continue
		}
		s, isText := v.(string)
		if !isText {
			return name + " is not a string"
		}
		switch name {
		case keyTitle:
			r.title = strings.TrimSpace(s)
		case keyStatus:
			r.status = strings.TrimSpace(s)
		case keyBody:
			r.body = bodyText(s)
		}
	}
	if v, ok := raw[keyPriority]; ok {
		n, ok := priorityOf(v)
		if !ok {
			return fmt.Sprintf("priority %s is not a number from 1 to 5", show(v))
		}
		r.priority = n
	}
	if v, ok := raw[keyTags]; ok {
		tags, ok := stringList(v)
		if !ok {
			return "tags is not a list of strings"
		}
		r.tags = tags
	}
	for _, name := range []string{keyCreated, keyUpdated} {
		v, ok := raw[name]
		if !ok {
			continue
		}
		at, ok := timeOf(v)
		if !ok {
			return name + " is not a date or a date and time"
		}
		if name == keyCreated {
			r.created = at
		} else {
			r.updated = at
		}
	}
	if v, ok := raw[keyComment]; ok {
		list, ok := tableList(v)
		if !ok {
			return "comment is not a list of tables: write each comment as a " + commentHeader(r.src.list) + " table"
		}
		for i, c := range list {
			out := ticket.Comment{Author: author}
			if v, ok := c[keyAt]; ok {
				if out.Created, ok = timeOf(v); !ok {
					return fmt.Sprintf("comment %d: at is not a date and time", i+1)
				}
			}
			if v, ok := c[keyBy]; ok {
				s, ok := v.(string)
				if !ok {
					return fmt.Sprintf("comment %d: by is not a string", i+1)
				}
				if s = strings.TrimSpace(s); s != "" {
					out.Author = s
				}
			}
			if v, ok := c[keyBody]; ok {
				s, ok := v.(string)
				if !ok {
					return fmt.Sprintf("comment %d: body is not a string", i+1)
				}
				out.Body = bodyText(s)
			}
			r.comments = append(r.comments, out)
		}
	}
	return ""
}

// commentHeader is the table header a comment is written under.
func commentHeader(list bool) string {
	if list {
		return "[[ticket.comment]]"
	}
	return "[[comment]]"
}

// known reports whether a key of a ticket's table is one tq reads itself.
func known(name string) bool {
	switch name {
	case keyKey, keyTitle, keyStatus, keyPriority, keyTags, keyCreated, keyUpdated, keyBody, keyComment:
		return true
	}
	return false
}

// reserved reports whether a custom field of this name would be hidden by
// a field tq works out.
func reserved(name string) bool {
	return name == FieldState || name == FieldProject
}

// custom returns the custom fields of the ticket: the name of each, in
// order, and its value. A string is text and a list of strings is a list.
// Anything else is shown as it would be written in the file, and such a
// field is listed in fixed, since tq does not change it.
func (r *record) custom() (names []string, values map[string]ticket.Value, fixed map[string]bool) {
	values, fixed = map[string]ticket.Value{}, map[string]bool{}
	for _, name := range sortedKeys(r.raw) {
		if known(name) || reserved(name) {
			continue
		}
		names = append(names, name)
		switch v := r.raw[name].(type) {
		case string:
			values[name] = ticket.Text(v)
		default:
			if items, ok := stringList(v); ok {
				values[name] = ticket.Value{Items: items}
				continue
			}
			values[name] = ticket.Text(show(v))
			fixed[name] = true
		}
	}
	return names, values, fixed
}

// priorityOf reads a priority: a whole number from 1 to 5, or a string
// that holds one.
func priorityOf(v any) (int, bool) {
	var n int64
	switch x := v.(type) {
	case int64:
		n = x
	case string:
		var err error
		if n, err = strconv.ParseInt(strings.TrimSpace(x), 10, 64); err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	return int(n), n >= 1 && n <= 5
}

// stringList reads a list whose items are all strings.
func stringList(v any) ([]string, bool) {
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// tableList reads a list of tables, which the decoder gives one type when
// each was written under a header of its own and another when they were
// written inline.
func tableList(v any) ([]map[string]any, bool) {
	switch list := v.(type) {
	case []map[string]any:
		return list, true
	case []any:
		out := make([]map[string]any, 0, len(list))
		for _, item := range list {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, false
			}
			out = append(out, m)
		}
		return out, true
	}
	return nil, false
}

// The names of the zones the decoder gives a date or time written with no
// offset. They are how the three kinds are told apart.
const (
	zoneDatetime = "datetime-local"
	zoneDate     = "date-local"
	zoneTime     = "time-local"
)

// timeOf reads a time: a TOML date and time, a TOML date, or a string
// holding either in the form of RFC 3339. One with no offset is taken to
// be in the zone of this machine.
func timeOf(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		switch x.Location().String() {
		case zoneTime:
			return time.Time{}, false
		case zoneDatetime, zoneDate:
			return time.Date(x.Year(), x.Month(), x.Day(), x.Hour(), x.Minute(), x.Second(), x.Nanosecond(), time.Local), true
		}
		return x, true
	case string:
		s := strings.TrimSpace(x)
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t, true
		}
		for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

// bodyText is a description or a comment as the interface shows it: with
// plain newlines, and with no blank lines before it or space after it.
func bodyText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimRight(strings.TrimLeft(s, "\n"), " \t\n")
}

// sortedKeys returns the keys of a table in order.
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
