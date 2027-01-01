package server

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// bootEntry is a Linux in the boot menu of an ISO. Its files exist.
type bootEntry struct {
	title, label string
	kernel       string
	initrds      []string
	args         string
}

// menuFiles are where an ISO has its boot menu, the first with a Linux counts. loopback.cfg comes last:
// in the ISOs of Arch it expects the ISO as a file on a disk.
var menuFiles = []string{
	"boot/grub/grub.cfg", "boot/grub2/grub.cfg", "EFI/BOOT/grub.cfg", "EFI/debian/grub.cfg", "grub/grub.cfg",
	"isolinux/isolinux.cfg", "isolinux.cfg", "boot/isolinux/isolinux.cfg", "syslinux/syslinux.cfg", "boot/syslinux/syslinux.cfg",
	"arch/boot/syslinux/syslinux.cfg", "loader/entries", "boot/grub/loopback.cfg",
}

// The menus are files of strangers: more than this is not read.
const (
	maxMenuBytes   = 4 << 20 // for all files read and all variable values inserted, counted every time
	maxMenuDepth   = 8
	maxMenuEntries = 500
	maxMenuValue   = 8 << 10 // of a variable
	maxMenuInitrds = 32      // per entry: each one is unpacked to inspect it
)

// menuReader reads a boot menu file and those it includes.
type menuReader struct {
	fsys    fs.FS
	left    int64
	vars    map[string]string
	entries []*bootEntry
	def     string // the default as the menu says it: a title, a label or a number
}

// readBootMenu returns the entries of the boot menu that start a Linux, the default one first.
func readBootMenu(fsys fs.FS) ([]bootEntry, error) {
	left := int64(maxMenuBytes)
	for _, name := range menuFiles {
		name, st := findFile(fsys, name)
		if st == nil {
			continue
		}
		m := &menuReader{fsys: fsys, left: left, vars: map[string]string{}}
		switch {
		case st.IsDir():
			files, _ := fs.ReadDir(fsys, name)
			for _, f := range files {
				if strings.HasSuffix(f.Name(), ".conf") {
					m.systemdBoot(path.Join(name, f.Name()))
				}
			}
		case strings.Contains(path.Base(name), "linux"):
			m.syslinux(name, 0)
		default:
			m.grub(name, 0)
			m.def = m.vars["default"]
		}
		if left = m.left; left <= 0 {
			return nil, errors.New("its boot menu is too large")
		}
		if list := m.linuxes(); len(list) > 0 {
			return list, nil
		}
	}
	return nil, nil
}

// findFile returns the path of a file as the image has it, upper and lower case alike as in a boot
// loader, and nil for one that is not there. The path never leaves the image.
func findFile(fsys fs.FS, name string) (string, fs.FileInfo) {
	name = path.Clean("/" + name)[1:]
	if name == "" {
		return "", nil
	}
	if st, err := fs.Stat(fsys, name); err == nil {
		return name, st
	}
	at := "."
	for _, part := range strings.Split(name, "/") {
		files, _ := fs.ReadDir(fsys, at)
		i := slices.IndexFunc(files, func(f fs.DirEntry) bool { return strings.EqualFold(f.Name(), part) })
		if i < 0 {
			return "", nil
		}
		at = path.Join(at, files[i].Name())
	}
	st, err := fs.Stat(fsys, at)
	if err != nil {
		return "", nil
	}
	return at, st
}

// linuxes returns the entries whose files are there, the default first, those without an initrd (a memory
// test) last.
func (m *menuReader) linuxes() []bootEntry {
	var list []bootEntry
	pick := -1
	for n, e := range m.entries {
		ok := true
		file := func(name string) string {
			p, st := findFile(m.fsys, name)
			ok = ok && st != nil && st.Mode().IsRegular()
			return p
		}
		if e.kernel == "" || len(e.initrds) > maxMenuInitrds {
			continue
		}
		e.kernel = file(e.kernel)
		for i := range e.initrds {
			e.initrds[i] = file(e.initrds[i])
		}
		if ext := strings.ToLower(path.Ext(e.kernel)); !ok || ext == ".c32" || ext == ".efi" {
			continue
		}
		if m.def != "" && pick < 0 && (m.def == e.label || m.def == e.title || m.def == strconv.Itoa(n)) {
			pick = len(list)
		}
		list = append(list, *e)
	}
	if pick > 0 {
		e := list[pick]
		list = slices.Insert(slices.Delete(list, pick, pick+1), 0, e)
	}
	slices.SortStableFunc(list, func(a, b bootEntry) int { return cmp.Compare(min(len(b.initrds), 1), min(len(a.initrds), 1)) })
	return list
}

