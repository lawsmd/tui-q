package tuiq

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// tree is a set of folders that exist, for resolve to ask about.
type tree map[string]bool

func (tr tree) isDir(path string) bool { return tr[filepath.Clean(path)] }

// abs makes a path of this machine's kind from one written with slashes.
func abs(path string) string {
	if path == "" {
		return ""
	}
	if runtime.GOOS == "windows" {
		return filepath.FromSlash("C:" + path)
	}
	return path
}

func TestResolve(t *testing.T) {
	folders := tree{
		abs("/work/api/.tq"):       true,
		abs("/home/notes/.tq"):     true,
		abs("/home/notes/sub/.tq"): true,
	}
	work := []string{abs("/work"), abs("/jobs/site")}
	for _, c := range []struct {
		name       string
		cwd        string
		roots      []string
		hasProfile bool
		want       place
	}{
		{
			name: "a folder with no tickets and no profile shows local tickets, none yet",
			cwd:  "/home/empty",
			want: place{local: true, dir: "/home/empty"},
		},
		{
			name: "a folder with tickets",
			cwd:  "/home/notes",
			want: place{local: true, dir: "/home/notes", found: true},
		},
		{
			name: "a folder under one with tickets shows those",
			cwd:  "/home/notes/drafts/old",
			want: place{local: true, dir: "/home/notes", found: true},
		},
		{
			name: "the nearest folder with tickets wins",
			cwd:  "/home/notes/sub/deep",
			want: place{local: true, dir: "/home/notes/sub", found: true},
		},
		{
			name:       "inside a root with no tickets: the profile alone",
			cwd:        "/work/web/src",
			roots:      work,
			hasProfile: true,
			want:       place{instance: true, dir: "/work/web/src"},
		},
		{
			name:       "inside a root with tickets: both",
			cwd:        "/work/api/cmd",
			roots:      work,
			hasProfile: true,
			want:       place{instance: true, local: true, dir: "/work/api", found: true},
		},
		{
			name:       "the root itself is inside it",
			cwd:        "/jobs/site",
			roots:      work,
			hasProfile: true,
			want:       place{instance: true, dir: "/jobs/site"},
		},
		{
			name:       "outside every root: local tickets alone",
			cwd:        "/home/notes",
			roots:      work,
			hasProfile: true,
			want:       place{local: true, dir: "/home/notes", found: true},
		},
		{
			name:       "outside every root with no tickets",
			cwd:        "/home/empty",
			roots:      work,
			hasProfile: true,
			want:       place{local: true, dir: "/home/empty"},
		},
		{
			name:       "a folder whose name starts as a root does is not inside it",
			cwd:        "/workshop",
			roots:      work,
			hasProfile: true,
			want:       place{local: true, dir: "/workshop"},
		},
		{
			name:       "an instance that names no roots covers every folder",
			cwd:        "/home/empty",
			hasProfile: true,
			want:       place{instance: true, dir: "/home/empty"},
		},
		{
			name:       "and shows local tickets where there are some",
			cwd:        "/home/notes",
			hasProfile: true,
			want:       place{instance: true, local: true, dir: "/home/notes", found: true},
		},
		{
			name:  "roots mean nothing without a profile",
			cwd:   "/work/web",
			roots: work,
			want:  place{local: true, dir: "/work/web"},
		},
	} {
		c.want.dir = abs(c.want.dir)
		if got := resolve(abs(c.cwd), c.roots, c.hasProfile, folders.isDir); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestWithin(t *testing.T) {
	for _, c := range []struct {
		dir, root string
		want      bool
	}{
		{"/work", "/work", true},
		{"/work/a/b", "/work", true},
		{"/work/a/b", "/work/", true},
		{"/work", "/work/a", false},
		{"/workshop", "/work", false},
		{"/other", "/work", false},
		{"/work", "", false},
	} {
		if got := within(abs(c.dir), abs(c.root)); got != c.want {
			t.Errorf("within(%q, %q) = %v", c.dir, c.root, got)
		}
	}
	if runtime.GOOS == "windows" {
		if !within(strings.ToUpper(abs("/work/a")), abs("/work")) {
			t.Error("the case of a path counts on Windows")
		}
		if within(`D:\work\a`, abs("/work")) {
			t.Error("a folder on another drive is inside the root")
		}
	}
}
