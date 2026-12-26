package tuiq

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lawsmd/tui-q/internal/registry"
	"github.com/lawsmd/tui-q/internal/ui"
	"github.com/lawsmd/tui-q/provider/local"
	"github.com/lawsmd/tui-q/ticket"
)

// localSite names local tickets in the folders tq keeps on this machine.
// Drafts and the open tabs are kept for every project together: the ID of
// a local ticket names its project.
const localSite = "local"

// localRef names a local ticket to another program: its project and key.
func localRef(t ticket.Ticket) string { return t.ID }

// localProject returns the project in the folder dir, as the list of the
// projects on this machine has it. With listed set the folder is put on
// the list: it has tickets. Otherwise nothing is written, and the project
// is as the list would have it.
//
// The name and the colour that the project's own settings give win over
// the ones in the list.
func localProject(dir string, listed bool) local.Project {
	// Settings that cannot be read have their defaults here. The provider
	// shows what is wrong with them where the tickets are.
	set, _ := local.ReadSettings(dir)
	proj := local.Project{Dir: dir, Name: set.Name, Colour: set.Colour}
	path, err := registry.Path()
	if err == nil {
		var entry registry.Project
		if listed {
			entry, err = registry.Touch(path, dir, set.Name, set.Colour)
		} else {
			entry, err = registry.Lookup(path, dir, set.Name)
		}
		if err == nil {
			proj.ID, proj.Name = entry.ID, entry.Name
			if proj.Colour == "" {
				proj.Colour = entry.Colour
			}
		}
	}
	if err != nil {
		// The project still opens, named after its folder.
		fmt.Fprintln(os.Stderr, "tq: the list of projects could not be read:", err)
	}
	return proj
}

// openLocal returns the provider of the project in dir. A folder with no
// tickets is put on the list of projects when its first ticket is made.
func openLocal(dir string, found bool) *local.Provider {
	prov := local.Open(localProject(dir, found))
	prov.OnCreate(func(p local.Project) {
		path, err := registry.Path()
		if err == nil {
			_, err = registry.Touch(path, p.Dir, p.Name, "")
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "tq: the folder could not be put on the list of projects:", err)
		}
	})
	return prov
}

// localSource is the source of the local tickets of the project in dir.
// found says the folder has tickets already.
func localSource(dir string, found bool) (from, error) {
	prof, err := local.LoadProfile(dir)
	if err != nil {
		return from{}, err
	}
	// The profile was read from the same file, so it can be read.
	set, err := local.ReadSettings(dir)
	if err != nil {
		return from{}, err
	}
	prov := openLocal(dir, found)
	name := filepath.Base(dir)
	if projects := prov.Projects(); len(projects) == 1 {
		name = projects[0].Name
	}
	return from{
		Source:   ui.Source{Name: "local", Profile: prof, Provider: prov, Ref: localRef, Actions: set.Actions()},
		title:    "local tickets of " + name,
		site:     localSite,
		settings: localSite + " " + dir,
		local:    true,
	}, nil
}

// allSource is the source of "tq all": the local tickets of every project
// on the list that can be reached now.
func allSource() (from, error) {
	path, err := registry.Path()
	if err != nil {
		return from{}, err
	}
	listed, err := registry.Read(path)
	if err != nil {
		return from{}, err
	}
	var projects []local.Project
	for _, p := range listed {
		if !local.Exists(p.Dir) {
			continue
		}
		proj := local.Project{ID: p.ID, Dir: p.Dir, Name: p.Name, Colour: p.Colour}
		if set, err := local.ReadSettings(p.Dir); err == nil && set.Colour != "" {
			proj.Colour = set.Colour
		}
		projects = append(projects, proj)
	}
	if len(projects) == 0 {
		return from{}, errors.New(`no folder with local tickets is listed yet: run "tq" or "tq new TITLE" in a project folder first`)
	}
	prof, err := local.AllProfile()
	if err != nil {
		return from{}, err
	}
	return from{
		Source:   ui.Source{Name: "all", Profile: prof, Provider: local.All(projects), Ref: localRef},
		title:    "local tickets of every project",
		site:     localSite,
		settings: localSite + " all",
		local:    true,
	}, nil
}

// tagFlags collects the values of a flag given more than once.
type tagFlags []string

func (t *tagFlags) String() string { return strings.Join(*t, ", ") }

func (t *tagFlags) Set(v string) error {
	if v = strings.TrimSpace(v); v != "" {
		*t = append(*t, v)
	}
	return nil
}