func (m *menuReader) lines(name string) []string {
	f, err := m.fsys.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, max(m.left, 0)))
	m.left -= int64(len(b)) + 256 // an empty file counts, too
	return strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n")
}

func (m *menuReader) add(e *bootEntry) *bootEntry {
	if len(m.entries) < maxMenuEntries {
		m.entries = append(m.entries, e)
	}
	return e
}

var (
	grubDevice = regexp.MustCompile(`^\([^)]*\)`)
	isAFile    = regexp.MustCompile(`^(?:if|elif)\s+(?:\[|test)\s+(!\s+)?-[efds]\s+(\S+)`)
	grubSet    = regexp.MustCompile(`^(?:set\s+|export\s+)?([A-Za-z_]\w*)=`)
	grubVar    = regexp.MustCompile(`\$(?:\{(\w+)\}|(\w+))`)
)

// grub reads a grub.cfg. That is a program: of its conditions only "is there a file" is followed, of all
// others every branch counts. Loops and functions are not run.
func (m *menuReader) grub(name string, depth int) {
	type cond struct{ skip, done bool } // done: a branch before was the right one
	var conds []cond
	var cur *bootEntry
	text := strings.Join(m.lines(name), "\n")
	for _, line := range strings.Split(strings.ReplaceAll(text, "\\\n", " "), "\n") {
		for _, words := range m.grubWords(strings.TrimSpace(line)) {
			for slices.Contains([]string{"then", "else", "{"}, words[0]) && len(words) > 1 { // "else set a=b" is two commands
				if words[0] == "else" && len(conds) > 0 {
					conds[len(conds)-1].skip = conds[len(conds)-1].done
				}
				words = words[1:]
			}
			cmd := words[0]
			switch cmd {
			case "if", "elif":
				if cmd == "if" {
					conds = append(conds, cond{})
				} else if len(conds) == 0 {
					continue
				}
				c := &conds[len(conds)-1]
				c.skip = c.done
				if f := isAFile.FindStringSubmatch(strings.Join(words, " ")); f != nil && !c.done {
					_, st := m.file(f[2])
					c.done = (st != nil) != (f[1] != "")
					c.skip = !c.done
				}
			case "else":
				if len(conds) > 0 {
					conds[len(conds)-1].skip = conds[len(conds)-1].done
				}
			case "fi":
				conds = conds[:max(0, len(conds)-1)]
			}
			if slices.ContainsFunc(conds, func(c cond) bool { return c.skip }) {
				continue
			}
			switch {
			case cmd == "menuentry" && len(words) > 1:
				cur = m.add(&bootEntry{title: grubTitle(words[1:])})
			case cmd == "submenu", cmd == "}":
				cur = nil
			case grubSet.MatchString(cmd) || cmd == "set" && len(words) > 1:
				k, v, ok := strings.Cut(words[min(1, len(words)-1)], "=")
				if ok && len(v) <= maxMenuValue && len(m.vars) < 1000 {
					m.vars[k] = v
				}
			case (cmd == "source" || cmd == "configfile" || cmd == ".") && len(words) > 1 && depth < maxMenuDepth && (cur == nil || cur.kernel == ""):
				if p, st := m.file(words[1]); st != nil && st.Mode().IsRegular() && m.left > 0 {
					m.grub(p, depth+1)
				}
			case strings.HasPrefix(cmd, "linux") && cur != nil && cur.kernel == "" && len(words) > 1:
				cur.kernel, cur.args = grubDevice.ReplaceAllString(words[1], ""), joinArgs(words[2:])
			case strings.HasPrefix(cmd, "initrd") && cur != nil && cur.initrds == nil:
				for _, w := range words[1:] {
					cur.initrds = append(cur.initrds, grubDevice.ReplaceAllString(w, ""))
				}
			}
		}
	}
}

// grubTitle is the first word that is no option: --hotkey=r, or --class NAME.
func grubTitle(words []string) string {
	for i := 0; i < len(words); i++ {
		if !strings.HasPrefix(words[i], "--") {
			return words[i]
		}
		if !strings.Contains(words[i], "=") && words[i] != "--unrestricted" {
			i++
		}
	}
	return ""
}

func (m *menuReader) file(name string) (string, fs.FileInfo) {
	return findFile(m.fsys, grubDevice.ReplaceAllString(name, ""))
}

