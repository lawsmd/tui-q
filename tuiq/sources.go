package tuiq

import (
	"errors"
	"fmt"
	"os"

	"github.com/lawsmd/tui-q/internal/attach"
	"github.com/lawsmd/tui-q/internal/drafts"
	"github.com/lawsmd/tui-q/internal/people"
	"github.com/lawsmd/tui-q/internal/prefs"
	"github.com/lawsmd/tui-q/internal/ui"
	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/ticket"
)

// from is one platform tq shows tickets from: a source of the interface,
// with what the commands print of it and where its files are kept.
type from struct {
	ui.Source
	// title names the platform in what a command prints.
	title string
	// site names the platform in the folders tq keeps for it on this
	// machine: drafts, people, files and the open tabs. settings names it
	// for the settings changed in the interface, which the local tickets
	// of each folder have their own of.
	site, settings string
	// local says the tickets are files in a project folder, which an agent
	// reads and changes itself.
	local bool
	// open makes the provider of a source that has none yet. A platform
	// that asks for credentials is opened only by a command that reads it.
	open func() (provider.Provider, error)
}

// ref names a ticket of the source to another program.
func (f from) ref(t ticket.Ticket) string {
	if f.Ref != nil {
		return f.Ref(t)
	}
	return t.Key
}

// connect makes the provider of the source, when it has none.
func (f *from) connect() error {
	if f.Provider != nil || f.open == nil {
		return nil
	}
	prov, err := f.open()
	f.Provider = prov
	return err
}

// keep opens what the interface keeps for the source on this machine.
// Whatever has no place to be kept lasts until the program exits.
func (f *from) keep() {
	if path, err := prefs.Path(f.settings); err == nil {
		f.Prefs = prefs.Open(path)
	}
	if dir, err := drafts.Dir(f.site); err == nil {
		f.Drafts = drafts.Open(dir)
	}
	if path, err := people.Path(f.site); err == nil {
		f.People = people.Open(path)
	}
	if dir, err := attach.Dir(f.site); err == nil {
		f.Files = attach.Open(dir)
	}
}

// Modes tq is started in by its first argument.
const (
	// modeDemo shows the demo profile and nothing else.
	modeDemo = "demo"
	// modeAll shows the local tickets of every project together.
	modeAll = "all"
)

// sources returns what tq shows when it is started in the folder cwd, in
// the order of the tabs: the queues of the profile, then the local tickets.
func (c config) sources(mode, cwd string) ([]from, error) {
	switch mode {
	case modeDemo:
		if c.demo == "" {
			return nil, errors.New("this tq has no demo")
		}
		prof, err := profile.Parse(c.demo)
		if err != nil {
			return nil, err
		}
		return []from{platform(prof)}, nil
	case modeAll:
		all, err := allSource()
		if err != nil {
			return nil, err
		}
		return []from{all}, nil
	}

	hasProfile := c.profileText != "" || os.Getenv(profile.EnvOverride) != ""
	at := resolve(cwd, c.roots, hasProfile, isDir)
	var out []from
	if at.instance {
		prof, err := profile.Load(c.profileText)
		if err != nil {
			return nil, err
		}
		src := platform(prof)
		src.Actions, src.Sections, src.Fields = c.actions, c.sections, c.fields
		out = append(out, src)
	}
	if at.local {
		src, err := localSource(at.dir, at.found)
		if err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, nil
}

// platform is the source of a profile that names a ticketing platform.
func platform(prof *profile.Profile) from {
	// What is kept on this machine is kept per site.
	site := prof.Provider.Kind + " " + prof.Provider.BaseURL
	title := prof.Provider.Kind
	if prof.Provider.BaseURL != "" {
		title += ", " + prof.Provider.BaseURL
	}
	return from{
		Source:   ui.Source{Name: prof.Provider.Kind, Profile: prof},
		title:    title,
		site:     site,
		settings: site,
		open:     func() (provider.Provider, error) { return provider.New(prof.Provider) },
	}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// ticketArg reads a first argument that is not a command as the link, key
// or number of a ticket, and returns the source the ticket is of and the
// ticket's ID. A source that owns what was typed is asked first, as in
// the jump box of the interface. Nothing may follow the argument on the
// command line.
func ticketArg(sources []from, arg string, rest []string) (int, string, error) {
	var first error
	for _, owned := range []bool{true, false} {
		for i, src := range sources {
			o, ok := src.Provider.(provider.Owner)
			if owned != (ok && o.Owns(arg)) {
				continue
			}
			id, err := src.Provider.Resolve(arg)
			if err != nil {
				if first == nil {
					first = err
				}
				continue
			}
			if len(rest) > 0 {
				return 0, "", fmt.Errorf("unexpected argument %q after the ticket", rest[0])
			}
			return i, id, nil
		}
	}
	return 0, "", fmt.Errorf("no command named %q, and it names no ticket: %w", arg, first)
}
