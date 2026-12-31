package server

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// plugins keeps the images of the user, DATA/custom/image-plugins/ID/, in step with the folders there. They
// are entries like the built-in ones.
type plugins struct {
	dir     string
	upd     *updater
	builtIn []*Entry

	scanning sync.Mutex // one scan at a time
	unread   bool       // the last scan could not read the folder
	mu       sync.Mutex // guards known
	known    map[string]pluginState
}

type pluginState struct{ stamp, problem string }

func pluginDir(data string) string { return filepath.Join(data, "custom", "image-plugins") }

func newPlugins(data string, upd *updater, builtIn []*Entry) *plugins {
	p := &plugins{dir: pluginDir(data), upd: upd, builtIn: builtIn, known: map[string]pluginState{}}
	if err := p.addExamples(); err != nil {
		slog.Error("plugin", "err", err)
	}
	p.scan()
	return p
}

// addExamples puts the examples there that this data folder never had. Who has deleted all it had wants no others.
func (p *plugins) addExamples() error {
	there := func(id string) bool {
		_, err := os.Lstat(filepath.Join(p.dir, id))
		_, err2 := os.Lstat(filepath.Join(p.dir, id+example))
		return err == nil || err2 == nil
	}
	had := strings.Fields(settingOr(p.upd.db, "examples", "tinycore")) // that of 0.1.0-beta.1, which kept no list
	if !there("") {
		had = nil
	} else if !slices.ContainsFunc(had, there) {
		return nil
	}
	examples := mustSub(embeddedFiles, "plugins")
	list, err := fs.ReadDir(examples, ".")
	if err != nil {
		return err
	}
	for _, d := range list {
		if !exampleWanted(d.Name()) {
			continue
		}
		if id := strings.TrimSuffix(d.Name(), example); !slices.Contains(had, id) {
			if !there(id) {
				if err := os.CopyFS(filepath.Join(p.dir, d.Name()), mustSub(examples, d.Name())); err != nil {
					return err
				}
			}
			had = append(had, id)
		}
	}
	return setSetting(p.upd.db, "examples", strings.Join(had, " "))
}

// run looks at the folder every second, like the ISOs do.
func (p *plugins) run() {
	for range time.Tick(time.Second) {
		p.scan()
	}
}

func (p *plugins) scan() {
	p.scanning.Lock()
	defer p.scanning.Unlock()
	ids, err := pluginIDs(p.dir)
	if p.unread = err != nil; p.unread {
		return // a disk that is gone for now: the entries stay
	}
	for _, id := range ids {
		s := pluginState{stamp: pluginStamp(filepath.Join(p.dir, id))}
		p.mu.Lock()
		old, seen := p.known[id]
		p.mu.Unlock()
		if seen && old.stamp == s.stamp {
			continue
		}
		e, err := loadPlugin(p.dir, id, p.builtIn)
		if err == nil {
			err = p.upd.add(e)
		} else if !p.isBuiltIn(id) {
			p.upd.take(id) // its settings and downloads stay until it is right again
		}
		if err != nil {
			s.problem = err.Error()
			slog.Warn("plugin", "id", id, "err", err)
		} else {
			slog.Info("plugin", "id", id, "name", e.Name)
			if e.warning != "" {
				slog.Warn("plugin", "id", id, "warning", e.warning)
			}
		}
		p.mu.Lock()
		p.known[id] = s
		p.mu.Unlock()
		p.upd.ev.send("images", nil)
	}
	p.mu.Lock()
	var gone []string
	for id := range p.known {
		if !slices.Contains(ids, id) {
			gone = append(gone, id)
			delete(p.known, id)
		}
	}
	p.mu.Unlock()
	for _, id := range gone {
		slog.Info("plugin", "id", id, "is", "gone")
		if p.isBuiltIn(id) {
			continue
		}
		if err := p.upd.drop(id); err != nil {
			slog.Error("plugin", "id", id, "err", err)
		}
	}
}

// isBuiltIn: the ID is taken, also by a language of a Windows.
func (p *plugins) isBuiltIn(id string) bool {
	e := p.upd.entry(id)
	return hasEntry(p.builtIn, id) || e != nil && !e.plugin
}

func hasEntry(entries []*Entry, id string) bool {
	return slices.ContainsFunc(entries, func(e *Entry) bool { return e.ID == id })
}

// pluginFault is a plugin that can not be used, as the web UI shows it.
type pluginFault struct {
	ID      string `json:"id"`
	Problem string `json:"problem"`
}

func (p *plugins) faults() []pluginFault {
	p.mu.Lock()
	defer p.mu.Unlock()
	list := []pluginFault{}
	for id, s := range p.known {
		if s.problem != "" {
			list = append(list, pluginFault{id, s.problem})
		}
	}
	slices.SortFunc(list, func(a, b pluginFault) int { return cmp.Compare(a.ID, b.ID) })
	return list
}

// loadPlugins reads all plugins once, for the command line.
func loadPlugins(data string, builtIn []*Entry) (entries []*Entry, faults []pluginFault, err error) {
	ids, err := pluginIDs(pluginDir(data))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	for _, id := range ids {
		if e, err := loadPlugin(pluginDir(data), id, builtIn); err != nil {
			faults = append(faults, pluginFault{id, err.Error()})
		} else {
			entries = append(entries, e)
		}
	}
	return entries, faults, err
}

