package local

import (
	"reflect"
	"strings"
	"testing"
)

func TestScanLinesTellsHeadersFromValues(t *testing.T) {
	text := strings.Join([]string{
		`# a comment`,           // comment
		``,                      // blank
		`[[ticket]]`,            // header
		`key = "DEMO-1" # [x]`,  // value
		`a = """`,               // value
		`[[ticket]]`,            // inside
		`# not a comment`,       // inside
		``,                      // inside
		`\"""`,                  // inside
		`"""`,                   // inside
		`b = '''`,               // value
		`[[ticket]]'''`,         // inside
		`c = "[[ticket]]"`,      // value
		`d = '[ticket]' # ''' `, // value
		`e = [`,                 // value
		`  [["ticket"]],`,       // inside
		`  # inside`,            // inside
		`]`,                     // inside
		`f = { a = [1,`,         // value
		`2] }`,                  // inside
		`  [ticket.x] # sub`,    // header
		`g = """x""""`,          // value
		`  `,                    // blank
		`[["ticket"]]`,          // header
		`h = "a\"b" # "`,        // value
		`[last]`,                // header, with no newline after it
	}, "\n")
	type row struct {
		kind   int
		inside bool
	}
	v, in := row{kind: lineValue}, row{kind: lineValue, inside: true}
	c, b, h := row{kind: lineComment}, row{kind: lineBlank}, row{kind: lineHeader}
	want := []row{c, b, h, v, v, in, in, in, in, in, v, in, v, v, v, in, in, in, v, in, h, v, b, h, v, h}

	lines := scanLines(text)
	if len(lines) != len(want) {
		t.Fatalf("%d lines, want %d", len(lines), len(want))
	}
	pos := 0
	for i, ln := range lines {
		if got := (row{ln.kind, ln.inside}); got != want[i] {
			t.Errorf("line %d %q = %+v, want %+v", i+1, text[ln.start:ln.end], got, want[i])
		}
		if ln.start != pos {
			t.Errorf("line %d starts at %d, want %d", i+1, ln.start, pos)
		}
		pos = ln.end
	}
	if pos != len(text) {
		t.Fatalf("the lines end at %d of %d", pos, len(text))
	}

	// The same text with the other newline and a byte order mark.
	crlf := bom + strings.ReplaceAll(text, "\n", "\r\n")
	for i, ln := range scanLines(crlf) {
		if got := (row{ln.kind, ln.inside}); got != want[i] {
			t.Errorf("CRLF line %d = %+v, want %+v", i+1, got, want[i])
		}
	}
}

func TestHeader(t *testing.T) {
	type result struct {
		path  []string
		array bool
		ok    bool
	}
	for text, want := range map[string]result{
		"[[ticket]]":                     {[]string{"ticket"}, true, true},
		"[ticket]\r\n":                   {[]string{"ticket"}, false, true},
		"  [[ ticket . comment ]] # x\n": {[]string{"ticket", "comment"}, true, true},
		`[["ticket"]]`:                   {[]string{"ticket"}, true, true},
		`[['ticket'.'a.b']]`:             {[]string{"ticket", "a.b"}, true, true},
		`[ticket."a]b".c-d_1]`:           {[]string{"ticket", "a]b", "c-d_1"}, false, true},
		"[[\"tick\\" + "u0065t\"]]":      {},
		"[[ticket]":                      {},
		"[[ticket]] x":                   {},
		"[]":                             {},
		"[a.]":                           {},
		"key = 1":                        {},
	} {
		path, array, ok := header(text)
		if got := (result{path, array, ok}); !reflect.DeepEqual(got, want) {
			t.Errorf("header(%q) = %+v, want %+v", text, got, want)
		}
	}
}

func TestSplitFile(t *testing.T) {
	text := "+++\ntitle = \"One\"\nnote = \"\"\"\n+++\n\"\"\"\n+++\n\nBody\n+++\nmore\n"
	parts, fault := splitFile(text)
	if fault != "" {
		t.Fatal(fault)
	}
	if want := "title = \"One\"\nnote = \"\"\"\n+++\n\"\"\"\n"; parts.front != want {
		t.Errorf("front = %q, want %q", parts.front, want)
	}
	if want := "\nBody\n+++\nmore\n"; parts.body != want {
		t.Errorf("body = %q, want %q", parts.body, want)
	}
	if text[:parts.open] != "+++\n" || text[parts.shut:parts.rest] != "+++\n" {
		t.Errorf("parts = %+v", parts)
	}

	// The other newline, a byte order mark, and no newline at the end.
	parts, fault = splitFile(bom + "+++ \r\ntitle = \"One\"\r\n+++")
	if fault != "" || parts.front != "title = \"One\"\r\n" || parts.body != "" {
		t.Errorf("parts = %+v, %q", parts, fault)
	}
	parts, fault = splitFile("+++\n+++\n")
	if fault != "" || parts.front != "" || parts.body != "" {
		t.Errorf("empty front matter = %+v, %q", parts, fault)
	}
	for _, text := range []string{"", "+++", "+++\n", "+++\ntitle = \"One\"\n", "title = \"One\"\n+++\n", "++++\n+++\n"} {
		if _, fault := splitFile(text); fault == "" {
			t.Errorf("splitFile(%q) found front matter", text)
		}
	}
}

func TestInlineValues(t *testing.T) {
	for want, v := range map[string]any{
		`"a\"b\\c\n\t\u0001"`:    "a\"b\\c\n\t\x01",
		`7`:                      int64(7),
		`true`:                   true,
		`1.5`:                    1.5,
		`2.0`:                    2.0,
		`1e+21`:                  1e21,
		`["a", 1, [2]]`:          []any{"a", int64(1), []any{int64(2)}},
		`{ a = 1, "b c" = "x" }`: map[string]any{"b c": "x", "a": int64(1)},
		`[{ a = 1 }, {}]`:        []map[string]any{{"a": int64(1)}, {}},
		`[]`:                     []any{},
	} {
		got, err := inline(v)
		if err != nil || got != want {
			t.Errorf("inline(%#v) = %s, %v, want %s", v, got, err, want)
		}
	}
	if _, err := inline(struct{}{}); err == nil {
		t.Error("a value of an unknown type was written")
	}
}
