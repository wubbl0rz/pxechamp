package server

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/dop251/goja"
	"go.yaml.in/yaml/v3"
)

// Entry is one item of the boot menu: entry.yaml plus resolve.js of entries/ID/.
type Entry struct {
	ID       string   `yaml:"-"`
	Name     string   `yaml:"name"`
	Sort     string   `yaml:"sort"` // its place in the category, when not by name
	Category string   `yaml:"category"`
	Tags     []string `yaml:"tags"` // the system and what it is for, some of the list tags
	Arch     []string `yaml:"arch"`
	Always   bool     `yaml:"always"` // nobody can turn it off
	Extract  []string `yaml:"extract"`
	// Rename gives files of the archive (a pattern) another name, before extract picks them.
	Rename map[string]string `yaml:"rename"`
	// KeepDownload is the name under which the download stays next to the extracted files.
	KeepDownload string `yaml:"keep_download"`
	// Cut is the folder at the end of the kept ISO from which on clients need nothing, see casper.go.
	Cut string `yaml:"cut"`
	// Uses is the ID of the entry whose files this one boots. They are downloaded and kept while
	// one of the two is on (userOf). {{.URL}} serves the files of both, those in entries/ID/ first.
	Uses string `yaml:"uses"`
	// Variants is set when each download is a boot variant of its own (resolve.js names it), to
	// pick in a submenu: "Linux" there makes the variant 6.18 "Linux 6.18". The files of a
	// variant are in a folder of its name; extract, boot and {{.URL}} mean that folder.
	Variants string `yaml:"variants"`
	// Options are more ways to boot the same files, by other kernel arguments. With a default the
	// image asks in a submenu, as with variants. Without one it starts as always, and the options
	// are on its page in the advanced view of the menu (the key t).
	Options []Option `yaml:"options"`
	Boot    *Boot    `yaml:"boot"`
	// Shim is the file of the download that lets the kernel start with Secure Boot on: the shim of
	// the distro that signed it (extract takes it by itself).
	Shim string `yaml:"shim"`
	// Modules is the name of the archive for the initramfs that packModules makes of the *.udeb of the download.
	Modules string `yaml:"modules"`
	// SecureBoot: starts with Secure Boot on without a shim, as Microsoft has signed what it
	// loads, or it loads nothing.
	SecureBoot bool   `yaml:"secure_boot"`
	Script     string `yaml:"script"`
	Windows    bool   `yaml:"windows"`  // sets Boot, see windows.go
	FreeBSD    bool   `yaml:"freebsd"`  // the download is an ISO that has to load itself, see freebsd.go
	TinkerOS   bool   `yaml:"tinkeros"` // the ISO gets the Doom that is downloaded with it, see tinkeros.go
	// Screen: whether the web UI can show the screen of the Linux it boots (linuxscreen.go): yes,
	// graphical (as a picture, picture.go, and always with windows) or no. Only what was seen says more than no.
	Screen string `yaml:"screen"`
	// ScreenArgs are kernel arguments that it needs for that.
	ScreenArgs string `yaml:"screen_args"`
	// ScreenNet: it has no network, or only after its first questions. Our program lends it one then.
	ScreenNet bool `yaml:"screen_net"`
	// CustomFiles: the files in DATA/custom/ID/ are loaded before the script runs, see custom.go.
	CustomFiles bool `yaml:"custom_files"`
	// ForbiddenArgs are parts of extra kernel arguments that this entry refuses, in lower case.
	ForbiddenArgs []string `yaml:"forbidden_args"`
	Size          int64    `yaml:"size"`      // of a big download in bytes, about; shown before it is turned on
	Note          string   `yaml:"note"`      // shown before it is turned on
	Languages     []string `yaml:"languages"` // to pick one of, resolve() gets it. en-us when nobody has
	language      string   // the picked one, and always that of a Windows in one more language (languages.go)
	of            string   // the ID of the Windows that this one is one more language of
	Login         string   `yaml:"login"` // of the system that starts, for the page of the machine
	Keys          []string `yaml:"keys"`  // files with OpenPGP keys of the maker, in entries/ID/ or entries/: for http.signed and sigUrl
	keys          openpgp.EntityList
	installed     string   // the version, for resolve()
	Resolve       string   `yaml:"-"` // the source of resolve.js, empty for entries without downloads
	system        *Option  // the only one of the entry it uses that it starts, see Option.Entry
	plugin        bool     // of the user, see plugins.go
	warning       string   // about a plugin that is in the menu all the same
	iso           *isoFile // the ISO in DATA/custom/isos that it boots, see isos.go
	dir           fs.FS    // entries/ID/
	shared        fs.FS    // entries/, with the scripts that several entries use
}

