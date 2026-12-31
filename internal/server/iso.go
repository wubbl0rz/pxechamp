package server

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"debug/pe"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/wubbl0rz/pxechamp/internal/isofs"
)

// An ISO that somebody drops in (DATA/custom/isos) starts without a recipe of its own: its boot menu says what
// kernel, initrds and arguments it has (isomenu.go), and one of the rules below swaps the arguments
// that name the medium for some that load it over HTTP. The files are served from inside the ISO.

// isoMedium is the name under which the whole ISO is served, next to the files in it.
const isoMedium = "medium.iso"

// isoRule is how the systems of one family load themselves over HTTP.
type isoRule struct {
	name string
	why  string
	// recognized by a kernel argument ("boot=live", or "inst.stage2=" with any value) and a file, those that are set
	arg, file string
	with      string   // what its initramfs has to have, a regular expression for a path in it
	drop      []string // arguments that name the medium
	add       string   // {{.URL}} is where the files of the ISO are, FILE what load found
	initrd    []Initrd
	folder    [2]string // the files in this folder go into that folder of the initramfs, which it makes
	load      []string  // what the client loads into RAM: the first of these patterns that is there, isoMedium is all
	times     float64   // RAM it needs: so many times that ...
	plus      float64   // ... and so many GB
	iPXE      bool      // iPXE loads the system, the initramfs needs no network driver
	hidden    bool      // no screen in the web UI
	no        string    // it can not start, and why
	warn      string    // to know before one starts it
}

