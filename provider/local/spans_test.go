package local

import (
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestSpansEndAtTheLastLineOfATicket(t *testing.T) {
	text := `# Above the first ticket.

[[ticket]]
key = "DEMO-1"
# A comment inside the ticket.
note = """
[[ticket]]
"""

  [[ticket.comment]]
  body = 'One'

# Between the tickets.

[[ticket]] # the second
key = "DEMO-2"
tags = [
  "a",
  # a comment in a list
]

[other]
x = 1

[[ticket]]
key = "DEMO-3"
[ticket.where]
floor = 1
# Below the last ticket.
`
	got, err := spans(text)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"[[ticket]]\nkey = \"DEMO-1\"\n# A comment inside the ticket.\nnote = \"\"\"\n[[ticket]]\n\"\"\"\n\n  [[ticket.comment]]\n  body = 'One'\n",
		"[[ticket]] # the second\nkey = \"DEMO-2\"\ntags = [\n  \"a\",\n  # a comment in a list\n]\n",
		"[[ticket]]\nkey = \"DEMO-3\"\n[ticket.where]\nfloor = 1\n",
	}
	if len(got) != len(want) {
		t.Fatalf("%d spans, want %d", len(got), len(want))
	}
	for i, s := range got {
		if text[s.start:s.end] != want[i] {
			t.Errorf("span %d = %q, want %q", i+1, text[s.start:s.end], want[i])
		}
	}
}

func TestSpansRefuseWhatTheyCannotTellApart(t *testing.T) {
	for name, text := range map[string]string{
		"a table of a ticket after another table": "[[ticket]]\nkey = \"DEMO-1\"\n[other]\nx = 1\n[ticket.where]\nfloor = 1\n",
		"a header with an escape":                 "[[\"tick\\" + "u0065t\"]]\nkey = \"DEMO-1\"\n",
		"a single table":                          "[ticket]\nkey = \"DEMO-1\"\n",
	} {
		if got, err := spans(text); err == nil {
			t.Errorf("%s: spans = %v", name, got)
		}
	}
	// Tickets written inline have no spans, which blocks tells from the
	// number of tickets.
	inline := "ticket = [{ key = \"DEMO-1\" }]\n"
	if got, err := spans(inline); err != nil || len(got) != 0 {
		t.Fatalf("spans = %v, %v", got, err)
	}
	if _, err := blocks(inline, 1); err == nil {
		t.Fatal("blocks took an inline array")
	}
}

// seeds are list files that are hard to divide into tickets, and that tq
// must still divide.
var seeds = []string{
	mixed[listFile],
	"[[ticket]]",
	"[[ticket]]\n[[ticket]]\n[[ticket]]\n",
	// Headers inside strings.
	"[[ticket]]\nkey = \"A-1\"\nbody = \"\"\"\n[[ticket]]\nkey = \"A-2\"\n\"\"\"\n\n[[ticket]]\nkey = \"A-3\"\n",
	"[[ticket]]\nbody = '''\n[[ticket]]\n[other]\n'''\n[[ticket]]\nx = '[[ticket]]'\ny = \"[[ticket]] \\\" [x]\"\n",
	"[[ticket]]\na = \"\"\"x\"\"\"\"\"\nb = '''y'''''\nc = \"\"\"\\\n  [[ticket]]\n  \\\"\"\"\"\n[[ticket]]\nd = 1\n",
	"[[ticket]]\na = \"\"\"\\\"\"\"\n[[ticket]]\n\"\"\"\n[[ticket]]\n",
	// Comments.
	"# [[ticket]]\n[[ticket]] # [[ticket]]\nkey = \"A-1\" # \"\"\"\n# end\n\n[[ticket]]\n# only a comment\n",
	// CRLF, and a byte order mark.
	"[[ticket]]\r\nkey = \"A-1\"\r\nbody = \"\"\"\r\none\r\n[[ticket]]\r\n\"\"\"\r\n\r\n# c\r\n[[ticket]]\r\nkey = \"A-2\"\r\n",
	bom + "[[ticket]]\nkey = \"A-1\"\n",
	// Inline tables, arrays over several lines, dotted keys.
	"[[ticket]]\nwhere = { floor = 1, room = \"[[ticket]]\" }\nlist = [\n  [1, 2],\n  [[\"ticket\"]],\n]\na.b.c = 1\n\"q.r\".s = 2\n",
	"[[ticket]]\nwhere = { a = [1,\n2], b = {\n c = 1,\n},\n}\n[[ticket]]\nx = [\n[[1]]\n]\n",
	// Tables of a ticket.
	"[[ticket]]\nkey = \"A-1\"\n[ticket.where]\nfloor = 1\n[[ticket.comment]]\nbody = \"x\"\n[ticket.comment.meta]\nseen = true\n[[ticket]]\nkey = \"A-2\"\n",
	"[[ ticket ]]\n[[ \"ticket\" . comment ]]\nat = 2026-01-02T03:04:05Z\n[['ticket']]\n[ticket . 'a.b']\nx = 1\n",
	// Other tables between and around tickets.
	"top = 1\n[other]\nticketed = 2\n[[ticket]]\nkey = \"A-1\"\n[other.ticket]\nx = 1\n[[ticket]]\nkey = \"A-2\"\n[[tickets]]\nkey = \"B-1\"\n",
	"ticket = []\n",
	// A carriage return written as an escape, before a newline.
	"[[ticket]]\n0=\"\"\"\\r\\r\n\"\"\"",
	"[[ticket]]\r\na = \"\"\"\\r\r\n\\r\\n\"\"\"\r\nb = \"x\\r\\ny\"\r\n",
	// Values of every type.
	"[[ticket]]\ni = -7\nf = 1.5e3\ng = inf\nh = nan\nb = false\nd1 = 2026-01-02T03:04:05.5+05:30\nd2 = 2026-01-02 03:04:05\nd3 = 2026-01-02\nd4 = 03:04:05.25\n" +
		"s = \"tab\\there \\\\ \\\" \\r\"\n\"\" = \"empty key\"\n\"a b\" = 1\n'c\"d' = 2\n",
}