// Option is a name in the menu and the kernel arguments it adds.
type Option struct {
	Name    string `yaml:"name"`
	Args    string `yaml:"args"` // only the default may have none
	Default bool   `yaml:"default"`
	// File is the download it needs, of about Size bytes. Such options are systems: they are picked in
	// the web UI, at first none, and the image is in the menu when one is there. It asks for the system
	// itself: the kernel gets the args only when there is a single one. resolve() gets the names of
	// their files.
	File string `yaml:"file"`
	Size int64  `yaml:"size"`
	Page string `yaml:"page"` // where the new system goes on in the browser
	// Entry is the ID of an entry that uses this one and starts with this system alone: that one is turned on and
	// off instead of picking the system here.
	Entry string `yaml:"entry"`
}

// whole tells whether the system is a whole disk, which Quick install writes as it is, without questions about it.
func (o Option) whole() bool { return strings.HasSuffix(o.File, ".img.xz") }

// id is the name as a part of URLs and iPXE labels: "Rescue mode" is rescue-mode.
func (o Option) id() string {
	return strings.Trim(notID.ReplaceAllString(strings.ToLower(o.Name), "-"), "-")
}

// Boot says which files of the entry iPXE loads.
type Boot struct {
	Kernel  string   `yaml:"kernel"`
	Initrd  []Initrd `yaml:"initrd"`
	Cmdline string   `yaml:"cmdline"`
}

// Initrd is a file of the entry for the kernel: a plain name ("boot/initrd.img") or
// {file: proxmox.iso, as: /proxmox.iso}, which iPXE puts at that path into the initramfs, with
// mode (octal) when set.
type Initrd struct {
	File string `yaml:"file"`
	As   string `yaml:"as"`
	Mode string `yaml:"mode"`
}

func (i *Initrd) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		return n.Decode(&i.File)
	}
	type plain Initrd
	return n.Decode((*plain)(i))
}

// categories in menu order; entries without a category come first.
var categories = []string{"install", "rescue", "security", "tools"}

// tags are all there are, in the order they are shown in.
var tags = []string{"linux", "bsd", "windows", "desktop", "server", "live"}

