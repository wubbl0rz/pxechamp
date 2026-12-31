package server

import (
	"bytes"
	"image/png"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// install pretends that version of entry id is installed in data.
func install(t *testing.T, data, id, version string) {
	t.Helper()
	dir := filepath.Join(data, "entries", id)
	if err := os.MkdirAll(filepath.Join(dir, version), 0o755); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, "current"))
	if err := os.Symlink(version, filepath.Join(dir, "current")); err != nil {
		t.Fatal(err)
	}
}

const watcherLine = "iseq ${watch} ${} || initrd --timeout 10000 ${server}/client/watcher?mac=${netX/mac} ||\n"

// netWatcherLine is that of an image with screen_net
var netWatcherLine = strings.Replace(watcherLine, "${netX/mac} |", "${netX/mac}&net=${netX/ip}/${netX/netmask}/${netX/gateway}/${netX/51:uint32} |", 1)

func TestMenu(t *testing.T) {
	entries, err := loadEntries("")
	if err != nil {
		t.Fatal(err)
	}
	biosOnly := &Entry{ID: "old", Name: "Old tool", Category: "rescue", Arch: []string{"bios"}, Script: "sanboot {{.URL}}/old.iso"}
	entries = append(entries, biosOnly)
	data := t.TempDir()
	install(t, data, "systemrescue", "13.04")
	install(t, data, "debian-trixie", "13.8")
	install(t, data, "debian-bookworm", "12.15")
	install(t, data, "debian-forky", "2026-12-21")
	install(t, data, "alpine", "3.25.1")
	os.WriteFile(filepath.Join(data, "entries", "alpine", "current", "cmdline"), []byte("alpine_repo=http://a/v3.25/main"), 0o644)
	install(t, data, "debian-installer", "13.8")                            // of an entry that is gone: ignored
	os.MkdirAll(filepath.Join(data, "entries", "clonezilla", "3.3"), 0o755) // no current: not complete

	var b bytes.Buffer
	if err := writeMenu(&b, net.IPv4(10, 99, 0, 2), "http://10.99.0.2:8080", entries, data, menuOptions{Timeout: 5}); err != nil {
		t.Fatal(err)
	}
	menu := b.String()
	for _, want := range []string{
		"#!ipxe\n",
		"iseq ${version:hex} 32:2e:30:2e:30:20:28:67:31:32:37:39:38:29 && goto start",
		"chain tftp://10.99.0.2/snponly.efi || chain tftp://10.99.0.2/undionly.kpxe && iseq ${platform} pcbios && goto ended ||\n\n:graphics\n",
		"goto ${target} || goto local\n\n# only the iPXE of a network card", // nothing runs into the next lines
		"\n:ended\nsanboot --no-describe --drive 0x80 || sanboot --no-describe --drive 0x81 ||\necho No disk to start from.\nexit 1\n",
		"\ncpair --foreground 7 --background 3 2 ||\nconsole --x 1024 --y 768 && goto graphics ||\n",
		"\n:graphics\ncolour --rgb 0xe8b020 3 && colour --rgb 0x1a1408 5 && cpair --foreground 5 --background 3 2 ||\n# on the right is the QR code",
		"\nconsole --picture http://10.99.0.2:8080/splash.png?mac=${netX/mac} --left 32 --right 232 ",
		"\nisset ${adv} && menu PXEChamp: Advanced || menu PXEChamp\nitem local Boot from local disk\n" +
			"item --gap\nitem --gap Install\nitem alpine Alpine Linux 3.25.1\nitem debian-trixie Debian Trixie 13.8 ${} ${adv}\nitem debian-bookworm Debian Bookworm 12.15 ${} ${adv}\nitem debian-forky Debian Forky (testing) 2026-12-21 ${} ${adv}\n" +
			"item --gap\nitem --gap Rescue\niseq ${platform} pcbios && item old Old tool ||\nitem start-system Start a broken system\nitem systemrescue SystemRescue 13.04\n" +
			"item --gap\nitem --gap Tools\nitem hwtest Hardware test ${} >\nitem netinfo Network info\niseq ${platform} efi && item uefi-shell UEFI Shell ||\n" +
			"item --gap\nisset ${adv} && item --key t /view [t] = back to the normal menu || item --key t /view [t] = advanced options\nisset ",
		"\nisset ${mark}${adv} && set wait 0 || set wait 5000\nisset ${hold} && set wait ${hold} ||\nclear hold ||\nisset ${mark} || set mark local\nclear marked ||\n" +
			"set back /local\nchoose --timeout ${wait} --default ${mark} target && goto /picked || goto /now\n",
		"\n:/view\nisset ${adv} && clear adv || set adv >\nisset ${marked} && set mark ${marked} || set mark local\ngoto menu\n",
		"\n:/picked\nclear mark ||\nisset ${adv} && goto /page/${target} ||\n", "\nclear mark ||\nclear adv ||\ngoto ${target}\n",
		"\n:/page/debian-bookworm\nmenu Debian Bookworm 12.15\nitem debian-bookworm Start normally\nitem debian-bookworm/rescue-mode Rescue mode\n" +
			"item --gap\nitem menu Back\nset back menu\nset mark debian-bookworm\nchoose --default debian-bookworm target || goto /now\niseq ${target} menu && goto menu ||\nclear mark ||\n",
		"\n:debian-trixie/rescue-mode\nkernel --timeout 60000 http://10.99.0.2:8080/files/debian-trixie/debian-installer/amd64/linux ip=dhcp initrd=initrd.magic ${watchargs} rescue/enable=true || goto failed\n",
		"/files/alpine/boot/modloop-lts ${watchargs} alpine_repo=http://a/v3.25/main || goto failed\n",
		":debian-trixie\nkernel --timeout 60000 http://10.99.0.2:8080/files/debian-trixie/debian-installer/amd64/linux ip=dhcp initrd=initrd.magic ${watchargs} || goto failed\n" +
			"initrd --timeout 60000 http://10.99.0.2:8080/files/debian-trixie/debian-installer/amd64/initrd.gz || goto failed\n" +
			"initrd --timeout 60000 http://10.99.0.2:8080/files/debian-trixie/wgetrc /etc/wgetrc || goto failed\n" + netWatcherLine +
			"shim --timeout 60000 http://10.99.0.2:8080/files/debian-trixie/debian-installer/amd64/bootnetx64.efi ||\nboot || goto failed\n",
		"archiso_http_srv=http://10.99.0.2:8080/files/systemrescue/ checksum",
		":old\nsanboot http://10.99.0.2:8080/files/old/old.iso\n",
		":local\niseq ${platform} efi && params && param order ${efi/BootOrder:hexraw} && param current ${efi/BootCurrent:hexraw} && chain --autofree --timeout 3000 ${server}/client/disk##params ||\nexit 1\n",
		"\n:failed\nimgfree\nchain --autofree --timeout 3000 ${server}/client/failed?mac=${netX/mac}&entry=${target} ||\n",
	} {
		if !strings.Contains(menu, want) {
			t.Errorf("menu lacks %q:\n%s", want, menu)
		}
	}
	for _, absent := range []string{"clonezilla", "cachyos", "netbootxyz"} {
		if strings.Contains(menu, absent) {
			t.Errorf("menu lists %s, which is not installed:\n%s", absent, menu)
		}
	}
	// Every item has a label, and every item a section to go to.
	for _, l := range strings.Split(menu, "\n") {
		l = strings.TrimPrefix(strings.TrimPrefix(l, "iseq ${platform} pcbios && "), "iseq ${platform} efi && ")
		f := strings.Fields(l)
		if len(f) > 1 && f[0] == "item" && f[1] != "--gap" {
			if len(f) < 3 {
				t.Errorf("item without label: %q", l)
			}
			if !strings.Contains(menu, "\n:"+f[1]+"\n") {
				t.Errorf("item %s has no section", f[1])
			}
		}
	}
}

