package tuiq

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/lawsmd/tui-q/internal/ui"
)

const buttonConfig = `statuses = ["Waiting", "To look at", "Looked at"]

[[button]]
name = "Seen it"
status = "Looked at"
key = "v"
`

const buttonList = `# A note between the tickets.

[[ticket]]
key = "NOTES-1"
title = "Look at the gate"
status = "To look at"
updated = 2026-03-01T09:00:00Z
%s
# Kept as it is.
[[ticket]]
key = "NOTES-2"
title = "Another"
status = "To look at"
`

const buttonFile = `+++
title = "Look at the gate"
status = "To look at"
updated = 2026-03-01T09:00:00Z
%s+++

# The gate

Text with  two spaces, a	tab and +++ in it.   
` + "\r\nA line that ends another way, and no newline at the end"

// where is the cell a text starts at on the screen.
func where(screen, text string) (x, y int, ok bool) {
	for y, line := range strings.Split(screen, "\n") {
		if at := strings.Index(line, text); at >= 0 {
			return ansi.StringWidth(line[:at]), y, true
		}
	}
	return 0, 0, false
}

// TestButtonSetsTheStatus takes a ticket through the interface as the
// program builds it, for a ticket in the list and for one in a file of its
// own: a click on the button, or its key, sets the status and the time of
// the change and leaves the rest of the text as it was.
func TestButtonSetsTheStatus(t *testing.T) {
	// The comment by "agent" is not one of the person at the keyboard.
	byAgent := "[[%scomment]]\nat = 2026-03-01T09:00:00Z\nby = \"agent\"\nbody = \"\"\"\nReady.\n\"\"\"\n"
	byMe := "\n[[%scomment]]\nat = 2026-03-01T10:00:00Z\nbody = \"\"\"\nIt is too low.\n\"\"\"\n"
	for _, c := range []struct {
		name     string
		inFile   bool
		key      bool
		comments string
		warned   bool
	}{
		{"click, list", false, false, "\n" + byAgent + byMe, false},
		{"key, list", false, true, "\n" + byAgent, true},
		{"click, file", true, false, "\n" + byAgent, true},
		{"key, file", true, true, "\n" + byAgent + byMe, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			home(t)
			dir := project(t, "notes")
			store := filepath.Join(dir, storeFolder)
			if err := os.MkdirAll(filepath.Join(store, "tickets"), 0o755); err != nil {
				t.Fatal(err)
			}
			path, before := filepath.Join(store, "tickets.toml"), buttonList
			table := "ticket."
			if c.inFile {
				path, before, table = filepath.Join(store, "tickets", "NOTES-1.md"), buttonFile, ""
			}
			before = strings.Replace(before, "%s", strings.ReplaceAll(c.comments, "%s", table), 1)
			for file, text := range map[string]string{filepath.Join(store, "config.toml"): buttonConfig, path: before} {
				if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			src, err := localSource(dir, true)
			if err != nil {
				t.Fatal(err)
			}
			src.keep()
			m := ui.New([]ui.Source{src.Source}, ui.Options{Poll: 5 * time.Millisecond})
			run := &loop{m: m, queue: []tea.Cmd{m.Init()}}
			run.give(tea.WindowSizeMsg{Width: 130, Height: 40})
			screen := func() string { return ansi.Strip(m.View().Content) }
			click := func(text string) {
				t.Helper()
				x, y, ok := where(screen(), text)
				if !ok {
					t.Fatalf("no %q on the screen\n%s", text, screen())
				}
				run.give(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				run.give(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
			}
			run.until(t, func() bool {
				return strings.Contains(screen(), "Look at the gate") && strings.Contains(screen(), "loaded")
			})
			click("Look at the gate")
			run.until(t, func() bool { return strings.Contains(screen(), "Ready.") })
			if out := screen(); !strings.Contains(out, "Seen it") || !strings.Contains(out, "v: Seen it") {
				t.Fatalf("the ticket has no button, or the foot does not name its key\n%s", out)
			}

			if c.key {
				run.give(tea.KeyPressMsg{Code: 'v', Text: "v"})
			} else {
				click("Seen it")
			}
			run.until(t, func() bool { return strings.Contains(screen(), "Set NOTES-1 to Looked at") })
			out := screen()
			if strings.Contains(out, "Seen it") {
				t.Errorf("the button is still offered\n%s", out)
			}
			if got := strings.Contains(out, "It has no comment of yours"); got != c.warned {
				t.Errorf("the status bar says there is no comment: %v, want %v\n%s", got, c.warned, out)
			}

			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			after := string(data)
			// The first status and updated are those of NOTES-1.
			status := strings.Index(after, "\nstatus = \"Looked at\"\n")
			stamp := regexp.MustCompile(`\nupdated = .*\n`)
			if status < 0 || strings.Contains(after, "updated = 2026-03-01T09:00:00Z") {
				t.Fatalf("the status or the time was not written:\n%s", after)
			}
			got := strings.Replace(after, "Looked at", "To look at", 1)
			got = stamp.ReplaceAllString(got, "\nupdated = 2026-03-01T09:00:00Z\n")
			if got != before {
				t.Errorf("more changed than the status and the time.\nbefore:\n%q\nafter:\n%q", before, after)
			}

			// The queue was read again: the ticket is finished there now.
			run.give(tea.KeyPressMsg{Code: tea.KeyEscape})
			run.until(t, func() bool { return !strings.Contains(screen(), "Look at the gate") })
		})
	}
}
