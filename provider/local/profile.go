package local

import (
	_ "embed"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/ticket"
)

//go:embed profile.toml
var projectProfile string

//go:embed all.toml
var allProfile string

// Guide tells an LLM agent how to read and edit local tickets: where the
// files are, their form, and what tq does with them. "tq guide" prints it.
//
//go:embed guide.md
var Guide string

// LoadProfile returns the profile of the project in the folder dir: the
// default profile of a local project, with what the project's config.toml
// sets in place of the defaults. [[queue]] tables replace the default
// queues, each key of [ticket] replaces that key of the default ticket
// view, and each [fields.NAME] table replaces or adds that field.
//
// A board grouped by status that names no lanes has the statuses of the
// project as its lanes.
func LoadProfile(dir string) (*profile.Profile, error) {
	prof, err := profile.Parse(projectProfile)
	if err != nil {
		return nil, fmt.Errorf("local: default profile: %w", err)
	}
	cfg, err := readConfig(dir, prof.Ticket)
	if err != nil {
		return nil, err
	}
	if len(cfg.Queues) > 0 {
		prof.Queues = cfg.Queues
	}
	prof.Ticket = cfg.Ticket
	for name, f := range cfg.Fields {
		prof.Fields[name] = f
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	prof.Provider.Kind, prof.Provider.BaseURL = Kind, dir

	statuses := cfg.settings(dir).Statuses
	for i := range prof.Queues {
		q := &prof.Queues[i]
		byStatus := q.GroupBy == "" || q.GroupBy == ticket.FieldStatus
		if q.Layout == profile.LayoutBoard && byStatus && len(q.Lanes) == 0 {
			q.Lanes = slices.Clone(statuses)
		}
	}
	if err := prof.Check(); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, storeDir, configFile), err)
	}
	return prof, nil
}

// AllProfile returns the profile that shows the tickets of every project
// together, for a provider made with All.
func AllProfile() (*profile.Profile, error) {
	prof, err := profile.Parse(allProfile)
	if err != nil {
		return nil, fmt.Errorf("local: profile of every project: %w", err)
	}
	return prof, nil
}