// isoRules in order: the first that fits.
var isoRules = []isoRule{
	{name: "truenas", why: "the installer needs a file next to the file system: the whole ISO goes into RAM, and to /cdrom",
		arg: "boot=live", file: "TrueNAS.update", with: `/9990-mount-http`, drop: []string{"toram"},
		add:  "fetch={{.URL}}/" + isoMedium + " systemd.mount-extra=/run/live/medium:/cdrom:none:bind,ro systemd.mask=mount-cd.service",
		load: []string{isoMedium}, times: 1, plus: 5},
	{name: "live-boot", why: "live-boot of Debian loads its file system from an address. With ip=dhcp Clonezilla and GParted find no network",
		arg: "boot=live", with: `/9990-mount-http`, drop: []string{"toram", "live-media", "live-media-path", "findiso", "bootfrom"},
		add:  "fetch={{.URL}}/FILE",
		load: []string{"live/filesystem.squashfs", "live/*.squashfs", "live/*/*.squashfs"}, times: 1.1, plus: 1.5},
	{name: "live-boot in RAM", why: "live-boot without network drivers (Tails): iPXE puts the whole ISO into the initramfs",
		arg: "boot=live", drop: []string{"toram", "live-media", "findiso", "bootfrom", "FSUUID"},
		add:    "live-media=/" + isoMedium + " live-media-offset=0 initramfs_options=size=75%",
		initrd: []Initrd{{File: isoMedium, As: "/" + isoMedium}},
		load:   []string{isoMedium}, times: 3, plus: 2, iPXE: true, hidden: true},
	{name: "archiso", why: "the initramfs of Arch loads its file system over HTTP. BOOTIF: with ip=dhcp alone it finds no card. iso-fetch: once into RAM, not twice",
		arg: "archisobasedir=", with: `^hooks/archiso_pxe_http$`, drop: []string{"archisolabel", "archisosearchuuid", "archisosearchfilename", "archisodevice", "img_dev", "img_loop", "copytoram", "checksum", "verify", "cms_verify"},
		add:    "ip=dhcp BOOTIF=01-${netX/mac:hexhyp} archiso_http_srv={{.URL}}/ pxechamp.fetch=FILE copytoram=n",
		initrd: []Initrd{{File: "iso-fetch", As: "/hooks/archiso_pxe_http", Mode: "755"}},
		load:   []string{"*/x86_64/airootfs.sfs", "*/x86_64/airootfs.erofs"}, times: 1.34, plus: 1},
	{name: "miso", why: "the same of Manjaro, with several file systems",
		arg: "misobasedir=", with: `^hooks/miso_pxe_http$`, drop: []string{"misolabel", "misodevice", "copytoram", "checksum", "verify"},
		add:    "ip=dhcp BOOTIF=01-${netX/mac:hexhyp} miso_http_srv={{.URL}}/ pxechamp.fetch=FILE",
		initrd: []Initrd{{File: "iso-fetch", As: "/hooks/miso_pxe_http", Mode: "755"}},
		load:   []string{"*/x86_64/*.sfs"}, times: 1.34, plus: 1},
	{name: "casper", why: "casper of Ubuntu loads the ISO only into half of the RAM: casper-fetch takes nearly all (casper.go)",
		file: "casper", with: `^scripts/casper-premount/20iso_scan$`, drop: []string{"iso-scan/filename", "uuid", "url", "--"},
		add:    "ip=dhcp fetch={{.URL}}/" + isoMedium + " fsck.mode=skip",
		initrd: []Initrd{{File: "casper-fetch", As: "/scripts/casper-premount/20iso_scan", Mode: "755"}},
		load:   []string{isoMedium}, times: 1, plus: 2},
	{name: "anaconda", why: "the installer of Fedora and Red Hat takes itself and the packages from an address",
		arg: "inst.stage2=", with: `parse-anaconda-net`, drop: []string{"inst.stage2", "inst.repo", "rd.live.check"},
		add:  "ip=dhcp inst.repo={{.URL}}/",
		load: []string{"images/install.img"}, times: 1.3, plus: 1.5},
	{name: "agama", why: "the installer of SUSE: as dracut-live, but its packages lie next to the file system",
		file: "install/repodata", with: `parse-livenet`, drop: []string{"iso-scan/filename", "root", "rd.live.check"},
		add:  "root=live:{{.URL}}/FILE ip=dhcp rd.neednet=1 inst.install_url={{.URL}}/install",
		load: []string{"LiveOS/squashfs.img"}, times: 1.3, plus: 2.5},
	{name: "dracut-live", why: "dracut loads the live system from an address",
		file: "LiveOS", with: `parse-livenet`, drop: []string{"iso-scan/filename", "root", "rd.live.check"},
		add:  "root=live:{{.URL}}/FILE ip=dhcp rd.neednet=1",
		load: []string{"LiveOS/squashfs.img", "LiveOS/*.img"}, times: 1.3, plus: 1.5},
	{name: "dracut in RAM", why: "dracut that was built without livenet (Void): iPXE puts the live system into the initramfs",
		file: "LiveOS", drop: []string{"iso-scan/filename", "root", "rd.live.check"},
		add:    "root=live:/squashfs.img",
		initrd: []Initrd{{File: "FILE", As: "/squashfs.img"}},
		load:   []string{"LiveOS/squashfs.img", "LiveOS/*.img"}, times: 3, plus: 1.5, iPXE: true},
	{name: "alpine", why: "Alpine loads its modules and its packages over HTTP",
		file: ".alpine-release", drop: []string{"alpine_dev"},
		add:  "ip=dhcp BOOTIF=01-${netX/mac:hexhyp} modloop={{.URL}}/FILE alpine_repo={{.URL}}/apks",
		load: []string{"boot/modloop-*"}, times: 1, plus: 1},
	{name: "proxmox", why: "the installer of Proxmox looks for its ISO in the initramfs, too. root: see entries/proxmox",
		file: ".pve-cd-id.txt", drop: []string{"root"},
		add:    "root=/dev/../proxmox.iso",
		initrd: []Initrd{{File: isoMedium, As: "/proxmox.iso"}},
		load:   []string{isoMedium}, times: 3, plus: 2, iPXE: true},
	{name: "coreos", why: "the live system of Fedora CoreOS loads its file system from an address",
		arg: "coreos.liveiso=", drop: []string{"coreos.liveiso"},
		add:  "coreos.live.rootfs_url={{.URL}}/FILE ip=dhcp rd.neednet=1",
		load: []string{"images/pxeboot/rootfs.img"}, times: 1.1, plus: 2,
		warn: "Nobody can log in without an Ignition config: add ignition.config.url=URL to its kernel arguments."},
	{name: "flatcar", why: "all of the system is in the initramfs", file: "flatcar/cpio.gz",
		load: []string{"flatcar/cpio.gz"}, times: 3, plus: 1.5, iPXE: true},
	{name: "tinycore", why: "the same. cde: the programs on the CD, like the desktop. In /tmp/builtin it takes them from the initramfs", file: "boot/core*.gz", drop: []string{"cde"},
		folder: [2]string{"cde", "/tmp/builtin"}, load: []string{"boot/core*.gz"}, times: 3, plus: 0.5, iPXE: true},
	{name: "debian-installer", why: "its initramfs looks for a CD only", file: "install.amd",
		no: "this installer needs a disk or a USB stick."},
	{name: "nixos", why: "it finds its medium by the label of a disk only", file: "nix-store.squashfs",
		no: "this system needs a disk or a USB stick."},
}

