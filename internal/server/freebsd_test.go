package server

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The loader gets the ISO as a compressed disk, and a loader.conf that loads it.
func TestUpdateFreeBSD(t *testing.T) {
	u := newTestUpstream(t)
	e := testEntry(t, u.URL, "name: Tool\nfreebsd: true\nscript: sanboot {{.URL}}/tool-1.0.iso\n")
	data := t.TempDir()
	var full []byte // the ISO as downloaded
	update := func(files map[string]string) error {
		// makeISO shortens names to 8.3, FreeBSD does not; both entries are equally long
		iso := bytes.ReplaceAll(makeISO(t, files), []byte("\x0cLOADER.CON;1\x00"), []byte("\x0dLOADER.CONF;1"))
		full = iso
		u.release("1.0", "tool-1.0.iso", iso, sum256(iso))
		_, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {})
		return err
	}
	if err := update(map[string]string{"./boot/loader.conf": "a=1"}); err == nil || !strings.Contains(err.Error(), "the ISO has no ISOBOOT") {
		t.Errorf("another ISO: %v", err)
	}
	if err := update(map[string]string{"./boot/loader.conf": "a=1", "./boot/isoboot": "x", "./boot/kernel": "k"}); err != nil {
		t.Fatal(err)
	}
	iso := filepath.Join(data, "entries/tool/current/tool-1.0.iso")
	out := t.TempDir()
	if _, err := extract(iso, out, []string{"**", "*", "*/*"}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "boot/kernel")); string(got) != "k" {
		t.Errorf("kernel: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "boot/loader.conf")); !strings.HasPrefix(string(got), "a=1\ngeom_uzip_load=\"YES\"\niso_load=\"YES\"\niso_type=\"md_image\"\niso_name=\"/boot/isoboot\"\nvfs.root.mountfrom=\"cd9660:/dev/iso9660/") {
		t.Errorf("loader.conf:\n%s", got)
	}
	disk, _ := os.ReadFile(filepath.Join(out, "boot/isoboot"))
	if got := unpackUzip(t, disk); len(disk)%512 != 0 || !bytes.Equal(bytes.TrimRight(got, "\x00"), bytes.TrimRight(full, "\x00")) {
		t.Errorf("isoboot: %d bytes, unpacked %d, the ISO has %d", len(disk), len(got), len(full))
	}
}

// An own ISO of FreeBSD gets a changed copy beside it, which goes with it.
func TestOwnFreeBSD(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	go ts.app.isos.run()
	iso := bytes.ReplaceAll(makeISO(t, map[string]string{"/boot/loader.conf": "a=1", "/boot/isoboot": "x"}), []byte("\x0cLOADER.CON;1\x00"), []byte("\x0dLOADER.CONF;1"))
	ts.want(t, c, "POST", "/api/isos/FreeBSD-15.iso", string(iso), 204, "")
	ts.waitState(t, c, `"state":"ok","text":"Should start with BIOS and UEFI · needs about 2 GB of RAM"`)
	id := isoID("FreeBSD-15.iso")
	at := "/files/" + id + "/" + ts.app.isos.file("FreeBSD-15.iso").stamp() + "/" + isoImage
	if menu := ts.menu(t); !strings.Contains(menu, at+" || goto failed\n") {
		t.Fatalf("menu:\n%s", menu)
	}
	if got := ts.get(t, at); !strings.Contains(got, "iso_name=\"/boot/isoboot\"") {
		t.Error("the copy is not the one that is served")
	}
	ts.want(t, c, "DELETE", "/api/isos/FreeBSD-15.iso", "", 204, "")
	if _, err := os.Stat(ramFile(filepath.Join(ts.app.isos.dir, "FreeBSD-15.iso"))); err == nil {
		t.Error("the copy is still there")
	}
}

// A directory record that isofs skips can point back to /boot. Inspecting the ISO must still finish.
func TestFreeBSDLoop(t *testing.T) {
	name := filepath.Join(t.TempDir(), "loop.iso")
	iso := bytes.ReplaceAll(makeISO(t, map[string]string{"/boot/loader.conf": "a=1", "/boot/isoboot": "x", "/boot/sub/x": "x"}), []byte("\x0cLOADER.CON;1\x00"), []byte("\x0dLOADER.CONF;1"))
	if err := os.WriteFile(name, iso, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	at := func(dir isoEntry, name string) isoEntry {
		e, err := dir.find(f, name)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	root, err := readISOEntry(f, 16*isoSector+156)
	if err != nil {
		t.Fatal(err)
	}
	boot := at(root, "BOOT")
	sub := at(boot, "SUB")
	sub.sector, sub.bytes = boot.sector, boot.bytes
	if err := sub.write(f); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte{2 | 4}, sub.at+25); err != nil { // directory + associated file: isofs skips it
		t.Fatal(err)
	}
	info := inspectISO(f, "loop.iso")
	if !info.FreeBSD || !info.starts() {
		t.Fatalf("%+v", info)
	}
	if info.toRAM(name, int64(len(iso))); !strings.Contains(info.Problem, "too many directories") {
		t.Errorf("says %q", info.Problem)
	}
}

func unpackUzip(t *testing.T, b []byte) []byte {
	var out bytes.Buffer
	at := func(i uint32) uint64 { return binary.BigEndian.Uint64(b[136+8*i:]) }
	for i := range binary.BigEndian.Uint32(b[132:]) {
		z, err := zlib.NewReader(bytes.NewReader(b[at(i):at(i+1)]))
		if err != nil {
			t.Fatal(err)
		}
		if n, err := io.Copy(&out, z); err != nil || n != int64(binary.BigEndian.Uint32(b[128:])) {
			t.Fatalf("block %d: %d bytes, %v", i, n, err)
		}
	}
	return out.Bytes()
}
