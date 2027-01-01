package server

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

// isoOf makes the files of an ISO: names with their text, " " for one whose text does not matter.
func isoOf(files map[string]string) fstest.MapFS {
	m := fstest.MapFS{}
	for name, text := range files {
		m[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return m
}

func TestBootMenu(t *testing.T) {
	kernels := map[string]string{"live/vmlinuz": " ", "live/initrd.img": " ", "live/ucode.img": " ", "boot/memtest": " "}
	for name, c := range map[string]struct {
		files map[string]string
		want  string // title | kernel | initrds | args of the first, "" = none
	}{
		"grub": {map[string]string{"boot/grub/grub.cfg": `
set default="1"
if [ -f /live/none ]; then set opts=wrong; elif [ -f /live/vmlinuz ]; then set opts="a b"; else set opts=wrong; fi
menuentry "Memory test" { linux /boot/memtest }
submenu 'More' {
  menuentry --hotkey=s --class debian 'Live # system' --unrestricted {
    linux ($root)/live/vmlinuz boot=live $opts x="1 2" 'y=$z' \
      last # not this
    initrd /live/ucode.img /live/INITRD.img
  }
}`}, `Live # system | live/vmlinuz | [live/ucode.img live/initrd.img] | boot=live a b x="1 2" y=$z last`},
		"source": {map[string]string{"boot/grub/grub.cfg": "source $prefix/boot/grub/more.cfg", "boot/grub/more.cfg": "source /boot/grub/more.cfg\nmenuentry x {\nlinuxefi /live/vmlinuz a\ninitrdefi /live/initrd.img\n}"},
			"x | live/vmlinuz | [live/initrd.img] | a"},
		"isolinux": {map[string]string{"isolinux/isolinux.cfg": "DEFAULT vesamenu.c32\ninclude ../live/menu.cfg\nmenu include ../../../../etc/passwd",
			"live/menu.cfg": "label one\n menu label ^First\n kernel vmlinuz\n append initrd=ucode.img,initrd.img a\nlabel two\n menu label Second\n menu default\n linux /live/vmlinuz\n initrd /live/initrd.img\n append b  c"},
			"Second | live/vmlinuz | [live/initrd.img] | b c"},
		"systemd-boot": {map[string]string{"loader/entries/01.conf": "title Arch\nlinux /live/vmlinuz\ninitrd /live/ucode.img\ninitrd /live/initrd.img\noptions a b\noptions c"},
			"Arch | live/vmlinuz | [live/ucode.img live/initrd.img] | a b c"},
		"no such kernel": {map[string]string{"boot/grub/grub.cfg": "menuentry x {\nlinux /live/other\n}"}, ""},
		"no menu":        {nil, ""},
	} {
		files := map[string]string{}
		for _, m := range []map[string]string{kernels, c.files} {
			for k, v := range m {
				files[k] = v
			}
		}
		list, err := readBootMenu(isoOf(files))
		got := ""
		if len(list) > 0 {
			got = fmt.Sprintf("%s | %s | %v | %s", list[0].title, list[0].kernel, list[0].initrds, list[0].args)
		}
		if got != c.want || err != nil {
			t.Errorf("%s: got  %s %v\nwant %s", name, got, err, c.want)
		}
	}
}

func TestBootMenuTooLarge(t *testing.T) {
	big := strings.Repeat("# nothing\n", 100_000)
	_, err := readBootMenu(isoOf(map[string]string{"boot/grub/grub.cfg": strings.Repeat("source /boot/grub/a.cfg\n", 50), "boot/grub/a.cfg": big}))
	if err == nil {
		t.Error("read all of it")
	}
	// a short menu that expands to a lot of text through a variable
	_, err = readBootMenu(isoOf(map[string]string{"boot/grub/grub.cfg": "set a=" + strings.Repeat("x", 8000) + "\necho " + strings.Repeat("$a ", 1000)}))
	if err == nil {
		t.Error("inserted all variable values")
	}
	// a menu entry that repeats the same initrd many times
	for name, menu := range map[string]string{
		"boot/grub/grub.cfg":    "menuentry x {\nlinux /k\ninitrd " + strings.Repeat("/i ", 1000) + "\n}",
		"isolinux/isolinux.cfg": "label x\nkernel /k\ninitrd " + strings.Repeat("/i,", 1000) + "/i",
		"loader/entries/a.conf": "linux /k\n" + strings.Repeat("initrd /i\n", 1000),
	} {
		if list, err := readBootMenu(isoOf(map[string]string{name: menu, "k": " ", "i": " "})); len(list) > 0 || err != nil {
			t.Errorf("%s: %d entries, %v", name, len(list), err)
		}
	}
}

// FuzzBootMenu: whatever is in the boot menu of an ISO, the boot script has no more commands than ours.
func FuzzBootMenu(f *testing.F) {
	f.Add("menuentry x {\nlinux /live/vmlinuz boot=live a\ninitrd /live/initrd.img\n}")
	f.Add("set a=\"${a}${a}\"\nif [ -f /x ]; then\nelse\nfi\nmenuentry 'x' {\n linux /live/vmlinuz boot=live || shell ${net0/mac} {{.URL}} \\\n}")
	f.Add("label x\nkernel /live/vmlinuz\nappend initrd=/live/initrd.img boot=live a=\"b c\" # && ;")
	f.Fuzz(func(t *testing.T, menu string) {
		for _, name := range []string{"boot/grub/grub.cfg", "isolinux/isolinux.cfg", "loader/entries/a.conf"} {
			files := liveFiles(fakeInitramfs("usr/lib/live/boot/9990-mount-http.sh", "e1000e.ko", "igc.ko", "r8169.ko"))
			files[name] = menu
			info := isoInfo{}
			info.inspect(isoOf(files), "x.iso", 1<<30)
			if info.Boot == nil {
				continue
			}
			checkScript(t, info)
		}
	})
}

// checkScript wants the script of an ISO to have only the lines that every entry has.
func checkScript(t *testing.T, info isoInfo) {
	t.Helper()
	e := &Entry{ID: "iso-x", Name: info.Name, Boot: info.Boot, Shim: info.Shim, Screen: "yes"}
	script, err := e.ipxe("http://x", "")
	if err != nil {
		t.Fatalf("%v: %+v", err, info.Boot)
	}
	for _, l := range strings.Split(strings.TrimSpace(script), "\n") {
		words := strings.Fields(l)
		ends := strings.Count(" "+l+" ", " || ")
		switch words[0] {
		case "kernel", "shim", "boot":
			if ends != 1 || strings.Contains(l, " && ") || strings.Contains(l, " ; ") {
				t.Errorf("line %q", l)
			}
		case "initrd", "iseq":
		default:
			t.Errorf("line %q", l)
		}
		if v := strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(l, "${netX/mac:hexhyp}", ""), "${watchargs}", ""), "${watch}", ""); words[0] == "kernel" && strings.Contains(v, "${") {
			t.Errorf("a variable in %q", l)
		}
	}
}
