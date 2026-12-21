package local

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// How tq waits for the files of a project. A test shortens them.
var (
	// lockWait is how long a write waits for another to end.
	lockWait = 2 * time.Second
	// lockStale is the age at which a lock file is taken to be left over
	// from a program that died, and is removed.
	lockStale = 10 * time.Second
)

// attempts is how many times a write starts over because the file changed
// under it.
const attempts = 3

// renames is how many times a rename that was refused is tried again.
const renames = 20

// now is the time a write gives a ticket. Files hold whole seconds.
var now = func() time.Time { return time.Now().Truncate(time.Second) }

// lock takes the lock file of a .tq folder, which keeps two programs from
// writing at once, and returns the function that gives it back.
func lock(dir string) (func(), error) {
	path := filepath.Join(dir, lockFile)
	deadline := time.Now().Add(lockWait)
	for {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			fmt.Fprintf(f, "%d\n", os.Getpid())
			f.Close()
			return func() { os.Remove(path) }, nil
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if info, serr := os.Stat(path); serr == nil && time.Since(info.ModTime()) > lockStale {
			os.Remove(path)
		}
		if time.Now().After(deadline) {
			if !errors.Is(err, fs.ErrExist) {
				return nil, err
			}
			return nil, fmt.Errorf("another program is writing to these tickets, or left %s behind: remove the file if no tq is running", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// replace writes data to a new file beside path and renames it over path,
// so that no reader finds half a file.
func replace(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		mode := fs.FileMode(0o644)
		if info, serr := os.Stat(path); serr == nil {
			mode = info.Mode().Perm()
		}
		err = os.Chmod(tmp.Name(), mode)
	}
	// Windows refuses the rename while another program has the file open,
	// so a refusal is tried again for a short time.
	for try := 0; err == nil; try++ {
		if err = os.Rename(tmp.Name(), path); err == nil {
			return nil
		}
		if try == renames {
			break
		}
		time.Sleep(25 * time.Millisecond)
		err = nil
	}
	os.Remove(tmp.Name())
	return err
}

// forget drops the last read, so that the next one reads the files.
func (s *store) forget() {
	s.mu.Lock()
	s.snap = nil
	s.mu.Unlock()
}

// draft is a ticket as a write means to leave it.
type draft struct {
	// raw is the table of the ticket, to change in place.
	raw map[string]any
	// body, when set, is the new description.
	body *string
	// settings are the settings of the project.
	settings Settings
	// folder is the folder of the file the ticket is in, which a path in
	// its text starts from.
	folder string
}

// change rewrites one ticket: it reads the file the ticket is in, lets
// edit change the ticket, and writes the file back with every byte outside
// the ticket as it was. hook is called before the file is checked for a
// change made by another program.
//
// tq never writes a file it could not read, or a result it cannot read
// back as the tickets it meant to write.
func (s *store) change(key string, hook func(string), edit func(*draft) error) error {
	if !Exists(s.proj.Dir) {
		return fmt.Errorf("ticket %s not found in %s", key, s.proj.Name)
	}
	s.writing.Lock()
	defer s.writing.Unlock()
	unlock, err := lock(s.path())
	if err != nil {
		return err
	}
	defer unlock()
	defer s.forget()

	var path string
	for range attempts {
		snap := s.read()
		r := snap.find(key)
		if r == nil {
			return fmt.Errorf("ticket %s not found in %s", key, s.proj.Name)
		}
		if r.fault != "" {
			return fmt.Errorf("%s cannot be changed: %s", r.key, r.fault)
		}
		path = r.src.path
		d := &draft{raw: cloneTable(r.raw), settings: snap.settings, folder: filepath.Dir(path)}
		if err := edit(d); err != nil {
			return err
		}
		d.raw[keyUpdated] = now()
		tidy(d.raw)
		var out string
		if r.src.list {
			out, err = rewriteEntry(r, d)
		} else {
			out, err = rewriteFile(r, d)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if hook != nil {
			hook(path)
		}
		done, err := commit(r.src, path, out)
		if err != nil || done {
			return err
		}
	}
	return errBusy(path)
}

func errBusy(path string) error {
	return fmt.Errorf("%s changed %d times while tq was writing to it: nothing was written, try again", path, attempts)
}

// commit writes the new text of a file, unless the file has changed since
// src was read: it then writes nothing and reports false, and the write
// starts over from the file as it is now. A nil src is a file that was not
// there.
func commit(src *source, path, out string) (bool, error) {
	info, err := os.Stat(path)
	switch {
	case src == nil && err == nil:
		return false, nil
	case src == nil && os.IsNotExist(err):
	case err != nil:
		return false, err
	case info.Size() != src.size || !info.ModTime().Equal(src.mod):
		return false, nil
	}
	return true, replace(path, []byte(out))
}

// storedBody is a description or a comment as tq writes it: with no space
// after it, and ending in a newline when it is not empty.
func storedBody(s string) string {
	s = strings.TrimRight(unix(clean(s)), " \t\n")
	if s == "" {
		return ""
	}
	return s + "\n"
}

// tidy ends the description and the text of each comment of a ticket with
// a newline, so that tq writes each with the closing quotes on a line of
// their own. The interface drops the newline when it reads the text.
func tidy(raw map[string]any) {
	end := func(table map[string]any) {
		if s, ok := table[keyBody].(string); ok && s != "" && !strings.HasSuffix(s, "\n") {
			table[keyBody] = s + "\n"
		}
	}
	end(raw)
	if comments, ok := tableList(raw[keyComment]); ok {
		for _, c := range comments {
			end(c)
		}
	}
}

// errUnsafe is the error for a result tq will not write.
func errUnsafe(why string) error {
	return fmt.Errorf("tq could not write the change safely (%s): nothing was written", why)
}

// rewriteEntry returns the text of the list file with the entry of r
// written again from the draft, and every byte outside the entry kept.
func rewriteEntry(r *record, d *draft) (string, error) {
	if d.body != nil {
		if body := storedBody(*d.body); body != "" {
			d.raw[keyBody] = body
		} else {
			delete(d.raw, keyBody)
		}
	}
	text := string(r.src.data)
	all, err := blocks(text, len(r.src.tickets))
	if err != nil {
		return "", err
	}
	at := all[r.index]
	if !alone(text[at.start:at.end], r.src.tickets[r.index]) {
		return "", errForm
	}
	block, err := render(d.raw, true, newline(text))
	if err != nil {
		return "", err
	}
	out := text[:at.start] + block + text[at.end:]
	want := append([]map[string]any(nil), r.src.tickets...)
	want[r.index] = d.raw
	return out, checkList(out, want)
}

// checkList reads the text of a list file back and returns an error unless
// it holds the tickets of want, in order.
func checkList(text string, want []map[string]any) error {
	got, fault := listEntries([]byte(text))
	if fault != "" {
		return errUnsafe(fault)
	}
	if len(got) != len(want) {
		return errUnsafe(fmt.Sprintf("the file would hold %d tickets, not %d", len(got), len(want)))
	}
	for i := range want {
		if !same(got[i], want[i]) {
			return errUnsafe(fmt.Sprintf("ticket %d of the file would not be what it should", i+1))
		}
	}
	return nil
}

// rewriteFile returns the text of a ticket file with its front matter
// written again from the draft. The bytes of the description are kept
// unless the draft has a new one.
func rewriteFile(r *record, d *draft) (string, error) {
	text := string(r.src.data)
	parts, fault := splitFile(text)
	if fault != "" {
		return "", errors.New(fault)
	}
	eol := newline(text)
	front, err := render(d.raw, false, eol)
	if err != nil {
		return "", err
	}
	out := text[:parts.open] + front + text[parts.shut:]
	body := parts.body
	if d.body != nil {
		shut := strings.TrimRight(text[parts.shut:parts.rest], "\r\n") + eol
		body = ""
		if stored := storedBody(*d.body); stored != "" {
			body = eol + strings.ReplaceAll(stored, "\n", eol)
		}
		out = text[:parts.open] + front + shut + body
	}
	return out, checkFile(out, d.raw, body)
}

// checkFile reads the text of a ticket file back and returns an error
// unless its front matter is the table want and its description is body,
// byte for byte.
func checkFile(text string, want map[string]any, body string) error {
	parts, fault := splitFile(text)
	if fault != "" {
		return errUnsafe(fault)
	}
	var got map[string]any
	if _, err := toml.Decode(parts.front, &got); err != nil {
		return errUnsafe(firstLine(err.Error()))
	}
	if got == nil {
		got = map[string]any{}
	}
	if !same(got, want) {
		return errUnsafe("the front matter would not be what it should")
	}
	if parts.body != body {
		return errUnsafe("the description would not be what it should")
	}
	return nil
}