// isoMenus are the boot menus that are programs, which readBootMenu does not run.
var isoMenus = []struct {
	file string
	bootEntry
}{
	{"manjaro/x86_64", bootEntry{title: "Manjaro", kernel: "boot/vmlinuz-x86_64", initrds: []string{"boot/initramfs-x86_64.img"},
		args: "misobasedir=manjaro quiet systemd.show_status=1 splash driver=free nouveau.modeset=1 i915.modeset=1 radeon.modeset=1"}},
}

// isoSystems are the systems that an entry of ours has, too: it keeps itself current. The name, the
// category and the tags of the ISO come from there.
var isoSystems = []struct{ like, id string }{
	{`coreos`, ""}, // no Fedora to install
	{`ubuntu-server|ubuntu server`, "ubuntu-server"},
	{`\bubuntu[ -]\d`, "ubuntu-desktop"},
	{`linux ?mint`, "mint"},
	{`clonezilla`, "clonezilla"},
	{`gparted`, "gparted"},
	{`system-?rescue`, "systemrescue"},
	{`cachyos`, "cachyos"},
	{`endeavouros`, "endeavouros"},
	{`manjaro`, "manjaro"},
	{`artix`, "artix"},
	{`bazzite`, "bazzite"},
	{`slackware`, "slackware"},
	{`openbsd`, "openbsd"},
	{`void[ -](linux|live)`, "void"},
	{`nobara`, "nobara"},
	{`gentoo`, "gentoo"},
	{`kde neon|neon-user`, "kde-neon"},
	{`omarchy`, "omarchy"},
	{`arch ?linux`, "archlinux"},
	{`fedora`, "fedora"},
	{`rocky.*\b10\b`, "rockylinux-10"},
	{`rocky.*\b9\b`, "rockylinux-9"},
	{`rocky.*\b8\b`, "rockylinux-8"},
	{`almalinux.*\b10\b`, "almalinux-10"},
	{`almalinux.*\b9\b`, "almalinux-9"},
	{`almalinux.*\b8\b`, "almalinux-8"},
	{`truenas`, "truenas"},
	{`proxmox-ve|proxmox ve`, "proxmox"},
	{`proxmox.backup`, "proxmox-backup-server"},
	{`proxmox.mail`, "proxmox-mail-gateway"},
	{`proxmox.datacenter`, "proxmox-datacenter-manager"},
	{`tumbleweed`, "opensuse-tumbleweed"},
	{`\bleap\b`, "opensuse-leap"},
	{`\btails\b`, "tails"},
	{`\bkali\b`, "kali"},
	{`parrot`, "parrot"},
	{`nixos`, "nixos"},
	{`alpine`, "alpine"},
	{`grml`, "grml"},
	{`rescuezilla`, "rescuezilla"},
	{`opnsense`, "opnsense"},
	{`freebsd`, "freebsd"},
	{`freedos|fd\d+live`, "freedos"},
	{`memtest|mt86plus`, "memtest"},
	{`debian\b.*\b13\b`, "debian-trixie"},
	{`debian\b.*\b12\b`, "debian-bookworm"},
}

// isoInfo is what a look into an ISO says. Without Boot, CD and ESXi it can not start, Problem says why then.
type isoInfo struct {
	Name     string   `json:"name"`
	Rule     string   `json:"rule"`
	Boot     *Boot    `json:"boot"`
	CD       *isoCD   `json:"cd"`   // no rule fits: it starts like a CD
	ESXi     bool     `json:"esxi"` // see esxi.go
	Arch     []string `json:"arch"`
	Shim     string   `json:"shim"`
	RAM      int      `json:"ram"` // GB it needs, about
	Problem  string   `json:"problem"`
	Warnings []string `json:"warnings"`
	Same     string   `json:"same"` // the entry with the same system
	Hidden   bool     `json:"hidden"`
	Windows  *winInfo `json:"windows"` // see winiso.go
	Server   bool     `json:"server"`
	FreeBSD  bool     `json:"freebsd"`
	known    bool     // what is in it is known, so also that it does not start like a CD
}