var (
	validOptionName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 .,()+-]*$`)
	notID           = regexp.MustCompile(`[^a-z0-9]+`)
)

// loadEntries reads the entries of dir, or the embedded ones when dir is empty. local is always
// there: it boots when nobody picks.
func loadEntries(dir string) ([]*Entry, error) {
	var fsys fs.FS = os.DirFS(dir)
	if dir == "" {
		fsys, _ = fs.Sub(embeddedFiles, "entries")
	}
	dirs, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	var entries []*Entry
	for _, d := range dirs {
		if !d.IsDir() || dir == "" && !isKept(d.Name()) {
			continue
		}
		e, err := loadEntry(mustSub(fsys, d.Name()), fsys, d.Name())
		if err != nil {
			return nil, fmt.Errorf("image %s: %w", d.Name(), err)
		}
		entries = append(entries, e)
	}
	if !slices.ContainsFunc(entries, func(e *Entry) bool { return e.ID == "local" }) {
		local, err := builtInEntry("local")
		if err != nil {
			return nil, err
		}
		entries = append(entries, local)
	}
	for _, e := range entries {
		if e.Uses != "" && !slices.ContainsFunc(entries, func(o *Entry) bool { return o.ID == e.Uses && o.Resolve != "" }) {
			return nil, fmt.Errorf("image %s: uses %s, which is no image with a resolve.js", e.ID, e.Uses)
		}
		for i, o := range e.Options {
			if o.Entry == "" {
				continue
			}
			alone := slices.IndexFunc(entries, func(a *Entry) bool { return a.ID == o.Entry && a.Uses == e.ID })
			if alone < 0 || o.File == "" {
				return nil, fmt.Errorf("image %s: option %s: %s is no image that uses this one, or there is no file", e.ID, o.Name, o.Entry)
			}
			entries[alone].system = &e.Options[i]
		}
	}
	return entries, nil
}

func builtInEntry(id string) (*Entry, error) {
	all := mustSub(embeddedFiles, "entries")
	dir, err := fs.Sub(all, id)
	if err != nil {
		return nil, err
	}
	return loadEntry(dir, all, id)
}

// loadEntry reads entry.yaml and resolve.js of dir. shared has the files that several entries use.
func loadEntry(dir, shared fs.FS, id string) (*Entry, error) {
	b, err := fs.ReadFile(dir, "entry.yaml")
	if err != nil {
		return nil, err
	}
	e := &Entry{ID: id, dir: dir, shared: shared}
	if js, err := fs.ReadFile(dir, "resolve.js"); err == nil {
		e.Resolve = string(js)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := e.load(b); err != nil {
		return nil, yamlFault(b, err)
	}
	if _, err := goja.Compile("resolve.js", e.Resolve, false); err != nil {
		return nil, jsFault(err)
	}
	return e, nil
}

var (
	yamlLine = regexp.MustCompile(`^(?:yaml: )?line (\d+): `)
	jsLine   = regexp.MustCompile(`^SyntaxError: resolve\.js: Line (\d+):\d+ `)
	goType   = regexp.MustCompile(` in type server\.\w+| into server\.\w+`)
)

// yamlFault puts the place in front of what is wrong with entry.yaml: "entry.yaml:3: ...". Errors of ours start
// with the field that they are about.
func yamlFault(b []byte, err error) error {
	var list *yaml.TypeError
	if errors.As(err, &list) {
		var all []string
		for _, text := range list.Errors {
			all = append(all, yamlLine.ReplaceAllString(goType.ReplaceAllString(text, ""), "entry.yaml:$1: "))
		}
		return errors.New(strings.Join(all, "\n"))
	}
	if yamlLine.MatchString(err.Error()) {
		return errors.New(yamlLine.ReplaceAllString(err.Error(), "entry.yaml:$1: "))
	}
	var doc yaml.Node
	yaml.Unmarshal(b, &doc)
	word, _, _ := strings.Cut(err.Error(), " ")
	if line := lineOf(&doc, strings.TrimSuffix(word, ":")); line > 0 {
		return fmt.Errorf("entry.yaml:%d: %w", line, err)
	}
	return fmt.Errorf("entry.yaml: %w", err)
}

// lineOf finds the line of a field, 0 = it is not there.
func lineOf(n *yaml.Node, field string) int {
	for i, c := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 && (c.Value == field || c.Value == field+"s") {
			return c.Line
		}
		if line := lineOf(c, field); line > 0 {
			return line
		}
	}
	return 0
}

func jsFault(err error) error {
	return errors.New(jsLine.ReplaceAllString(err.Error(), "resolve.js:$1: "))
}

func (e *Entry) load(b []byte) error {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(e); err != nil {
		return err
	}
	for _, name := range e.Keys {
		b, err := fs.ReadFile(e.dir, name)
		if err != nil {
			b, err = fs.ReadFile(e.shared, name)
		}
		if err != nil {
			return fmt.Errorf("keys: no file %s", name)
		}
		keys, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(b))
		if err != nil {
			return fmt.Errorf("keys: %s: %w", name, err)
		}
		e.keys = append(e.keys, keys...)
	}
	if e.Windows {
		e.Boot, e.SecureBoot, e.Screen = windowsBoot, true, cmp.Or(e.Screen, "graphical") // wimboot has a signature of Microsoft
	}
	switch {
	case e.Name == "":
		return fmt.Errorf("no name")
	case !slices.Contains([]string{"", "yes", "graphical", "no"}, e.Screen) || e.Screen != "" && e.Screen != "no" && e.Boot == nil:
		return fmt.Errorf("screen is yes, graphical or no, and only a Linux or Windows Setup can show it")
	case e.Category != "" && !slices.Contains(categories, e.Category):
		return fmt.Errorf("category %q is none of %s", e.Category, strings.Join(categories, ", "))
	case slices.ContainsFunc(e.Tags, func(t string) bool { return !slices.Contains(tags, t) }):
		return fmt.Errorf("tags %q: only %s", e.Tags, strings.Join(tags, ", "))
	case (e.Boot == nil) == (e.Script == ""):
		return fmt.Errorf("needs either boot or script")
	case e.Boot != nil && e.Resolve != "" && e.Uses != "":
		return fmt.Errorf("uses is for an image without a resolve.js")
	case e.Variants != "" && (e.Boot == nil || len(e.Extract) == 0 || e.KeepDownload != ""):
		return fmt.Errorf("variants needs boot and extract, without keep_download")
	case e.KeepDownload != "" && (len(e.Extract) == 0 || e.KeepDownload != path.Base(e.KeepDownload)):
		return fmt.Errorf("keep_download needs extract and a plain file name")
	case e.Shim != "" && (e.Boot == nil || !e.downloads() && e.ownFile(e.Shim) == nil || e.Variants != "" || strings.ContainsAny(e.Shim, " \t")):
		return fmt.Errorf("shim needs boot, and is in the download or beside entry.yaml, without variants and spaces")
	case e.Cut != "" && e.KeepDownload == "":
		return fmt.Errorf("cut needs keep_download")
	}
	if e.Boot != nil && !e.downloads() {
		for _, f := range append([]Initrd{{File: e.Boot.Kernel}}, e.Boot.Initrd...) {
			if e.ownFile(f.File) == nil {
				return fmt.Errorf("boot has the file %q, which is not beside entry.yaml, and no resolve.js downloads it", f.File)
			}
		}
	}
	if e.Shim != "" && len(e.Extract) > 0 && e.ownFile(e.Shim) == nil {
		e.Extract = append(e.Extract, e.Shim)
	}
	slices.SortFunc(e.Tags, func(a, b string) int { return slices.Index(tags, a) - slices.Index(tags, b) })
	if err := e.checkOptions(); err != nil {
		return err
	}
	for _, i := range e.bootInitrds() {
		if i.File == "" || strings.ContainsAny(i.File+i.As, " \t") || (i.As != "" && !strings.HasPrefix(i.As, "/") && !e.Windows) {
			return fmt.Errorf("initrd %+v: want a file and an absolute path in as, no spaces", i)
		}
	}
	for _, a := range e.Arch {
		if a != "bios" && a != "efi" {
			return fmt.Errorf("arch %q is neither bios nor efi", a)
		}
	}
	// Parse the templates now, so a broken one fails at load and not in the menu.
	if _, err := e.ipxe("", ""); err != nil {
		return err
	}
	return nil
}

func (e *Entry) checkOptions() error {
	if len(e.Options) > 0 && (e.Variants != "" || e.Boot == nil || e.Windows) {
		return fmt.Errorf("options needs boot, without variants")
	}
	seen, defaults := map[string]bool{}, 0
	for _, o := range e.Options {
		if !validOptionName.MatchString(o.Name) || (o.Args == "" && !o.Default) || seen[o.id()] {
			return fmt.Errorf("option %q: want a name of its own (letters, digits and .,()+-), and args unless it is the default", o.Name)
		}
		if err := checkArgs(o.Args); err != nil {
			return fmt.Errorf("option %q: %w", o.Name, err)
		}
		seen[o.id()] = true
		if o.Default {
			defaults++
		}
	}
	if defaults > 1 {
		return fmt.Errorf("options has %d defaults, want one or none", defaults)
	}
	return nil
}

// afterScript: an EFI program can end. Then the menu starts anew, as the program may have left the screen in
// text mode. Without this iPXE would go on with the next image in the menu.
const afterScript = "imgfree\nchain --replace --autofree --timeout 10000 ${server}/boot.ipxe${own} || goto menu\n"

// ipxe returns the iPXE lines that boot the entry from url (where its files are served),
// with args appended to the kernel command line. A download without progress for a minute
// fails, so that a dead connection ends in the menu and not in a client that waits forever.
func (e *Entry) ipxe(url, args string) (string, error) {
	text := strings.TrimSpace(e.Script) + "\n" + afterScript
	if e.Boot != nil {
		watch, end, net := " ", "", ""
		if e.ScreenNet {
			net = "&net=${netX/ip}/${netX/netmask}/${netX/gateway}/${netX/51:uint32}" // 51: how long the address is lent
		}
		if !e.Windows { // the last one of a kind wins; before args: installers keep what follows a --- there
			watch = " ${watchargs} "
			// without the program the image starts all the same
			end = "iseq ${watch} ${} || initrd --timeout 10000 ${server}/client/watcher?mac=${netX/mac}" + net + " ||\n"
		}
		if e.Windows {
			end = "iseq ${watch} ${} || initrd --timeout 10000 --name " + winScreen + " ${server}/client/watcher?mac=${netX/mac}&windows " + winScreen + " ||\n" // UEFI takes the name, BIOS the argument
		}
		text = "kernel --timeout 60000 {{.URL}}/" + e.Boot.Kernel + " " + strings.TrimSpace(e.Boot.Cmdline+watch+args) + " || goto failed\n"
		for _, i := range e.Boot.Initrd {
			if i.Mode != "" {
				i.As += " mode=" + i.Mode
			}
			text += strings.TrimSpace("initrd --timeout 60000 {{.URL}}/"+i.File+" "+i.As) + " || goto failed\n"
		}
		text += end
		if e.Shim != "" { // loaded only when the firmware refuses the kernel; an old foreign iPXE has no such command
			text += "shim --timeout 60000 {{.URL}}/" + e.Shim + " ||\n"
		}
		text += "boot || goto failed\n"
	}
	field := "script"
	if e.Boot != nil {
		field = "boot"
	}
	t, err := template.New(field).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", fmt.Errorf("%s: %w", field, err)
	}
	var b strings.Builder
	if err := t.Execute(&b, map[string]string{"URL": url}); err != nil {
		return "", fmt.Errorf("%s: %w", field, err)
	}
	return strings.TrimSpace(b.String()) + "\n", nil
}

// signed tells whether e starts with Secure Boot on. An image from before its shim does not.
func (e *Entry) signed(data string) bool {
	if e.iso != nil {
		return e.Shim != "" || e.Windows
	}
	if e.Shim == "" {
		return e.SecureBoot
	}
	return e.has(data, e.Shim)
}

// has tells whether the file is in the installed version or beside entry.yaml.
func (e *Entry) has(data, name string) bool {
	_, err := os.Stat(filepath.Join(data, "entries", e.files(), "current", name))
	return err == nil || e.ownFile(name) != nil
}

// whole tells whether the installed version has what entry.yaml names besides the files of the maker. One from
// before that lacks it.
func (e *Entry) whole(data string) bool {
	return e.iso != nil || !slices.ContainsFunc([]string{e.Shim, e.Modules}, func(name string) bool {
		return name != "" && !e.has(data, name)
	})
}

// takesArgs: it boots a Linux kernel. Extra arguments for a small Linux that installs one of its systems
// would never reach that.
func (e *Entry) takesArgs() bool {
	return e.Boot != nil && !e.Windows && !e.systems() && e.system == nil
}

// checkArgs is checkArgs of api.go plus what this entry refuses.
func (e *Entry) checkArgs(args string) error {
	for _, w := range strings.Fields(args) {
		if slices.ContainsFunc(e.ForbiddenArgs, func(f string) bool { return strings.Contains(strings.ToLower(w), f) }) {
			return fmt.Errorf("%s refuses the kernel argument %s: with it, disks could be erased with nobody at the machine", e.Name, strings.ReplaceAll(w, `"`, ""))
		}
	}
	return checkArgs(args)
}