func TestEntries(t *testing.T) {
	entries, err := loadEntries("")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range entries {
		ids = append(ids, e.ID)
	}
	if got := strings.Join(ids, " "); got != "almalinux-10 almalinux-8 almalinux-9 alpine archlinux artix bazzite cachyos clonezilla debian-bookworm debian-forky debian-sid debian-trixie endeavouros fedora fedora-rawhide freebsd freedos gentoo gparted grml home-assistant hwinfo hwtest kali kde-neon local manjaro memtest mint netbootxyz netinfo nixos nobara omarchy openbsd opensuse-leap opensuse-tumbleweed opnsense oraclelinux-10 parrot proxmox proxmox-backup-server proxmox-datacenter-manager proxmox-mail-gateway quick-install rescuezilla rockylinux-10 rockylinux-8 rockylinux-9 shredos slackware start-system systemrescue systemrescue-zfs tails tinkeros truenas ubuntu-desktop ubuntu-desktop-26.04 ubuntu-server ubuntu-server-22.04 ubuntu-server-24.04 ubuntu-server-26.04 uefi-shell void windows-10-pro windows-11-pro windows-server-2019 windows-server-2022 windows-server-2025 zfsbootmenu" {
		t.Errorf("entries %s", got)
	}
	ids = nil
	for _, e := range menuOrder(entries) {
		ids = append(ids, e.ID)
	}
	if got := strings.Join(ids, " "); got != "local quick-install almalinux-10 almalinux-9 almalinux-8 alpine archlinux artix bazzite cachyos debian-trixie debian-bookworm debian-forky debian-sid endeavouros fedora fedora-rawhide freebsd gentoo home-assistant kde-neon mint manjaro nixos nobara omarchy openbsd opensuse-leap opensuse-tumbleweed opnsense oraclelinux-10 proxmox-backup-server proxmox-datacenter-manager proxmox-mail-gateway proxmox "+
		"rockylinux-10 rockylinux-9 rockylinux-8 slackware truenas ubuntu-server-26.04 ubuntu-server-24.04 ubuntu-server-22.04 ubuntu-server ubuntu-desktop-26.04 ubuntu-desktop void windows-10-pro windows-11-pro windows-server-2019 windows-server-2022 windows-server-2025 "+
		"clonezilla grml rescuezilla start-system systemrescue systemrescue-zfs kali parrot tails freedos gparted hwinfo hwtest memtest netbootxyz netinfo shredos tinkeros uefi-shell zfsbootmenu" {
		t.Errorf("menu order %s", got)
	}
	for _, bad := range []string{
		"name: X\nscript: exit\nboot: {kernel: k}\n",
		"name: X\ncategory: games\nscript: exit\n",
		"name: X\ntags: [zfs]\nscript: exit\n",
		"name: X\narch: [arm]\nscript: exit\n",
		"name: X\nscript: exit\nunknown: 1\n",
		"name: X\nscript: \"{{.Nope\"\n",
		"name: X\nboot: {kernel: k}\n",                                   // neither resolve.js nor uses
		"name: X\nuses: y\nboot: {kernel: k}\n",                          // there is no y
		"name: X\nscript: exit\nkeep_download: x.iso\n",                  // nothing extracted
		"name: X\nscript: exit\nextract: [k]\nkeep_download: ../x.iso\n", // not a plain name
		"name: X\nscript: exit\nextract: [k]\nvariants: Linux\n",         // boots no kernel
		"name: X\nscript: exit\noptions: [{name: A, args: a}]\n",         // boots no kernel
		"name: X\nscript: exit\nshim: s.efi\n",                           // boots no kernel
		"name: X\nscript: exit\nboot: {kernel: k, initrd: [{file: x.iso, as: x.iso}]}\n",
	} {
		dir := t.TempDir()
		os.MkdirAll(filepath.Join(dir, "x"), 0o755)
		os.WriteFile(filepath.Join(dir, "x", "entry.yaml"), []byte(bad), 0o644)
		if _, err := loadEntries(dir); err == nil {
			t.Errorf("loaded %q", bad)
		}
	}
}