// newTicket makes a local ticket in the project of the folder cwd, or in
// cwd when no folder above it has tickets, and prints the name of the
// ticket: its project and key. It is run as "tq new" by a person or by an
// LLM agent. An agent can also write the ticket into the files itself:
// "tq guide" says how.
func newTicket(w io.Writer, in io.Reader, cwd string, args []string) error {
	flags := flag.NewFlagSet("tq new", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	flags.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	priority := flags.Int("priority", 0, "from 1, the highest, to 5")
	status := flags.String("status", "", "one of the statuses of the project")
	body := flags.String("body", "", `the description, or "-" to read it from the standard input`)
	file := flags.Bool("file", false, "give the ticket a file of its own")
	list := flags.Bool("list", false, "put the ticket in the list file")
	var tags tagFlags
	flags.Var(&tags, "tag", "a tag; give the flag again for each one")

	// The title may come before the flags, after them or between them.
	title, rest := "", args
	for {
		if err := flags.Parse(rest); err != nil {
			return err
		}
		if flags.NArg() == 0 {
			break
		}
		if title != "" {
			return fmt.Errorf("unexpected argument %q: a title of several words goes in quotes", flags.Arg(0))
		}
		title, rest = flags.Arg(0), flags.Args()[1:]
	}
	if strings.TrimSpace(title) == "" {
		flags.Usage()
		return errors.New("a new ticket needs a title")
	}
	if *file && *list {
		return errors.New("--file and --list cannot both be given")
	}

	values := map[string]ticket.Value{ticket.FieldTitle: ticket.Text(title)}
	if *priority != 0 {
		values[ticket.FieldPriority] = ticket.Text(strconv.Itoa(*priority))
	}
	if *status != "" {
		values[ticket.FieldStatus] = ticket.Text(*status)
	}
	if len(tags) > 0 {
		values[local.FieldTags] = ticket.Value{Items: tags}
	}
	switch {
	case *body == "-":
		text, err := io.ReadAll(in)
		if err != nil {
			return fmt.Errorf("the description: %w", err)
		}
		values[ticket.FieldBody] = ticket.Text(string(text))
	case *body != "":
		values[ticket.FieldBody] = ticket.Text(*body)
	}
	switch {
	case *file:
		values[local.FieldLayout] = ticket.Text(local.LayoutFile)
	case *list:
		values[local.FieldLayout] = ticket.Text(local.LayoutList)
	}

	at := resolve(cwd, nil, false, isDir)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	t, err := openLocal(at.dir, at.found).Create(ctx, values)
	if err != nil {
		return err
	}
	fmt.Fprintln(w, localRef(t))
	return nil
}

// guide prints how local tickets are kept, for an LLM agent that is to
// read or change them, and then what holds for the folder cwd: where its
// tickets are, how their keys start, and the statuses they can have.
func guide(w io.Writer, cwd string, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("guide takes no argument %q", args[0])
	}
	fmt.Fprint(w, strings.TrimRight(local.Guide, "\n"), "\n")

	at := resolve(cwd, nil, false, isDir)
	store := filepath.Join(at.dir, storeFolder)
	set, err := local.ReadSettings(at.dir)
	fmt.Fprint(w, "\n## This folder\n\n")
	if at.found {
		fmt.Fprintf(w, "The tickets of this folder are in `%s`.\n", store)
	} else {
		fmt.Fprintf(w, "This folder has no tickets yet. The first one makes `%s`.\n", store)
	}
	if err != nil {
		fmt.Fprintf(w, "Its settings cannot be read: %v\n", err)
		return nil
	}
	fmt.Fprintf(w, "The key of a new ticket starts with `%s-`.\n", set.Prefix)
	fmt.Fprintf(w, "The statuses are %s. A finished ticket has the status %s.\n",
		quoted(set.Statuses), quoted(set.Done))
	where := "an entry in `tickets.toml`"
	if set.New == local.LayoutFile {
		where = "a file of its own in `tickets/`"
	}
	fmt.Fprintf(w, "`tq new` and the interface make a new ticket as %s.\n", where)
	return nil
}

// quoted writes a list of names in code voice, with "and" before the last.
func quoted(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "`" + n + "`"
	}
	switch len(out) {
	case 0:
		return "none"
	case 1:
		return out[0]
	}
	return strings.Join(out[:len(out)-1], ", ") + " and " + out[len(out)-1]
}