// example ends the name of a folder that is no plugin until somebody renames it.
const example = ".example"

// pluginIDs lists the folders in dir. Links are there, too: loadPlugin says that they do not work.
func pluginIDs(dir string) (ids []string, err error) {
	list, err := os.ReadDir(dir)
	for _, d := range list {
		if !d.Type().IsRegular() && !strings.HasPrefix(d.Name(), ".") && !strings.HasSuffix(d.Name(), example) {
			ids = append(ids, d.Name())
		}
	}
	return ids, err
}

// editorFile is what an editor keeps beside a file while it is open.
var editorFile = regexp.MustCompile(`^\..*\.sw.$|^4913$|~$`)

// pluginStamp changes when a file in dir does.
func pluginStamp(dir string) string {
	var b strings.Builder
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			fmt.Fprintln(&b, path, err)
			return nil
		}
		if d.IsDir() {
			fmt.Fprintln(&b, path)
		} else if st, err := d.Info(); err == nil && !editorFile.MatchString(d.Name()) {
			fmt.Fprintln(&b, path, st.Mode(), st.Size(), st.ModTime().UnixNano())
		}
		return nil
	})
	return b.String()
}

var validPluginID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// menuLabels are the labels of the boot menu itself, which an image can not have as its ID.
var menuLabels = []string{"ended", "failed", "graphics", "menu", "own", "signed", "start", "unsigned"}

func loadPlugin(dir, id string, builtIn []*Entry) (*Entry, error) {
	path := filepath.Join(dir, id)
	id = strings.TrimSuffix(id, example) // check looks at one, too
	st, err := os.Lstat(path)
	switch {
	case err != nil:
		return nil, err
	case !st.IsDir():
		return nil, errors.New("this is a link: put the folder itself here")
	case !validPluginID.MatchString(id):
		return nil, errors.New("the name of the folder is the ID: only small letters, digits and -")
	case hasEntry(builtIn, id):
		return nil, fmt.Errorf("%q is already a built-in image. Give your folder another name.", id)
	case slices.Contains(menuLabels, id) || strings.HasPrefix(id, "iso-"):
		return nil, fmt.Errorf("PXEChamp uses the name %q itself. Give your folder another name.", id)
	}
	if err := filepath.WalkDir(path, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.Type() != fs.ModeSymlink {
			return err
		}
		rel, _ := filepath.Rel(path, file)
		f, err := os.OpenInRoot(path, rel)
		if err != nil {
			return fmt.Errorf("%s: a link out of the folder or to nothing", rel)
		}
		return f.Close()
	}); err != nil {
		return nil, err
	}
	e, err := loadEntry(folder(path), mustSub(embeddedFiles, "entries"), id)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("there is no entry.yaml in the folder")
	} else if err != nil {
		return nil, err
	}
	e.plugin = true
	switch {
	case e.Always || e.CustomFiles || e.Languages != nil:
		return nil, errors.New("entry.yaml: always, custom_files and languages are only for built-in images")
	case e.Uses != "" && !slices.ContainsFunc(builtIn, func(o *Entry) bool { return o.ID == e.Uses && o.Resolve != "" }):
		return nil, fmt.Errorf("entry.yaml: uses %s, which is no built-in image with a download", e.Uses)
	}
	if name := e.lacks(); name != "" {
		b, _ := os.ReadFile(filepath.Join(path, "entry.yaml"))
		// no fault: the script may have another way, or a web server in front of us the file
		e.warning = yamlFault(b, fmt.Errorf("script has the file %q, which is not beside entry.yaml, and no resolve.js downloads it", name)).Error()
	}
	return e, nil
}

// lacks returns a file that the script starts and that is nowhere, "" for none.
func (e *Entry) lacks() string {
	if e.downloads() {
		return ""
	}
	for l := range strings.Lines(e.Script) {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "#") || strings.HasSuffix(l, "||") {
			continue // a comment, or it goes on without the file
		}
		for _, m := range inURL.FindAllStringSubmatch(l, -1) {
			if _, err := fs.Stat(e.dir, strings.TrimSuffix(m[1], "/")); err != nil {
				return m[1]
			}
		}
	}
	return ""
}

// folder is a file system that no link leads out of.
type folder string

func (f folder) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	return os.OpenInRoot(string(f), name)
}

var inURL = regexp.MustCompile(`\{\{\s*\.URL\s*\}\}/([^\s?|"']+)`)

// names tells whether entry.yaml names the file, or a folder/ that it is in: machines get nothing else of a plugin.
func (e *Entry) names(file string) bool {
	text := e.Script
	if e.Boot != nil {
		if file == e.Boot.Kernel || file == e.Shim || slices.ContainsFunc(e.Boot.Initrd, func(i Initrd) bool { return i.File == file }) {
			return true
		}
		text = e.Boot.Cmdline
	}
	return slices.ContainsFunc(inURL.FindAllStringSubmatch(text, -1), func(m []string) bool {
		return file == m[1] || strings.HasSuffix(m[1], "/") && strings.HasPrefix(file, m[1])
	})
}