// withoutWindows: a slim build can not start it.
func (info *isoInfo) withoutWindows() {
	info.Windows, info.known, info.Problem = nil, true, "Can't start this ISO: this build of PXEChamp has no Windows."
}

func (info *isoInfo) starts() bool {
	return info.Boot != nil || info.CD != nil || info.ESXi || info.Windows != nil || info.FreeBSD && info.Problem == ""
}

const (
	noNetwork = "Can't start over the network: "
	noLinux   = noNetwork + "there is no Linux in its boot menu."
	noARM     = "ARM is currently not supported."
	gb        = 1 << 30
)

var errARM = errors.New("it is for ARM computers")

// inspectISO looks into the ISO file f, which has that name.
func inspectISO(f *os.File, file string) (info isoInfo) {
	defer func() { // the file is of a stranger, and so many readers have a look at it
		if p := recover(); p != nil {
			slog.Error("iso", "file", file, "panic", p)
			info = isoInfo{Name: isoFileName(file), Problem: "This file can't be read as an ISO: it is broken."}
		}
	}()
	img, err := isofs.Open(f)
	if err != nil {
		return isoInfo{Name: isoFileName(file), Problem: "This file can't be read as an ISO: " + err.Error()}
	}
	st, err := f.Stat()
	if err != nil {
		return isoInfo{Name: isoFileName(file), Problem: err.Error()}
	}
	info.inspect(img, file, st.Size())
	if info.Boot != nil || info.known && !info.ESXi {
		return info
	}
	cd, _, err := readCD(f, st.Size())
	if info.ESXi {
		if err == nil && cd.BIOS != "" {
			info.CD, info.Arch = cd, []string{"bios", "efi"}
		}
		return info
	}
	if err == nil {
		info.CD, info.Arch, info.Problem = cd, cd.arch(), ""
	} else if errors.Is(err, errARM) {
		info.Problem = noARM
	} else if info.Problem == noLinux {
		info.Problem = noNetwork + err.Error() + "."
	}
	return info
}

// inspect looks into the image of an ISO file that has that name and size.
func (info *isoInfo) inspect(img fs.FS, file string, size int64) {
	if v, ok := readESXi(img); ok {
		info.Name, info.Rule, info.ESXi, info.known = strings.TrimSpace("VMware ESXi "+v), "esxi", true, true
		info.Arch, info.RAM = []string{"efi"}, 8 // the least that VMware names
		return
	}
	entries, err := readBootMenu(img)
	if err == nil && len(entries) == 0 {
		for _, m := range isoMenus {
			_, dir := findFile(img, m.file)
			if _, k := findFile(img, m.kernel); dir != nil && k != nil {
				entries = []bootEntry{m.bootEntry}
			}
		}
	}
	if n := slices.IndexFunc(entries, func(e bootEntry) bool { // one ISO for both can have ARM first
		_, err := readKernel(img, e.kernel)
		return !errors.Is(err, errARM)
	}); n > 0 {
		entries = entries[n:]
	}
	info.Name, info.Same = isoTitle(img, file, entries)
	switch {
	case err != nil:
		info.Problem = noNetwork + err.Error() + "."
	case exists(img, "sources/boot.wim"):
		info.inspectWindows(img, file)
		if slim {
			info.withoutWindows()
		}
	case exists(img, "x64/sources/boot.wim"):
		info.Problem, info.known = "Can't start this Windows: the ISO holds two, for 32 and 64 bits. Take one for 64 bits only.", true
	case exists(img, "boot/isoboot"): // FreeBSD and what is made of it; isos.look makes the file for it
		info.FreeBSD, info.known, info.Rule, info.Arch = true, true, "freebsd", []string{"bios", "efi"}
	case len(entries) == 0:
		info.Problem = noLinux
	default:
		info.boot(img, entries[0], size)
	}
}

func exists(fsys fs.FS, name string) bool {
	if strings.Contains(name, "*") {
		names, _ := fs.Glob(fsys, name)
		return len(names) > 0
	}
	_, st := findFile(fsys, name)
	return st != nil
}