func TestOptionErrors(t *testing.T) {
	for options, want := range map[string]string{
		"[{name: A, args: a}, {name: 1 h, args: b, default: true}]": "",
		"[{name: A, args: a}]\nvariants: Linux\nextract: [k]":       "without variants",
		"[{args: a}]": "want a name",
		"[{name: A}]": "and args",
		"[{name: A, default: true}, {name: B, args: b}]":                         "",
		"[{name: A, default: true}, {name: B}]":                                  "and args",
		"[{name: \"A && B\", args: a}]":                                          "want a name",
		"[{name: A b, args: a}, {name: A-B, args: b}]":                           "want a name of its own",
		"[{name: A, args: a || b}]":                                              "would break the boot menu",
		"[{name: A, args: a, default: true}, {name: B, args: b, default: true}]": "2 defaults",
	} {
		dir := t.TempDir()
		os.MkdirAll(filepath.Join(dir, "x"), 0o755)
		os.WriteFile(filepath.Join(dir, "x", "resolve.js"), []byte("function resolve() {}"), 0o644)
		os.WriteFile(filepath.Join(dir, "x", "entry.yaml"), []byte("name: X\nboot: {kernel: k}\noptions: "+options+"\n"), 0o644)
		if _, err := loadEntries(dir); (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", options, err, want)
		}
	}
}

