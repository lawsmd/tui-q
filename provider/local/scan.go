package local

import "strings"

// Kinds of line in TOML text.
const (
	// lineBlank holds nothing but spaces.
	lineBlank = iota
	// lineComment holds a comment and nothing else.
	lineComment
	// lineHeader names a table: "[name]" or "[[name]]".
	lineHeader
	// lineValue is any other line: a key and its value, or the rest of a
	// value that began on an earlier line.
	lineValue
)

// line is one line of TOML text.
type line struct {
	// start is where the line begins, and end is past its newline.
	start, end int
	kind       int
	// inside is set for a line that begins inside a string, an array or an
	// inline table that an earlier line opened.
	inside bool
}

// The strings of TOML. A line that begins in one is part of a value,
// whatever it looks like.
const (
	strNone = iota
	strBasic
	strLiteral
	strMultiBasic
	strMultiLiteral
)

// bom is the byte order mark a file may begin with.
const bom = "\xef\xbb\xbf"

// scanLines divides TOML text into lines and says what each one is. It
// follows the four kinds of string and the brackets of arrays and inline
// tables, so that text which looks like a table header inside a string or
// an array is not taken for one. It is right for text that is valid TOML
// and makes no promise for any other.
func scanLines(text string) []line {
	var out []line
	str, depth := strNone, 0
	i := 0
	if strings.HasPrefix(text, bom) {
		i = len(bom)
	}
	for start := 0; start < len(text); {
		ln := line{start: start, kind: lineValue, inside: str != strNone || depth > 0}
		if !ln.inside {
			k := i
			for k < len(text) && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			switch {
			case k == len(text) || text[k] == '\n' || strings.HasPrefix(text[k:], "\r\n"):
				ln.kind = lineBlank
			case text[k] == '#':
				ln.kind = lineComment
			case text[k] == '[':
				ln.kind = lineHeader
			}
		}
		for i < len(text) && text[i] != '\n' {
			c := text[i]
			switch str {
			case strNone:
				switch c {
				case '#':
					for i < len(text) && text[i] != '\n' {
						i++
					}
					continue
				case '"':
					if strings.HasPrefix(text[i:], `"""`) {
						str, i = strMultiBasic, i+3
					} else {
						str, i = strBasic, i+1
					}
					continue
				case '\'':
					if strings.HasPrefix(text[i:], "'''") {
						str, i = strMultiLiteral, i+3
					} else {
						str, i = strLiteral, i+1
					}
					continue
				case '[', '{':
					// The brackets of a header open no value.
					if ln.kind != lineHeader {
						depth++
					}
				case ']', '}':
					if ln.kind != lineHeader && depth > 0 {
						depth--
					}
				}
				i++
			case strBasic, strMultiBasic:
				switch {
				case c == '\\' && i+1 < len(text) && text[i+1] != '\n':
					// The character after a backslash ends no string.
					i += 2
				case c == '"' && str == strBasic:
					str, i = strNone, i+1
				case c == '"':
					n := run(text[i:], '"')
					if n >= 3 {
						str = strNone
					}
					// A string may end with as many as two quotes of
					// its own before the three that close it.
					i += min(n, 5)
				default:
					i++
				}
			case strLiteral:
				if c == '\'' {
					str = strNone
				}
				i++
			case strMultiLiteral:
				if c != '\'' {
					i++
					continue
				}
				n := run(text[i:], '\'')
				if n >= 3 {
					str = strNone
				}
				i += min(n, 5)
			}
		}
		// A string on one line ends with the line at the latest.
		if str == strBasic || str == strLiteral {
			str = strNone
		}
		if i < len(text) {
			i++
		}
		ln.end = i
		out = append(out, ln)
		start = i
	}
	return out
}

// run counts the bytes c that s begins with.
func run(s string, c byte) int {
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	return n
}

// header reads a table header line: the keys of the table's name, and
// whether the table is one of an array ("[[name]]"). It reports false for
// a line it cannot read, which includes a quoted key with a backslash.
func header(text string) (path []string, array, ok bool) {
	s := strings.TrimLeft(strings.TrimPrefix(text, bom), " \t")
	if !strings.HasPrefix(s, "[") {
		return nil, false, false
	}
	s = s[1:]
	if strings.HasPrefix(s, "[") {
		array, s = true, s[1:]
	}
	for {
		s = strings.TrimLeft(s, " \t")
		if s == "" {
			return nil, false, false
		}
		var key string
		switch q := s[0]; q {
		case '"', '\'':
			end := strings.IndexByte(s[1:], q)
			if end < 0 {
				return nil, false, false
			}
			key, s = s[1:1+end], s[end+2:]
			if q == '"' && strings.Contains(key, `\`) {
				return nil, false, false
			}
		default:
			n := 0
			for n < len(s) && bare(s[n]) {
				n++
			}
			if n == 0 {
				return nil, false, false
			}
			key, s = s[:n], s[n:]
		}
		path = append(path, key)
		s = strings.TrimLeft(s, " \t")
		if strings.HasPrefix(s, ".") {
			s = s[1:]
			continue
		}
		break
	}
	closing := "]"
	if array {
		closing = "]]"
	}
	if !strings.HasPrefix(s, closing) {
		return nil, false, false
	}
	rest := strings.TrimSpace(s[len(closing):])
	if rest != "" && !strings.HasPrefix(rest, "#") {
		return nil, false, false
	}
	return path, array, true
}

// bare reports whether c can be in a key written with no quotes.
func bare(c byte) bool {
	return c == '_' || c == '-' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