// boot finds the rule for the entry e and sets how it starts.
func (info *isoInfo) boot(img fs.FS, e bootEntry, size int64) {
	k, err := readKernel(img, e.kernel)
	if errors.Is(err, errARM) { // some have a boot file for PCs, too (Fedora), but no system for them
		info.Problem, info.known = noARM, true
		return
	}
	if err != nil {
		info.Problem = noNetwork + err.Error() + "."
		return
	}
	info.Arch = k.arch
	var files []string
	var unread error
	for _, i := range e.initrds {
		names, err := initramfsOf(img, i)
		files, unread = append(files, names...), cmp.Or(unread, err)
	}
	found := func(like string) bool { return slices.ContainsFunc(files, regexp.MustCompile(like).MatchString) }
	has := func(like string) bool { return unread != nil || found(like) }
	why := "PXEChamp does not know how this system loads itself over the network."
	for _, r := range isoRules {
		if r.arg != "" && !slices.ContainsFunc(strings.Fields(e.args), func(w string) bool {
			return w == r.arg || strings.HasSuffix(r.arg, "=") && strings.HasPrefix(w, r.arg)
		}) || r.file != "" && !exists(img, r.file) {
			continue
		}
		info.known = true
		if r.no != "" {
			why = r.no
			break
		}
		load, bytes := r.find(img, size)
		if load == "" {
			why = "the file with its system is not where it is expected."
			continue
		}
		if !r.iPXE && !has(anyDriver) {
			why = "it has no network drivers."
			continue
		}
		if r.with != "" && !has(r.with) {
			why = "its start system (initramfs) can't load anything over the network."
			continue
		}
		fill := strings.NewReplacer("FILE", load).Replace
		args, err := isoArgs(e.args, r.drop)
		if err != nil {
			why = err.Error() + "."
			continue
		}
		add := fill(r.add)
		if k.old { // finds its initrd under UEFI only by this name of iPXE
			add += " initrd=initrd.magic"
		}
		b := &Boot{Kernel: e.kernel, Cmdline: strings.TrimSpace(add + " " + args)}
		for _, i := range e.initrds {
			b.Initrd = append(b.Initrd, Initrd{File: i})
		}
		for _, i := range r.initrd {
			i.File = fill(i.File)
			b.Initrd = append(b.Initrd, i)
		}
		more, size := r.folderFiles(img)
		b.Initrd, bytes = append(b.Initrd, more...), bytes+size
		if n := slices.IndexFunc(b.Initrd, func(i Initrd) bool { return !isoPath.MatchString(i.File) }); n >= 0 || !isoPath.MatchString(b.Kernel) || !isoPath.MatchString(load) {
			why = "its files have names that iPXE does not take."
			continue
		}
		info.Rule, info.Boot, info.Hidden = r.name, b, r.hidden || k.bits32
		info.RAM = max(2, int(float64(bytes)*r.times/gb+r.plus+0.99))
		info.Warnings = isoWarnings(r, unread, found)
		if r.warn != "" {
			info.Warnings = append(info.Warnings, r.warn)
		}
		if k.signed {
			info.Shim = findShim(img)
		}
		return
	}
	info.Problem = noNetwork + why
}

// anyDriver are drivers of network cards, also those of virtual machines.
const anyDriver = `(^|/)(virtio_net|e1000e?|igb|igc|r8169|tg3|vmxnet3|hv_netvsc)\.ko`

// isoWarnings says what is missing for common network cards.
func isoWarnings(r isoRule, unread error, found func(string) bool) []string {
	intel, realtek := found(`(^|/)(e1000e|igb|igc)\.ko`), found(`(^|/)r8169\.ko`)
	switch {
	case r.iPXE || intel && realtek:
		return nil
	case unread != nil: // some of it was read, perhaps
		return []string{"Whether it has drivers for your network card is not checked (" + unread.Error() + ")."}
	case !intel && !realtek:
		return []string{"Starts only in virtual machines: it has no drivers for common network cards."}
	case !intel:
		return []string{"It has no driver for network cards of Intel."}
	case !realtek:
		return []string{"It has no driver for network cards of Realtek."}
	}
	return nil
}

// find returns what the client loads, the files with a comma between them, and its size.
func (r isoRule) find(img fs.FS, size int64) (string, int64) {
	for _, p := range r.load {
		if p == isoMedium {
			return isoMedium, size
		}
		names, _ := fs.Glob(img, p)
		if len(names) == 0 {
			continue
		}
		if !strings.HasSuffix(p, "/*.sfs") { // only Manjaro has several
			names = names[:1]
		}
		var sum int64
		for _, n := range names {
			if st, err := fs.Stat(img, n); err == nil {
				sum += st.Size()
			}
		}
		return strings.Join(names, ","), sum
	}
	return "", 0
}

