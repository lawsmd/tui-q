// Package tuiq is the entry point of tui-q. The stock binary and every
// instance module call Run; an instance passes options to change what the
// program does.
package tuiq

import (
	"errors"
	"fmt"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/lawsmd/tui-q/ext"
	"github.com/lawsmd/tui-q/internal/checklist"
	"github.com/lawsmd/tui-q/internal/editor"
	"github.com/lawsmd/tui-q/internal/session"
	"github.com/lawsmd/tui-q/internal/ui"
	"github.com/lawsmd/tui-q/profile"

	// Platforms available to every build.
	_ "github.com/lawsmd/tui-q/provider/ado"
	_ "github.com/lawsmd/tui-q/provider/fake"
	_ "github.com/lawsmd/tui-q/provider/jira"
)

type config struct {
	profileText string
	demo        string
	roots       []string
	actions     []ext.Action
	sections    []ext.Section
	fields      []ext.Fields
}

// Option changes how Run behaves.
type Option func(*config)

// WithProfile gives the profile as TOML text, usually embedded in the
// binary with go:embed. The TQ_PROFILE environment variable, when set,
// names a file that is loaded in its place.
func WithProfile(text string) Option {
	return func(c *config) { c.profileText = text }
}

// WithRoots names the folders the profile covers: the folders the work
// that the profile's queues hold is done in. Started in one of them, or in
// a folder under one, tq shows the queues of the profile, with the local
// tickets of the folder beside them when it has some. Started anywhere
// else it shows local tickets alone. Without this option the profile
// covers every folder.
func WithRoots(dirs ...string) Option {
	return func(c *config) { c.roots = append(c.roots, dirs...) }
}

// WithDemo gives the profile that "tq demo" shows, as TOML text. It is for
// the stock binary: the demo shows made-up tickets and no local ones.
func WithDemo(text string) Option {
	return func(c *config) { c.demo = text }
}

// WithActions adds the instance's own actions to every ticket: a button in
// the ticket view and a line in the context menu for each.
func WithActions(actions ...ext.Action) Option {
	return func(c *config) { c.actions = append(c.actions, actions...) }
}

// WithSections adds the instance's own sections to the top of the sidebar
// of the ticket view, in the order given.
func WithSections(sections ...ext.Section) Option {
	return func(c *config) { c.sections = append(c.sections, sections...) }
}

// WithFields adds the instance's own fields to the sidebar of the ticket
// view, under the profile's sidebar fields, for the tickets each applies
// to.
func WithFields(fields ...ext.Fields) Option {
	return func(c *config) { c.fields = append(c.fields, fields...) }
}

// usage is printed by "tq help" and with the error for an unknown command.
const usage = `usage:
  tq                                  start the interface on the tickets of this folder
  tq LINK                             start on one ticket, named by a link, key or number
  tq order [--queue NAME] [--limit N] print the tickets of each queue in working order
  tq tabs                             print the tickets open in each running tq
  tq check                            read every queue once and print what came back
  tq new TITLE [--priority N] [--status S] [--tag T] [--body TEXT | -] [--file | --list]
                                      make a local ticket in this folder and print its name
  tq guide                            print how local tickets are kept, for an LLM agent
  tq all [LINK | order | tabs | check]
                                      the same for the local tickets of every project
  tq demo [LINK | order | tabs | check]
                                      the same for the made-up tickets of the demo
  tq help                             print this
`

