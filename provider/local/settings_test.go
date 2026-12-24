package local

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSettingsDefaults(t *testing.T) {
	want := Settings{
		Prefix:   "MYAPP2",
		Name:     "my-app 2",
		Statuses: []string{"Open", "In progress", "Done"},
		Done:     []string{"Done"},
		New:      LayoutList,
	}
	// A folder with no .tq, one with no config.toml and one with an empty
	// config.toml have the same settings.
	none := filepath.Join(t.TempDir(), "my-app 2")
	for name, dir := range map[string]string{
		"no .tq":   none,
		"no file":  folder(t, "my-app 2", nil),
		"empty":    folder(t, "my-app 2", map[string]string{configFile: ""}),
		"comments": folder(t, "my-app 2", map[string]string{configFile: "# nothing set\n"}),
	} {
		got, err := ReadSettings(dir)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: settings = %+v, %v, want %+v", name, got, err, want)
		}
	}
}

func TestDefaultPrefix(t *testing.T) {
	for name, want := range map[string]string{
		"demo":       "DEMO",
		"my-app":     "MYAPP",
		"2026 plans": "PLANS",
		"v2":         "V2",
		"123":        "TASK",
		"...":        "TASK",
	} {
		if got := defaultPrefix(name); got != want {
			t.Errorf("defaultPrefix(%q) = %q, want %q", name, got, want)
		}
		if !prefixPattern.MatchString(defaultPrefix(name)) {
			t.Errorf("defaultPrefix(%q) is not a prefix", name)
		}
	}
}

func TestSettingsFromConfig(t *testing.T) {
	dir := folder(t, "demo", map[string]string{configFile: `prefix = "gd"
name = "Garden"
colour = "#AABBCC"
statuses = ["Todo", "Doing", "Shipped", "Dropped"]
done = ["Shipped", "Dropped"]
new = "file"

[[queue]]
name = "Mine"
query = "state=open"

[ticket]
sidebar = ["status"]

[fields.area]
label = "Area"
`})
	got, err := ReadSettings(dir)
	want := Settings{
		Prefix:   "GD",
		Name:     "Garden",
		Colour:   "#aabbcc",
		Statuses: []string{"Todo", "Doing", "Shipped", "Dropped"},
		Done:     []string{"Shipped", "Dropped"},
		New:      LayoutFile,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("settings = %+v, %v, want %+v", got, err, want)
	}

	// The last of the statuses given is the one that means finished.
	dir = folder(t, "demo", map[string]string{configFile: "statuses = [\"A\", \"B\"]\n"})
	if got, err := ReadSettings(dir); err != nil || !reflect.DeepEqual(got.Done, []string{"B"}) {
		t.Fatalf("done = %v, %v", got.Done, err)
	}
	// A project may have no status that means finished.
	dir = folder(t, "demo", map[string]string{configFile: "done = []\n"})
	if got, err := ReadSettings(dir); err != nil || len(got.Done) != 0 {
		t.Fatalf("done = %v, %v", got.Done, err)
	}
}

func TestSettingsErrors(t *testing.T) {
	for text, want := range map[string]string{
		"prefx = \"DEMO\"\n":                              `unknown key "prefx"`,
		"[ticket]\nsidebars = [\"status\"]\n":             `unknown key "ticket.sidebars"`,
		"[[queue]]\nname = \"A\"\nqery = \"\"":            `unknown key "queue.qery"`,
		"prefix = \"7up\"\n":                              `prefix "7up" is not letters and digits`,
		"prefix = \"de-mo\"\n":                            `prefix "de-mo"`,
		"colour = \"blue\"\n":                             `colour "blue" is not #rrggbb`,
		"statuses = []\n":                                 "statuses is empty",
		"statuses = [\"A\", \"a\"]\n":                     `statuses has "a" more than once`,
		"statuses = [\"A\", \" \"]\n":                     "statuses has an empty status",
		"done = [\"Shipped\"]\n":                          `done has "Shipped", which is not one of the statuses`,
		"new = \"folder\"\n":                              `new is "folder"`,
		"[[button]]\nkey = \"d\"\n":                       `button 1 has the status ""`,
		"[[button]]\nstatus = \"Shipped\"\nkey = \"d\"\n": `button 1 has the status "Shipped"`,
		"[[button]]\nstatus = \"Done\"\n":                 `button "Done" has the key ""`,
		"[[button]]\nstatus = \"Done\"\nkey = \"q\"\n":    `button "Done" has the key "q"`,
		"[[button]]\nstatus = \"Done\"\nkey = \"D\"\n":    `button "Done" has the key "D"`,
		"[[button]]\nstatus = \"Done\"\nkey = \"d\"\n[[button]]\nstatus = \"Open\"\nkey = \"d\"\n": `the same key "d"`,
		"[[button]]\nstatus = \"Done\"\nkey = \"d\"\nrun = \"x\"\n":                                `unknown key "button.run"`,
		"name = \n": "toml:",
	} {
		dir := folder(t, "demo", map[string]string{configFile: text})
		got, err := ReadSettings(dir)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error = %v, want one with %q", text, err, want)
			continue
		}
		if !strings.Contains(err.Error(), configFile) {
			t.Errorf("%q: the error does not name the file: %v", text, err)
		}
		// The settings that come with an error are the defaults.
		if got.Prefix != "DEMO" || got.Name != "demo" || len(got.Statuses) != 3 || got.New != LayoutList {
			t.Errorf("%q: settings with an error = %+v", text, got)
		}
	}
}

// The text of a button is its status when the settings give none, and the
// status is written as the project writes it. The guide's example is read.
func TestButtonsFromConfig(t *testing.T) {
	dir := folder(t, "demo", map[string]string{configFile: "[[button]]\nstatus = \"done\"\nkey = \"1\"\n"})
	got, err := ReadSettings(dir)
	if want := []Button{{Name: "Done", Status: "Done", Key: "1"}}; err != nil || !reflect.DeepEqual(got.Buttons, want) {
		t.Errorf("buttons = %+v, %v, want %+v", got.Buttons, err, want)
	}
	dir = folder(t, "demo", map[string]string{configFile: fenced(t, "Settings", "toml")})
	got, err = ReadSettings(dir)
	if want := []Button{{Name: "Close", Status: "Done", Key: "d"}}; err != nil || !reflect.DeepEqual(got.Buttons, want) {
		t.Errorf("the buttons of the guide = %+v, %v, want %+v", got.Buttons, err, want)
	}
}

// A config with a key this version does not know is reported, and the rest
// of it still holds: no ticket gets a status the project does not have.
func TestAnUnknownKeyKeepsTheStatuses(t *testing.T) {
	dir := folder(t, "demo", map[string]string{configFile: "statuses = [\"To look at\", \"Looked at\"]\n\n[fields.open]\nlater = true\n"})
	got, err := ReadSettings(dir)
	if err == nil || !reflect.DeepEqual(got.Statuses, []string{"To look at", "Looked at"}) {
		t.Errorf("statuses = %v, %v", got.Statuses, err)
	}
}
