package server

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"
)

// handleLocalDisk answers the entry local of a UEFI machine. After an exit the firmware goes on
// with its next boot entry, often the network over IPv6 and HTTP, which takes minutes. So the
// menu sends the order of the firmware, then the entries in it, and starts the one from disk that
// would be next. exit 1 leaves it to the firmware.
func (app *webApp) handleLocalDisk(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	io.WriteString(w, "#!ipxe\n")
	order, _ := hex.DecodeString(r.PostFormValue("order"))
	current, _ := hex.DecodeString(r.PostFormValue("current"))
	var names []string
	for b := range slices.Chunk(order, 2) {
		if len(b) < 2 {
			break
		}
		if slices.Equal(b, current) { // what comes before it has had its turn
			names = nil
			continue
		}
		names = append(names, fmt.Sprintf("Boot%04X", binary.LittleEndian.Uint16(b)))
	}
	if len(names) > 0 && r.PostFormValue("entries") == "" {
		fmt.Fprintf(w, "params\nparam order %X\nparam current %X\nparam entries 1\n", order, current)
		for _, n := range names {
			fmt.Fprintf(w, "param %s ${efi/%[1]s:hexraw}\n", n)
		}
		io.WriteString(w, "chain --autofree --timeout 3000 ${server}/client/disk##params\n")
		return
	}
	for _, n := range names {
		b, err := hex.DecodeString(r.PostFormValue(n))
		if err != nil {
			break
		}
		guid, file, skip := loadOption(b)
		if skip {
			continue
		}
		if file == "" {
			break
		}
		fmt.Fprintf(w, "sanboot --no-describe --drive 0 --uuid %s --filename %s || ", guid, file)
	}
	io.WriteString(w, "exit 1\n")
}

// plainPath is a path that is one word for iPXE.
var plainPath = regexp.MustCompile(`^(\\[A-Za-z0-9._+-]+)+$`)

// loadOption reads a variable Boot#### (EFI_LOAD_OPTION of the UEFI specification). skip: the
// firmware does not start it by itself, or it is the network. Without a file it is something else
// that the firmware has to start: a whole disk, a CD, a program with arguments.
func loadOption(b []byte) (guid, file string, skip bool) {
	const active, category = 0x1, 0x1f00
	if len(b) == 0 { // the order names it, but it is gone
		return "", "", true
	}
	if len(b) < 6 {
		return "", "", false
	}
	if attr := binary.LittleEndian.Uint32(b); attr&active == 0 || attr&category != 0 {
		return "", "", true
	}
	size := int(binary.LittleEndian.Uint16(b[4:]))
	b = b[6:]
	for len(b) >= 2 && (b[0] != 0 || b[1] != 0) { // the name
		b = b[2:]
	}
	if len(b) < 2+size {
		return "", "", false
	}
	path, args := b[2:2+size], string(b[2+size:])
	network := false
	for len(path) >= 4 {
		n := int(binary.LittleEndian.Uint16(path[2:]))
		if n < 4 || n > len(path) {
			return "", "", false
		}
		body := path[4:n]
		switch [2]byte{path[0], path[1]} {
		case [2]byte{3, 11}: // a network card
			network = true
		case [2]byte{4, 1}: // a partition, with the type of its ID at the end: 2 is a GUID
			if len(body) == 38 && body[37] == 2 {
				g := body[20:36]
				guid = fmt.Sprintf("%08x-%04x-%04x-%x-%x", binary.LittleEndian.Uint32(g), binary.LittleEndian.Uint16(g[4:]), binary.LittleEndian.Uint16(g[6:]), g[8:10], g[10:])
			}
		case [2]byte{4, 4}:
			var u []uint16
			for c := range slices.Chunk(body, 2) {
				if len(c) == 2 {
					u = append(u, binary.LittleEndian.Uint16(c))
				}
			}
			file += strings.TrimRight(string(utf16.Decode(u)), "\x00")
		}
		path = path[n:]
	}
	if network {
		return "", "", guid == ""
	}
	// Windows and AMI firmware mark their entries, the loaders do not need it. iPXE cannot hand on
	// real arguments, like those of a kernel.
	plain := args == "" || strings.HasPrefix(args, "WINDOWS\x00") || args == "\x00\x00BO"
	if guid == "" || !plain || !plainPath.MatchString(file) {
		return "", "", false
	}
	return guid, file, false
}