// grubWords splits a line into commands and those into words, as GRUB does: quotes hold a word
// together, and variables are replaced but between single quotes. One without a value is empty.
func (m *menuReader) grubWords(line string) (cmds [][]string) {
	var words []string
	var w strings.Builder
	in, quote := false, byte(0) // in a word, between quotes
	word := func() {
		if in {
			words = append(words, w.String())
		}
		w.Reset()
		in = false
	}
	command := func() {
		word()
		if len(words) > 0 {
			cmds = append(cmds, words)
		}
		words = nil
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote == '\'' && c != '\'':
			w.WriteByte(c)
		case c == '\\' && i+1 < len(line):
			i++
			w.WriteByte(line[i])
			in = true
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && (c == '\'' || c == '"'):
			quote, in = c, true
		case c == '$':
			v := grubVar.FindStringSubmatchIndex(line[i:])
			if v == nil || v[0] != 0 {
				w.WriteByte(c)
				in = true
				continue
			}
			name := strings.Trim(line[i+1:i+v[1]], "{}")
			i += v[1] - 1
			value := m.vars[name]
			if m.left -= int64(len(value)); m.left < 0 || w.Len()+len(value) > maxMenuValue {
				continue
			}
			if quote != 0 {
				w.WriteString(value)
				continue
			}
			for n, part := range strings.Split(value, " ") { // "$opts" is one word, $opts are several
				if n > 0 {
					word()
				}
				w.WriteString(part)
				in = in || part != ""
			}
		case quote == 0 && (c == ' ' || c == '\t'):
			word()
		case quote == 0 && c == ';':
			command()
		case quote == 0 && c == '#' && !in:
			command()
			return cmds
		default:
			w.WriteByte(c)
			in = true
		}
	}
	command()
	return cmds
}

// joinArgs writes words as a kernel command line: one with a space gets quotes.
func joinArgs(words []string) string {
	var out []string
	for _, w := range words {
		if strings.Contains(w, " ") {
			if k, v, ok := strings.Cut(w, "="); ok && !strings.Contains(k, " ") {
				w = k + `="` + strings.ReplaceAll(v, `"`, "") + `"`
			} else {
				w = `"` + strings.ReplaceAll(w, `"`, "") + `"`
			}
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

// syslinux reads a menu of ISOLINUX or SYSLINUX.
func (m *menuReader) syslinux(name string, depth int) {
	var cur *bootEntry
	rel := func(p string) string {
		if path.IsAbs(p) {
			return p
		}
		return path.Join(path.Dir(name), p)
	}
	initrds := func(list string) (out []string) {
		for i := range strings.SplitSeq(list, ",") {
			if out = append(out, rel(i)); len(out) > maxMenuInitrds {
				break // linuxes skips this entry
			}
		}
		return out
	}
	for _, line := range m.lines(name) {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		key, rest := strings.ToLower(f[0]), strings.TrimSpace(strings.TrimSpace(line)[len(f[0]):])
		if key == "menu" {
			switch strings.ToLower(f[1]) {
			case "include":
				key, f = "include", f[1:]
			case "default":
				if cur != nil {
					m.def = cur.label
				}
			case "label":
				if cur != nil {
					cur.title = strings.ReplaceAll(strings.Join(f[2:], " "), "^", "")
				}
			}
		}
		switch {
		case (key == "include" || key == "config") && len(f) > 1:
			if p, st := findFile(m.fsys, rel(f[1])); st != nil && st.Mode().IsRegular() && depth < maxMenuDepth && m.left > 0 {
				m.syslinux(p, depth+1)
			}
		case key == "default":
			m.def = rest
		case key == "label":
			cur = m.add(&bootEntry{title: rest, label: rest})
		case cur == nil:
		case key == "kernel" || key == "linux":
			cur.kernel = rel(f[1])
		case key == "initrd":
			cur.initrds = initrds(rest)
		case key == "append":
			var args []string
			for _, w := range f[1:] {
				if list, ok := strings.CutPrefix(w, "initrd="); ok {
					cur.initrds = initrds(list)
				} else {
					args = append(args, w)
				}
			}
			cur.args = strings.Join(args, " ")
		}
	}
}

// systemdBoot reads an entry of systemd-boot.
func (m *menuReader) systemdBoot(name string) {
	e := m.add(&bootEntry{title: name})
	for _, line := range m.lines(name) {
		key, v, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch v = strings.TrimSpace(v); key {
		case "title":
			e.title = v
		case "linux":
			e.kernel = v
		case "initrd":
			e.initrds = append(e.initrds, v)
		case "options":
			e.args = strings.TrimSpace(e.args + " " + v)
		}
	}
}