// ownFile returns where the file is when it is a script for the initramfs in entries/ID/, or one
// of its boot files in entries/, else nil. It is served like the downloaded ones, of a plugin only
// what entry.yaml names.
func (e *Entry) ownFile(name string) fs.FS {
	dirs := []fs.FS{e.dir}
	if e.plugin && !e.names(name) {
		return nil
	}
	if slices.ContainsFunc(e.bootInitrds(), func(i Initrd) bool { return i.File == name }) {
		dirs = append(dirs, e.shared)
	}
	for _, dir := range dirs {
		if dir == nil {
			continue
		}
		if st, err := fs.Stat(dir, name); err == nil && !st.IsDir() {
			return dir
		}
	}
	return nil
}

func (e *Entry) bootInitrds() []Initrd {
	if e.Boot == nil {
		return nil
	}
	return e.Boot.Initrd
}

// variants returns the installed boot variants of e, the newest first.
func (e *Entry) variants(data string) []string {
	if e.Variants == "" {
		return nil
	}
	var names []string
	dirs, _ := os.ReadDir(filepath.Join(data, "entries", e.ID, "current"))
	for _, d := range dirs {
		names = append(names, d.Name())
	}
	names = semverSort(names)
	slices.Reverse(names)
	return names
}

// choice is one way to start an entry, an installed variant or an option: ID/id in the menu.
type choice struct {
	id, name string
	args     string // the kernel arguments it adds
	dir      string // the folder of its files in that of the entry, "" or "/NAME"
	of       *Entry // that entry, see allChoices
}