// folderFiles returns the files of folder for the initramfs, and their size.
func (r isoRule) folderFiles(img fs.FS) (files []Initrd, size int64) {
	from, to := r.folder[0], r.folder[1]
	if from == "" {
		return nil, 0
	}
	fs.WalkDir(img, from, func(name string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || strings.HasSuffix(name, ".md5.txt") {
			return nil
		}
		if st, err := d.Info(); err == nil {
			size += st.Size()
		}
		in := strings.TrimPrefix(name, from)
		files = append(files, Initrd{File: name, As: fmt.Sprintf("%s%s mkdir=%d", to, in, strings.Count(in, "/"))})
		return nil
	})
	return files, size
}

// isoPath are the names of files that go into the boot script as they are.
var isoPath = regexp.MustCompile(`^[A-Za-z0-9._+@=,~/-]+$`)

var argWord = regexp.MustCompile(`(?:[^\s"]|"[^"]*"?)+`)

// isoArgs returns the arguments of a menu without those named in drop. They are of a stranger and go
// into the boot script: what iPXE would take for more than a word is refused.
func isoArgs(args string, drop []string) (string, error) {
	var keep []string
	for _, w := range argWord.FindAllString(args, -1) {
		name, value, eq := strings.Cut(w, "=")
		if slices.Contains(append(drop, "initrd", "BOOT_IMAGE"), name) || eq && value == "" && (name == "findiso" || name == "iso-scan/filename") {
			continue
		}
		keep = append(keep, w)
	}
	args = strings.Join(keep, " ")
	if strings.Contains(args, "${") {
		return "", errors.New("the kernel arguments in its boot menu hold a variable")
	}
	return args, checkArgs(args)
}

type kernelInfo struct {
	arch   []string
	signed bool // for Secure Boot
	old    bool // before 5.8
	bits32 bool // our program for the screen is for 64 bits
}

// readKernel reads the header of a Linux kernel (Documentation/arch/x86/boot.rst).
func readKernel(img fs.FS, name string) (k kernelInfo, err error) {
	f, err := img.Open(name)
	if err != nil {
		return k, errors.New("its kernel can't be read")
	}
	defer f.Close()
	r, ok := f.(io.ReaderAt)
	h := make([]byte, 0x264)
	if !ok {
		return k, errors.New("its kernel can't be read")
	}
	if _, err := r.ReadAt(h, 0); err != nil {
		return k, errors.New("its kernel can't be read")
	}
	if z, err := gzip.NewReader(io.NewSectionReader(r, 0, 1<<40)); err == nil { // only ARM has it like this (Gentoo)
		h := make([]byte, 64)
		if io.ReadFull(z, h); string(h[56:60]) == "ARMd" {
			return k, errARM
		}
	}
	x86 := string(h[0x202:0x206]) == "HdrS"
	if p, err := pe.NewFile(io.NewSectionReader(r, 0, 1<<40)); err == nil {
		if p.Machine == pe.IMAGE_FILE_MACHINE_ARM64 {
			return k, errARM
		}
		if o, ok := p.OptionalHeader.(*pe.OptionalHeader64); ok && x86 && p.Machine == pe.IMAGE_FILE_MACHINE_AMD64 {
			k.arch = []string{"efi"}
			k.signed = o.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_SECURITY].Size > 0
		}
	}
	if !x86 {
		return k, errors.New("its kernel is not for PCs")
	}
	k.arch = append([]string{"bios"}, k.arch...)
	k.bits32 = le.Uint16(h[0x206:]) >= 0x20c && h[0x236]&1 == 0
	v := make([]byte, 32)
	if _, err := r.ReadAt(v, int64(le.Uint16(h[0x20e:]))+0x200); err == nil {
		major, rest, _ := strings.Cut(string(v), ".")
		minor, _, _ := strings.Cut(rest, ".")
		a, err := strconv.Atoi(major)
		b, err2 := strconv.Atoi(minor)
		k.old = err == nil && err2 == nil && (a < 5 || a == 5 && b < 8)
	}
	return k, nil
}