// others are files with no tickets to divide, or with tickets in a form
// tq reads and refuses to write.
var others = []string{
	"",
	"# nothing\n",
	"[ticket]\nkey = \"A-1\"\n",
	"[[ticket]]\nkey = \"A-1\"\n[other]\nx = 1\n[ticket.where]\nfloor = 1\n",
	"ticket = [{ key = \"A-1\" }, { key = \"A-2\", comment = [{ body = \"x\" }] }]\n",
	"ticket = [\n  { key = \"A-1\" },\n]\n[other]\n",
}

// FuzzSpans checks the scanner against the decoder. For text that decodes
// into a list of tickets, either tq refuses to write the file, or the spans
// are those tickets: as many of them, in order and apart, and each one
// decoding alone into the ticket it stands for. Then a ticket written again
// as tq writes it, in place of its span, leaves a file with the same
// tickets, or one tq refuses to write.
func FuzzSpans(f *testing.F) {
	for _, s := range append(seeds, others...) {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		var root map[string]any
		if _, err := toml.Decode(text, &root); err != nil {
			return
		}
		tickets, ok := tableList(root[listTable])
		if !ok {
			return
		}
		all, err := blocks(text, len(tickets))
		if err != nil {
			return
		}
		end := 0
		for i, s := range all {
			if s.start < end || s.end < s.start || s.end > len(text) {
				t.Fatalf("span %d is %+v, after one that ends at %d", i+1, s, end)
			}
			end = s.end
			if !alone(text[s.start:s.end], tickets[i]) {
				t.Fatalf("span %d does not decode alone into ticket %d:\n%q", i+1, i+1, text[s.start:s.end])
			}
		}
		for i, s := range all {
			block, err := render(tickets[i], true, newline(text))
			if err != nil {
				t.Fatalf("ticket %d cannot be written: %v", i+1, err)
			}
			out := text[:s.start] + block + text[s.end:]
			var again map[string]any
			if _, err := toml.Decode(out, &again); err != nil {
				t.Fatalf("ticket %d written again leaves a file that cannot be read: %v\n%q", i+1, err, out)
			}
			if !same(again, root) {
				t.Fatalf("ticket %d written again changes the file:\n%q\nfrom:\n%q", i+1, out, text)
			}
		}
	})
}

// taken reports whether text decodes into a list of tickets that tq
// divides into as many spans.
func taken(t *testing.T, text string) bool {
	t.Helper()
	var root map[string]any
	if _, err := toml.Decode(text, &root); err != nil {
		t.Errorf("a seed is not TOML: %v\n%s", err, text)
		return false
	}
	tickets, ok := tableList(root[listTable])
	if !ok {
		return false
	}
	_, err := blocks(text, len(tickets))
	return err == nil
}

// The fuzzer passes text tq refuses, so a scanner that refused everything
// would pass it too. This test holds the scanner to dividing the seeds.
func TestSeedsAreDividedOrRefused(t *testing.T) {
	for _, text := range seeds {
		if !taken(t, text) {
			t.Errorf("tq refuses a file it should divide:\n%s", text)
		}
	}
	for _, text := range others {
		if taken(t, text) {
			t.Errorf("tq divides a file it should refuse:\n%s", text)
		}
	}
	if !strings.Contains(errForm.Error(), "[[ticket]] table") {
		t.Fatalf("the refusal does not name the form: %v", errForm)
	}
}