// systems tells whether e has options with a file, to pick in the web UI.
func (e *Entry) systems() bool {
	return slices.ContainsFunc(e.Options, func(o Option) bool { return o.File != "" })
}

// picked returns the options of e without the systems that are not in ids.
func (e *Entry) picked(ids string) []Option {
	return slices.DeleteFunc(slices.Clone(e.Options), func(o Option) bool {
		return o.File != "" && !slices.Contains(strings.Fields(ids), o.id())
	})
}

// ready returns the systems of e that are picked and downloaded, without those with an entry of their own.
func (e *Entry) ready(data, picked string) []Option {
	return slices.DeleteFunc(e.picked(picked), func(o Option) bool {
		_, err := os.Stat(filepath.Join(data, "entries", e.ID, "current", o.File))
		return o.File == "" || o.Entry != "" || err != nil
	})
}

// wanted tells whether e needs its files: it is on, and one of its systems is picked if it has some.
func (e *Entry) wanted(st entryState) bool {
	return st.Enabled && (!e.systems() || slices.ContainsFunc(e.picked(st.Picked), func(o Option) bool { return o.File != "" && o.Entry == "" }))
}

// choices returns the ways to start e in menu order, and the index of the default. That is -1
// when e does not ask: they are in the advanced view. Systems are no choices.
func (e *Entry) choices(data string) (list []choice, def int) {
	for _, v := range e.variants(data) {
		list = append(list, choice{id: v, name: e.Variants + " " + v, dir: "/" + v})
	}
	if e.unattends() {
		return []choice{{id: "setup", name: "Setup"}, {id: unattended, name: "Unattended", dir: "/" + unattended}}, 0
	}
	if len(e.Options) == 0 || e.systems() {
		return list, 0
	}
	def = -1
	for _, o := range e.Options {
		if o.Default {
			def = len(list)
		}
		list = append(list, choice{id: o.id(), name: o.Name, args: o.Args})
	}
	return list, def
}