func initramfsOf(img fs.FS, name string) ([]string, error) {
	f, err := img.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return initramfsFiles(f)
}

// findShim returns the boot file for UEFI when it is a shim, which lets the signed kernel start.
func findShim(img fs.FS) string {
	name, st := findFile(img, "EFI/BOOT/BOOTX64.EFI")
	if st == nil || st.Size() > 4<<20 || !isoPath.MatchString(name) {
		return ""
	}
	b, err := fs.ReadFile(img, name)
	if err != nil || !bytes.Contains(b, []byte("\nshim,")) { // its SBAT
		return ""
	}
	return name
}

var (
	isoVersion = regexp.MustCompile(`\d+(?:\.\d+)+|\d{4,}|\b(?:[1-57-9]\d|6[0-35-9])\b`) // not the 64 of 64 bit
	isoDate    = regexp.MustCompile(` \d{4}-\d\d-\d\d.*`)
	isoArch    = regexp.MustCompile(`(?i)[-_. ]?(x86[-_]64|amd64|64-?bit|x64)\b`)
	notInName  = regexp.MustCompile(`[^A-Za-z0-9.,()+-]+`) // as validOptionName: it is a line of the boot menu
	treeName   = regexp.MustCompile(`(?m)^name\s*=\s*(.+)$`)
)

// cleanName makes a line of the boot menu of what a stranger wrote.
func cleanName(s string) string {
	s = strings.Trim(notInName.ReplaceAllString(s, " "), " .,-+")
	return strings.TrimSpace(s[:min(len(s), 60)])
}

func isoFileName(file string) string {
	s := isoArch.ReplaceAllString(strings.TrimSuffix(file, path.Ext(file)), "")
	return cmp.Or(cleanName(strings.NewReplacer("_", " ", "-", " ").Replace(s)), "ISO")
}

// isoTitle returns the name of the system in an ISO, and our entry for the same one.
func isoTitle(img fs.FS, file string, entries []bootEntry) (name, same string) {
	label, title := isofs.Label(img), ""
	if len(entries) > 0 {
		title = entries[0].title
	}
	head := func(name string) string {
		f, err := img.Open(name)
		if err != nil {
			return ""
		}
		defer f.Close()
		b, _ := io.ReadAll(io.LimitReader(f, 4096))
		return string(b)
	}
	disk, _, _ := strings.Cut(head(".disk/info"), "\n")
	if strings.Contains(disk, "Snapshot") { // a live system made with the tools of Debian
		disk = ""
	}
	disk, _, _ = strings.Cut(strings.NewReplacer("GNU/Linux ", "", "Official ", "").Replace(isoDate.ReplaceAllString(disk, "")), ` "`)
	if m := treeName.FindStringSubmatch(head(".treeinfo")); m != nil {
		name = cleanName(m[1])
	} else if len(disk) > 0 && disk[0] >= 'A' && disk[0] <= 'Z' && isoVersion.MatchString(disk) && !strings.Contains(disk, "=") {
		name = cleanName(disk)
	}
	all := strings.ToLower(strings.Join([]string{name, file, label, title}, " | "))
	for _, s := range isoSystems {
		if !regexp.MustCompile(s.like).MatchString(all) {
			continue
		}
		same = s.id
		if e, err := builtInEntry(s.id); err == nil && name == "" {
			name = strings.TrimSpace(e.Name + " " + cmp.Or(isoVersion.FindString(isoArch.ReplaceAllString(file, "")), isoVersion.FindString(isoArch.ReplaceAllString(label, ""))))
		}
		break
	}
	return cmp.Or(name, isoFileName(file)), same
}

func mustSub(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

// verdict is what the web UI says of an ISO, in one line.
func (info isoInfo) verdict() string {
	if !info.starts() {
		return info.Problem
	}
	arch := map[string]string{"bios": "BIOS", "efi": "UEFI"}
	var on []string
	for _, a := range info.Arch {
		on = append(on, arch[a])
	}
	if info.CD != nil && !info.ESXi {
		return fmt.Sprintf("Starts like a CD with %s, may not work", strings.Join(on, " and "))
	}
	if info.Windows != nil && len(on) == 1 { // Windows 11
		on[0] += " and TPM 2.0"
	}
	return fmt.Sprintf("Should start with %s · needs about %d GB of RAM", strings.Join(on, " and "), info.RAM)
}