func TestInitrdAs(t *testing.T) {
	entries, _ := loadEntries("")
	e, err := selectEntries(entries, []string{"proxmox"})
	if err != nil {
		t.Fatal(err)
	}
	lines, err := e[0].ipxe("http://s/files/proxmox", "")
	if want := "initrd --timeout 60000 http://s/files/proxmox/boot/initrd.img || goto failed\ninitrd --timeout 60000 http://s/files/proxmox/proxmox.iso /proxmox.iso || goto failed\n"; err != nil || !strings.Contains(lines, want) {
		t.Errorf("got %q %v, want %q", lines, err, want)
	}
}

// An entry with variants is one item that opens a submenu, the newest first; a single variant
// boots without one.
func TestSubmenu(t *testing.T) {
	entries, _ := loadEntries("")
	data := t.TempDir()
	install(t, data, "zfsbootmenu", "3.1.0")
	opt := menuOptions{States: map[string]entryState{"zfsbootmenu": {Enabled: true, Args: "zbm.timeout=-1"}}}
	menu := func(variants ...string) string {
		t.Helper()
		for _, v := range variants {
			os.MkdirAll(filepath.Join(data, "entries/zfsbootmenu/3.1.0", v), 0o755)
		}
		var b bytes.Buffer
		if err := writeMenu(&b, net.IPv4(10, 99, 0, 2), "http://s", entries, data, opt); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	picked := "chain --autofree --timeout 10000 ${server}/client/picked?mac=${netX/mac}&entry=${target} ||\ngoto ${target}\n"
	kernel := func(v string) string {
		dir := "http://s/files/zfsbootmenu/" + v
		return "\n:zfsbootmenu/" + v + "\nkernel --timeout 60000 " + dir + "/vmlinuz-bootmenu quiet loglevel=0 nomodeset ${watchargs} zbm.timeout=-1 || goto failed\n" +
			"initrd --timeout 60000 " + dir + "/initramfs-bootmenu.img || goto failed\n" + netWatcherLine + "boot || goto failed\n"
	}
	if got, want := menu("6.6"), ":zfsbootmenu\nset target zfsbootmenu/6.6\n"+picked+kernel("6.6"); !strings.Contains(got, want) || !strings.Contains(got, "item zfsbootmenu ZFSBootMenu 3.1.0\n") {
		t.Errorf("one variant: got\n%s\nwant\n%s", got, want)
	}
	want := "\n:zfsbootmenu\nmenu ZFSBootMenu 3.1.0\nitem zfsbootmenu/6.18 Linux 6.18\nitem zfsbootmenu/6.12 Linux 6.12\nitem zfsbootmenu/6.6 Linux 6.6\n" +
		"item --gap\nitem menu Back\nset back menu\nset mark zfsbootmenu\nchoose --default zfsbootmenu/6.18 target || goto /now\niseq ${target} menu && goto menu ||\nclear mark ||\n" +
		picked + kernel("6.18") + kernel("6.12") + kernel("6.6")
	if got := menu("6.18", "6.12"); !strings.Contains(got, want) || strings.Count(got, "item zfsbootmenu ZFSBootMenu 3.1.0 ${} >\n") != 1 {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Options with a default are a submenu like variants, on the same files; the arguments of the user
// come last. Those without one leave the image as it is, and there is no advanced view while no
// such image is on.
func TestOptions(t *testing.T) {
	entries, _ := loadEntries("")
	data := t.TempDir()
	install(t, data, "systemrescue", "13.04")
	states := map[string]entryState{"hwtest": {Enabled: true, Args: "hwtest.minutes=7"}}
	menu := func() string {
		t.Helper()
		var b bytes.Buffer
		if err := writeMenu(&b, net.IPv4(10, 99, 0, 2), "http://s", entries, data, menuOptions{States: states}); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	m := menu()
	for _, want := range []string{
		"\n:hwtest\nmenu Hardware test\nitem hwtest/1-min 1 min\nitem hwtest/5-min 5 min\nitem hwtest/20-min 20 min\nitem hwtest/1-h 1 h\nitem hwtest/8-h 8 h\n" +
			"item --gap\nitem menu Back\nset back menu\nset mark hwtest\nchoose --default hwtest/20-min target || goto /now\n",
		"\n:hwtest/8-h\nkernel --timeout 60000 http://s/files/hwtest/sysresccd/boot/x86_64/vmlinuz ",
		" hwtest.minutes=480 hwtest.minutes=7 || goto failed\n",
	} {
		if !strings.Contains(m, want) {
			t.Errorf("menu lacks %q:\n%s", want, m)
		}
	}
	if strings.Contains(m, "/view") {
		t.Errorf("an advanced view without options:\n%s", m)
	}
	install(t, data, "proxmox", "9.1-1")
	states["proxmox"] = entryState{Enabled: true}
	if m = menu(); strings.Contains(m, "/view") || strings.Contains(m, "/page/proxmox") {
		t.Errorf("Proxmox VE is in the advanced view:\n%s", m)
	}
	install(t, data, "debian-trixie", "13.8")
	states["debian-trixie"] = entryState{Enabled: true}
	m = menu()
	for _, want := range []string{
		"\nitem --gap\nisset ${adv} && item --key t /view ",
		"\nitem proxmox Proxmox VE 9.1-1 ${} >\n",
		"\n:proxmox\nmenu Proxmox VE 9.1-1\nitem proxmox/graphical-installer Graphical installer\nitem proxmox/terminal-installer Terminal installer\n" +
			"item --gap\nitem menu Back\nset back menu\nset mark proxmox\nchoose --default proxmox/graphical-installer target || goto /now\n",
		" root=/dev/../proxmox.iso ${watchargs} || goto failed\n", " root=/dev/../proxmox.iso ${watchargs} proxtui || goto failed\n",
		"\n:debian-trixie\nkernel ", "\n:/page/debian-trixie\nmenu Debian Trixie 13.8\nitem debian-trixie Start normally\nitem debian-trixie/rescue-mode Rescue mode\n",
		"\n:/view\n",
	} {
		if !strings.Contains(m, want) {
			t.Errorf("menu lacks %q:\n%s", want, m)
		}
	}
}

// Hardware scan and Hardware test are one line, Hardware, when both are there. With Secure Boot on only the scan starts.
func TestHardwareMenu(t *testing.T) {
	entries, _ := loadEntries("")
	data := t.TempDir()
	install(t, data, "systemrescue", "13.04")
	install(t, data, "quick-install", "7")
	const (
		line  = "\nitem /hardware Hardware ${} >\n"
		scan  = "\nitem hwinfo Hardware scan\n"
		alone = "\n:hwtest\nmenu Hardware test\nitem hwtest/1-min 1 min\n"
		page  = "\n:/hardware\nmenu Hardware\nitem hwinfo Show hardware\nitem hwtest/1-min Test 1 min\nitem hwtest/5-min Test 5 min\nitem hwtest/20-min Test 20 min\nitem hwtest/1-h Test 1 h\nitem hwtest/8-h Test 8 h\n" +
			"item --gap\nitem menu Back\nset back menu\nset mark /hardware\nchoose --default hwtest/20-min target || goto /now\n"
		off = "iseq ${mode} signed || "
	)
	secure := strings.ReplaceAll(page, "\nitem hwtest/", "\n"+off+"item hwtest/")
	secure = strings.Replace(secure, "\nitem --gap\n", "\niseq ${mode} signed && item --gap Hardware test (needs Secure Boot off) ||\nitem --gap\n", 1)
	for _, c := range []struct {
		on     string
		secure bool
		want   []string
		none   []string
	}{
		{"hwinfo hwtest", false, []string{line, page, "\n:hwinfo\nkernel ", "\n:hwtest/20-min\nkernel "}, []string{scan, "\nitem hwtest ", alone}},
		{"hwinfo", false, []string{scan, "\n:hwinfo\nkernel "}, []string{"/hardware", "hwtest"}},
		{"hwtest", false, []string{"\nitem hwtest Hardware test ${} >\n", alone}, []string{"/hardware", scan}},
		{"", false, nil, []string{"/hardware", scan, "hwtest"}},
		{"hwinfo hwtest", true, []string{line, secure, "\n:hwinfo\nkernel ", "\n:hwtest/20-min\n" + notSigned + "kernel "}, []string{scan, "item hwtest ", alone}},
		{"hwtest", true, []string{"\n" + off + "item hwtest Hardware test ${} >\niseq ${mode} signed && item --gap Hardware test (needs Secure Boot off) ||\n"}, []string{"/hardware"}},
	} {
		if c.secure {
			os.WriteFile(filepath.Join(data, "entries/quick-install/current/shimx64.efi"), nil, 0o644)
		}
		states := map[string]entryState{}
		for _, id := range strings.Fields(c.on) {
			states[id] = entryState{Enabled: true}
		}
		var b bytes.Buffer
		if err := writeMenu(&b, net.IPv4(10, 99, 0, 2), "http://s", entries, data, menuOptions{States: states, SecureBoot: c.secure}); err != nil {
			t.Fatal(err)
		}
		m := b.String()
		for _, want := range c.want {
			if !strings.Contains(m, want) {
				t.Errorf("%q, Secure Boot %v: menu lacks %q:\n%s", c.on, c.secure, want, m)
			}
		}
		for _, none := range c.none {
			if strings.Contains(m, none) {
				t.Errorf("%q, Secure Boot %v: menu has %q:\n%s", c.on, c.secure, none, m)
			}
		}
	}
}

func TestSplash(t *testing.T) {
	total := 0
	for _, name := range builtinSplash {
		b := builtinPic(name)
		total += len(b)
		cfg, err := png.DecodeConfig(bytes.NewReader(b))
		if err != nil || cfg.Width != 1024 || cfg.Height != 768 {
			t.Errorf("%s is %dx%d (%v), want 1024x768", name, cfg.Width, cfg.Height, err)
		}
	}
	if total > 500<<10 {
		t.Errorf("the built-in pictures have %d bytes, want at most 500 KiB", total)
	}
}

// local is always on, also when an older version turned it off, and with entries of one's own.
func TestLocalAlwaysOn(t *testing.T) {
	ts := newTestApp(t)
	setEnabled(ts.app.db, "local", false)
	syncEntries(ts.app.db, ts.app.about.Data, ts.app.upd.list())
	if m := ts.menu(t); !strings.Contains(m, "item local ") || !strings.Contains(m, "set wait 5000\n") {
		t.Errorf("local is off:\n%s", m)
	}
	ts.want(t, ts.loggedIn(t), "PUT", "/api/entries/local", `{"enabled":false}`, 400, "always on")
	if entries, err := loadEntries(t.TempDir()); err != nil || len(entries) != 1 || entries[0].ID != "local" {
		t.Errorf("got %v %v, want local", entries, err)
	}
}

// TestInstallerWgetrc: each Debian installer gets the wgetrc that asks IPv4 first.
func TestInstallerWgetrc(t *testing.T) {
	entries, err := loadEntries("")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if e.Boot == nil || !slices.Contains(e.Boot.Initrd, Initrd{File: "debian-installer/amd64/initrd.gz"}) {
			continue
		}
		n++
		if !slices.Contains(e.Boot.Initrd, Initrd{File: "wgetrc", As: "/etc/wgetrc"}) {
			t.Errorf("%s has no wgetrc", e.ID)
		}
		if own := e.ownFile("wgetrc"); own == nil {
			t.Errorf("%s: wgetrc is not served", e.ID)
		} else if b, err := fs.ReadFile(own, "wgetrc"); err != nil || !strings.Contains(string(b), "\nprefer_family = IPv4\n") {
			t.Errorf("%s: %q %v", e.ID, b, err)
		}
	}
	if n != 5 {
		t.Errorf("%d Debian installers, want 5", n)
	}
}