// unattends tells whether e is a Windows whose setup also runs without somebody at the machine.
func (e *Entry) unattends() bool {
	return e.Windows && !e.plugin && (e.iso == nil || e.iso.info.Windows.Unattended)
}

// files is the ID of the entry whose files e boots: its own, or those it uses.
func (e *Entry) files() string { return cmp.Or(e.Uses, e.ID) }

// missing tells whether its files are not there yet.
func (e *Entry) missing(data string) bool {
	return e.downloads() && installed(data, e.files()) == "" || e.system != nil && !e.has(data, e.system.File)
}

// downloads tells whether e boots files that are downloaded, its own or those it uses.
func (e *Entry) downloads() bool { return e.Resolve != "" || e.Uses != "" }

// userOf returns the entry that the files of id are kept for: one that is on and wants them,
// id itself first. nil: nobody needs them, so they are neither downloaded nor kept.
func userOf(entries []*Entry, states map[string]entryState, id string) *Entry {
	var user *Entry
	for _, e := range entries {
		if e.files() == id && e.wanted(states[e.ID]) && (user == nil || e.ID == id) {
			user = e
		}
	}
	return user
}

// cmdlineFile, next to the files of a version, has the kernel arguments that its resolve.js returned.
const cmdlineFile = "cmdline"

// installed returns the version that DATA/entries/ID/current points to, or "".
func installed(data, id string) string {
	v, err := os.Readlink(filepath.Join(data, "entries", id, "current"))
	if err != nil {
		return ""
	}
	if st, err := os.Stat(filepath.Join(data, "entries", id, v)); err != nil || !st.IsDir() {
		return ""
	}
	return v
}

// selectEntries returns the entries named in ids, all of them when ids is empty.
func selectEntries(all []*Entry, ids []string) ([]*Entry, error) {
	if len(ids) == 0 {
		return all, nil
	}
	var sel []*Entry
	for _, id := range ids {
		i := slices.IndexFunc(all, func(e *Entry) bool { return e.ID == id })
		if i < 0 {
			return nil, fmt.Errorf("no image %q\n  pxechamp help --guide · the page Images lists them", id)
		}
		sel = append(sel, all[i])
	}
	return sel, nil
}
