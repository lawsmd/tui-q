package local

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// inline writes a decoded TOML value on one line, as it can stand after
// "key = " or inside an array. It returns an error for a value of a type
// the decoder never gives.
func inline(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return quote(x), nil
	case bool:
		return strconv.FormatBool(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case int:
		return strconv.Itoa(x), nil
	case float64:
		return float(x), nil
	case time.Time:
		return timeText(x), nil
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			s, err := inline(item)
			if err != nil {
				return "", err
			}
			parts[i] = s
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	case []map[string]any:
		items := make([]any, len(x))
		for i, m := range x {
			items[i] = m
		}
		return inline(items)
	case map[string]any:
		if len(x) == 0 {
			return "{}", nil
		}
		parts := make([]string, 0, len(x))
		for _, k := range sortedKeys(x) {
			s, err := inline(x[k])
			if err != nil {
				return "", err
			}
			parts = append(parts, keyText(k)+" = "+s)
		}
		return "{ " + strings.Join(parts, ", ") + " }", nil
	}
	return "", fmt.Errorf("a value of type %T cannot be written", v)
}

// show is a value as the interface shows it when it is neither a string
// nor a list of strings.
func show(v any) string {
	s, err := inline(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return s
}

// keyText writes a key, in quotes when it holds more than letters,
// digits, "_" and "-".
func keyText(k string) string {
	if k == "" {
		return `""`
	}
	for i := 0; i < len(k); i++ {
		if !bare(k[i]) {
			return quote(k)
		}
	}
	return k
}

// quote writes a string on one line, as a TOML basic string.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if control(r) {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// control reports whether TOML wants r written as an escape.
func control(r rune) bool {
	return r < 0x20 || r == 0x7f
}

// float writes a number so that it is read back as a float and not as a
// whole number.
func float(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(s, ".e") {
		s += ".0"
	}
	return s
}

// timeText writes a time in the kind it was read as: a date and time with
// an offset, one with none, a date, or a time of day.
func timeText(t time.Time) string {
	switch t.Location().String() {
	case zoneDatetime:
		return t.Format("2006-01-02T15:04:05.999999999")
	case zoneDate:
		return t.Format("2006-01-02")
	case zoneTime:
		return t.Format("15:04:05.999999999")
	}
	return t.Format(time.RFC3339Nano)
}
