package tuiq

import (
	"path/filepath"
	"runtime"
	"strings"
)

// storeFolder is the folder inside a project that holds its local tickets.
const storeFolder = ".tq"

// place is what the folder tq was started in gives it to show.
type place struct {
	// instance says the queues of the profile belong here.
	instance bool
	// local says local tickets are shown, and dir is the project folder
	// they are in. found says the folder has tickets already. When it has
	// none, dir is the folder tq was started in, and nothing is written
	// there until the first ticket is made.
	local bool
	dir   string
	found bool
}

// resolve decides what tq shows when it is started in the folder cwd.
//
// The local tickets are those of the nearest folder, from cwd upwards, that
// has a .tq folder. hasProfile says the program was built with a profile,
// and roots are the folders that profile covers. In one of them, or
// anywhere when the instance names no roots, tq shows the queues of the
// profile, and the local tickets beside them when the folder has some.
// Everywhere else it shows local tickets alone.
//
// isDir reports whether a path is a folder. cwd is absolute.
func resolve(cwd string, roots []string, hasProfile bool, isDir func(string) bool) place {
	cwd = filepath.Clean(cwd)
	p := place{dir: cwd}
	for dir := cwd; ; {
		if isDir(filepath.Join(dir, storeFolder)) {
			p.dir, p.found = dir, true
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if hasProfile {
		p.instance = len(roots) == 0
		for _, root := range roots {
			if within(cwd, root) {
				p.instance = true
			}
		}
	}
	p.local = p.found || !p.instance
	return p
}

// within reports whether the folder dir is root or is inside it. Windows
// takes no account of case in a path.
func within(dir, root string) bool {
	if root == "" {
		return false
	}
	dir, root = filepath.Clean(dir), filepath.Clean(root)
	if runtime.GOOS == "windows" {
		dir, root = strings.ToLower(dir), strings.ToLower(root)
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