// Run starts the interface and returns when the user quits.
//
// What it shows depends on the folder it is started in. In a folder the
// profile covers (WithRoots) it shows the queues of the profile, and the
// local tickets of the folder beside them when the folder has some. In any
// other folder, and in a program with no profile, it shows local tickets
// alone: those of the nearest folder upwards that has a .tq folder, or
// none yet.
//
// The program's first argument can name a command that runs without the
// interface: "order" prints the working order, "tabs" the tickets open in
// the interfaces that are running, "check" tests a profile, "new" makes a
// local ticket, "guide" prints how local tickets are kept, and "help"
// prints the usage. "all" and "demo" come before any of the first three,
// or alone, and change the tickets it is about: the local tickets of every
// project on this machine, or the demo's. Any other argument has to name a
// ticket, by link, key or number: the interface then starts on that ticket
// and loads no queue. An argument that names neither is an error, so that
// a mistyped command does not start a full-screen program.
func Run(opts ...Option) error {
	var cfg config
	for _, opt := range opts {
		opt(&cfg)
	}
	args := os.Args[1:]
	first := func() string {
		if len(args) == 0 {
			return ""
		}
		return args[0]
	}
	switch first() {
	case "help", "-h", "-help", "--help":
		fmt.Print(usage)
		return nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	mode := ""
	switch first() {
	case modeDemo, modeAll:
		mode, args = args[0], args[1:]
	case "new":
		return newTicket(os.Stdout, os.Stdin, cwd, args[1:])
	case "guide":
		return guide(os.Stdout, cwd, args[1:])
	}
	command := first()
	if command != "" {
		args = args[1:]
	}

	sources, err := cfg.sources(mode, cwd)
	if err != nil {
		return err
	}
	for _, src := range sources {
		if err := checklistFiles(src.Profile, src.site); err != nil {
			return err
		}
	}
	if command == "tabs" {
		// The tabs are read from files on this machine, so the command
		// needs no credentials and is run before any provider is made.
		// An interface keeps its file under the first platform it shows.
		var dirs []string
		files := false
		for _, src := range sources {
			dir, err := session.Dir(src.site)
			if err != nil {
				return err
			}
			dirs, files = append(dirs, dir), files || src.local
		}
		return tabs(os.Stdout, dirs, files, args)
	}
	for i := range sources {
		if err := sources[i].connect(); err != nil {
			return err
		}
	}
	switch command {
	case "check":
		return check(os.Stdout, sources)
	case "order":
		return order(os.Stdout, sources, args)
	}

	uiOpts := ui.Options{Poll: pollEvery}
	if command != "" {
		n, id, err := ticketArg(sources, command, args)
		if err != nil {
			fmt.Fprint(os.Stderr, usage)
			return err
		}
		uiOpts.Ticket, uiOpts.TicketSource = id, n
	}
	list := make([]ui.Source, len(sources))
	for i := range sources {
		sources[i].keep()
		list[i] = sources[i].Source
	}
	if dir, err := session.Dir(sources[0].site); err == nil {
		uiOpts.Session = session.Open(dir)
	}
	// The comment box is an editor drawn by a browser, which is started
	// when the first ticket is shown and stopped here.
	uiOpts.OpenEditor, uiOpts.WarmEditor = editor.Open, editor.Warm
	uiOpts.OpenPicture = editor.OpenPicture
	defer editor.Shutdown()
	model := ui.New(list, uiOpts)
	_, err = tea.NewProgram(model).Run()
	// A description that was not written yet is written as the interface
	// closes. One that could not be is lost, and the user is told which.
	return errors.Join(err, model.Close())
}

// pollEvery is how often the interface asks a provider whose tickets other
// programs change whether they have.
const pollEvery = 2 * time.Second

// checklistFiles gives every checklist queue the full path of its file:
// the one the profile names, with ~ and environment variables filled in,
// or one in the user's config directory.
func checklistFiles(prof *profile.Profile, site string) error {
	for i := range prof.Queues {
		q := &prof.Queues[i]
		if !q.Checklist() {
			continue
		}
		var err error
		if q.File == "" {
			q.File, err = checklist.DefaultPath(site, q.Name)
		} else {
			q.File, err = checklist.Expand(q.File)
		}
		if err != nil {
			return fmt.Errorf("queue %q: file: %w", q.Name, err)
		}
	}
	return nil
}
