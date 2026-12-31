package server

import (
	"encoding/binary"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"unicode/utf16"
)

// node is one node of a UEFI device path.
func node(typ, sub byte, body []byte) []byte {
	return append(binary.LittleEndian.AppendUint16([]byte{typ, sub}, uint16(4+len(body))), body...)
}

func ucs2(s string) (b []byte) {
	for _, u := range append(utf16.Encode([]rune(s)), 0) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

// bootOption is the hex of a variable Boot#### as the firmware stores it.
func bootOption(attr uint32, data string, nodes ...[]byte) string {
	path := []byte{}
	for _, n := range append(nodes, node(0x7f, 0xff, nil)) {
		path = append(path, n...)
	}
	b := binary.LittleEndian.AppendUint32(nil, attr)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(path)))
	b = append(append(b, ucs2("name")...), path...)
	return hex.EncodeToString(append(b, data...))
}

// partition is a GPT partition whose GUID ends with last: 03020100-0504-0706-0809-0a0b0c0d0eNN.
func partition(last byte) []byte {
	b := make([]byte, 20)
	for i := range 15 {
		b = append(b, byte(i))
	}
	return node(4, 1, append(b, last, 2, 2))
}

func filePath(s string) []byte { return node(4, 4, ucs2(s)) }

// The local disk starts what the firmware would start next, without its network boots before
// it. What we do not know for sure stays with the firmware.
func TestLocalDisk(t *testing.T) {
	ts := newTestApp(t)
	ask := func(v url.Values) string {
		t.Helper()
		res, err := http.PostForm(ts.URL+"/client/disk", v)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 || !strings.HasPrefix(string(b), "#!ipxe\n") {
			t.Fatalf("got %d %q", res.StatusCode, b)
		}
		return strings.TrimPrefix(string(b), "#!ipxe\n")
	}
	const fail = "exit 1\n"

	// first the menu knows the order only: it is asked for the entries behind the current one
	want := "params\nparam order 0300040002000A00\nparam current 0300\nparam entries 1\n" +
		"param Boot0004 ${efi/Boot0004:hexraw}\nparam Boot0002 ${efi/Boot0002:hexraw}\nparam Boot000A ${efi/Boot000A:hexraw}\n" +
		"chain --autofree --timeout 3000 ${server}/client/disk##params\n"
	if got := ask(url.Values{"order": {"0300040002000a00"}, "current": {"0300"}}); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, v := range []url.Values{{}, {"order": {"xx"}}, {"order": {"03"}}, {"order": {"0300"}, "current": {"0300"}}} {
		if got := ask(v); got != fail {
			t.Errorf("%v: got %q", v, got)
		}
	}

	mac, uri, sata := node(3, 11, make([]byte, 33)), node(3, 24, nil), node(3, 18, make([]byte, 6))
	const windows, shim = `\EFI\Microsoft\Boot\bootmgfw.efi`, `\EFI\debian\shimx64.efi`
	boot := func(last, file string) string {
		return "sanboot --no-describe --drive 0 --uuid 03020100-0504-0706-0809-0a0b0c0d0e" + last + " --filename " + file
	}
	net4, net6 := bootOption(1, "", mac), bootOption(1, "", mac, uri)
	win, deb := bootOption(1, "WINDOWS\x00\x01", partition(1), filePath(windows)), bootOption(1, "", sata, partition(2), filePath(shim))
	disk := bootOption(1, "", sata)
	for name, tc := range map[string]struct {
		current string
		entries []string // Boot0000, Boot0001, ... in this order
		want    string
	}{
		"Windows behind the network":     {"0000", []string{net4, net6, win}, boot("01", windows) + " || exit 1\n"},
		"the order of the owner":         {"0000", []string{net4, net6, deb, win}, boot("02", shim) + " || " + boot("01", windows) + " || exit 1\n"},
		"started from the boot menu":     {"0900", []string{net4, win}, boot("01", windows) + " || exit 1\n"},
		"no current one":                 {"", []string{net4, win}, boot("01", windows) + " || exit 1\n"},
		"only what is behind":            {"0100", []string{win, net4, deb}, boot("02", shim) + " || exit 1\n"},
		"off, an app, gone":              {"0000", []string{net4, bootOption(0, "", partition(1), filePath(windows)), bootOption(0x101, "", partition(1), filePath(windows)), "", deb}, boot("02", shim) + " || exit 1\n"},
		"a whole disk first":             {"0000", []string{net4, disk, win}, fail},
		"a whole disk last":              {"0000", []string{net4, win, disk, deb}, boot("01", windows) + " || exit 1\n"},
		"the mark of an AMI firmware":    {"0000", []string{net4, bootOption(1, "\x00\x00BO", partition(1), filePath(shim))}, boot("01", shim) + " || exit 1\n"},
		"a kernel with its arguments":    {"0000", []string{net4, bootOption(1, "r\x00o\x00o\x00t\x00", partition(1), filePath(`\vmlinuz`)), win}, fail},
		"a name that is no plain word":   {"0000", []string{net4, bootOption(1, "", partition(1), filePath(`\a b`)), win}, fail},
		"a name that is a command":       {"0000", []string{net4, bootOption(1, "", partition(1), filePath("\\a\nshell"))}, fail},
		"a partition without a GUID":     {"0000", []string{net4, bootOption(1, "", node(4, 1, append(make([]byte, 36), 1, 1)), filePath(windows))}, fail},
		"a disk in the network":          {"0000", []string{net4, bootOption(1, "", mac, partition(1), filePath(windows))}, fail},
		"nothing but the network":        {"0000", []string{net4, net6}, fail},
		"cut off":                        {"0000", []string{net4, win[:60], deb}, fail},
		"a path that is longer than all": {"0000", []string{net4, "01000000ffff0000"}, fail},
		"not hex":                        {"0000", []string{net4, "zz", deb}, fail},
	} {
		v := url.Values{"entries": {"1"}, "current": {tc.current}}
		var order []byte
		for i, e := range tc.entries {
			order = binary.LittleEndian.AppendUint16(order, uint16(i))
			v.Set("Boot000"+string(rune('0'+i)), e)
		}
		v.Set("order", hex.EncodeToString(order))
		if got := ask(v); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}
