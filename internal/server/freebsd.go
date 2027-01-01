package server

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	isoSector = 2048
	uzipBlock = 64 << 10
	// maxBootDirs limits how many sectors of directories are read below /boot: 16 MB, like maxDirSize in isofs.
	maxBootDirs = 16 << 20 / isoSector
)

// isoEntry is a directory entry of an ISO: where it is, and the place of the file it names.
type isoEntry struct {
	at            int64
	sector, bytes uint32
	name          string
	dir           bool
}

// loadISOToRAM changes an installer ISO of FreeBSD for sanboot, into the file to. Its loader reads from the disk of
// iPXE, but that disk is gone once the kernel runs. So the loader takes the whole ISO along as a
// memory disk, and the kernel finds its root there by the label, as on a CD. The disk is compressed,
// for less RAM and time. The loader can only load files: /boot/isoboot, which nothing needs here,
// becomes the compressed ISO. It takes the place of all that comes after /boot, since under BIOS
// iPXE reads the first 2 GB only.
func loadISOToRAM(name, to string) error {
	iso, err := os.Open(name)
	if err != nil {
		return err
	}
	defer iso.Close()
	st, err := iso.Stat()
	if err != nil {
		return err
	}
	root, err := readISOEntry(iso, 16*isoSector+156) // in the volume descriptor
	if err != nil {
		return err
	}
	boot, err := root.find(iso, "BOOT")
	if err != nil {
		return err
	}
	whole, err := boot.find(iso, "ISOBOOT")
	if err != nil {
		return err
	}
	conf, err := boot.find(iso, "LOADER.CONF")
	if err != nil {
		return err
	}
	label := make([]byte, 32)
	if _, err := iso.ReadAt(label, 16*isoSector+40); err != nil {
		return err
	}
	add := fmt.Appendf(nil, "\ngeom_uzip_load=\"YES\"\niso_load=\"YES\"\niso_type=\"md_image\"\niso_name=\"/boot/isoboot\"\n"+
		"vfs.root.mountfrom=\"cd9660:/dev/iso9660/%s\"\nvfs.root.mountfrom.options=\"ro\"\n", bytes.TrimRight(label, " "))
	if int(conf.bytes)%isoSector+len(add) > isoSector { // the rest of its last sector is free
		return fmt.Errorf("no room in loader.conf, it has %d bytes", conf.bytes)
	}
	left := int64(maxBootDirs)
	end, err := boot.end(iso, &left)
	if err != nil {
		return err
	}
	dirs, err := root.list(iso)
	if err != nil {
		return err
	}

	f, err := os.Create(to + partSuffix)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // when it fails
	defer f.Close()
	if _, err := io.Copy(f, io.NewSectionReader(iso, 0, end*isoSector)); err != nil {
		return err
	}
	size, err := writeUzip(io.NewOffsetWriter(f, end*isoSector), io.NewSectionReader(iso, 0, st.Size()))
	if err != nil {
		return err
	}
	// The loader reads ahead, past the end of the file, and the last sector of the volume.
	sectors := end + (size+isoSector-1)/isoSector + 512
	if err := f.Truncate(sectors * isoSector); err != nil {
		return err
	}
	if _, err := f.WriteAt(bothOrders(uint32(sectors)), 16*isoSector+80); err != nil {
		return err
	}
	if _, err := f.WriteAt(add, int64(conf.sector)*isoSector+int64(conf.bytes)); err != nil {
		return err
	}
	conf.bytes += uint32(len(add))
	whole.sector, whole.bytes = uint32(end), uint32(size)
	changed := []isoEntry{conf, whole}
	for _, d := range dirs {
		if d.name != "BOOT" {
			d.bytes = 0
			changed = append(changed, d)
		}
	}
	for _, e := range changed {
		if err := e.write(f); err != nil {
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), to)
}

// end returns the sector after the last one used by the directory dir and everything in it. left is the number of
// directory sectors it may still read: the ISO is untrusted, and a directory can point back to one of its parents.
func (dir isoEntry) end(f *os.File, left *int64) (int64, error) {
	sectors := (int64(dir.bytes) + isoSector - 1) / isoSector
	end := int64(dir.sector) + sectors
	if !dir.dir {
		return end, nil
	}
	if *left -= max(sectors, 1); *left < 0 {
		return 0, errors.New("the ISO has too many directories in /boot, or they are in a loop")
	}
	entries, err := dir.list(f)
	for _, e := range entries {
		n, err := e.end(f, left)
		if err != nil {
			return 0, err
		}
		end = max(end, n)
	}
	return end, err
}

// writeUzip compresses r for geom_uzip of FreeBSD, in the format of mkuzip: a header, the place of
// each block, the blocks. The kernel reads it as the disk md0.uzip.
func writeUzip(w io.WriterAt, r *io.SectionReader) (int64, error) {
	blocks := (r.Size() + uzipBlock - 1) / uzipBlock
	head := make([]byte, 128, 136+8*(blocks+1))
	copy(head, "#!/bin/sh\n#V2.0 Format\n")
	head = binary.BigEndian.AppendUint32(head, uzipBlock)
	head = binary.BigEndian.AppendUint32(head, uint32(blocks))
	size := int64(cap(head))
	out := bufio.NewWriterSize(io.NewOffsetWriter(w, size), 1<<20)
	var packed bytes.Buffer
	z := zlib.NewWriter(&packed)
	for i := range blocks {
		head = binary.BigEndian.AppendUint64(head, uint64(size))
		b := make([]byte, uzipBlock) // the last one ends with zeros
		if _, err := r.ReadAt(b, i*uzipBlock); err != nil && err != io.EOF {
			return 0, err
		}
		packed.Reset()
		z.Reset(&packed)
		z.Write(b)
		z.Close()
		if _, err := out.Write(packed.Bytes()); err != nil {
			return 0, err
		}
		size += int64(packed.Len())
	}
	head = binary.BigEndian.AppendUint64(head, uint64(size))
	if _, err := w.WriteAt(head, 0); err != nil {
		return 0, err
	}
	pad := -size & 511 // a disk has whole sectors
	if _, err := out.Write(make([]byte, pad)); err != nil {
		return 0, err
	}
	return size + pad, out.Flush()
}

// write changes the place and the size of the file.
func (e isoEntry) write(f *os.File) error {
	_, err := f.WriteAt(append(bothOrders(e.sector), bothOrders(e.bytes)...), e.at+2)
	return err
}

func bothOrders(n uint32) []byte {
	return binary.BigEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, n), n)
}

func readISOEntry(f io.ReaderAt, at int64) (isoEntry, error) {
	b := make([]byte, 26)
	_, err := f.ReadAt(b, at)
	return isoEntry{at: at, sector: binary.LittleEndian.Uint32(b[2:]), bytes: binary.LittleEndian.Uint32(b[10:]), dir: b[25]&2 != 0}, err
}

// list returns the entries of the directory dir, without itself and its parent.
func (dir isoEntry) list(f *os.File) ([]isoEntry, error) {
	list := make([]byte, min(dir.bytes, 1<<20))
	if _, err := f.ReadAt(list, int64(dir.sector)*isoSector); err != nil {
		return nil, err
	}
	var entries []isoEntry
	for i := 0; i+33 < len(list); {
		if list[i] == 0 { // no more entries in this sector
			i = (i/isoSector + 1) * isoSector
			continue
		}
		id, _, _ := bytes.Cut(list[i+33:min(i+33+int(list[i+32]), len(list))], []byte(";"))
		if string(id) != "\x00" && string(id) != "\x01" {
			e, err := readISOEntry(f, int64(dir.sector)*isoSector+int64(i))
			if err != nil {
				return nil, err
			}
			e.name = string(bytes.TrimSuffix(id, []byte(".")))
			entries = append(entries, e)
		}
		i += int(list[i])
	}
	return entries, nil
}

// find returns the entry of name in the directory dir.
func (dir isoEntry) find(f *os.File, name string) (isoEntry, error) {
	entries, err := dir.list(f)
	if err != nil {
		return isoEntry{}, err
	}
	for _, e := range entries {
		if e.name == name {
			return e, nil
		}
	}
	return isoEntry{}, fmt.Errorf("the ISO has no %s where FreeBSD has it", name)
}

// ramFile is where the changed copy of an own ISO is (isoImage).
func ramFile(iso string) string {
	return filepath.Join(filepath.Dir(iso), "."+filepath.Base(iso)+".ram")
}

// toRAM makes the file that starts an own ISO of FreeBSD.
func (info *isoInfo) toRAM(iso string, size int64) {
	to, need := ramFile(iso), &space{}
	defer need.release()
	if err := need.reserve(filepath.Dir(iso), size); err != nil {
		info.Problem = noNetwork + strings.Replace(err.Error(), "the download", "it", 1) + "."
		return
	}
	if err := loadISOToRAM(iso, to); err != nil {
		info.Problem = noNetwork + err.Error() + "."
		return
	}
	st, err := os.Stat(to)
	if err != nil {
		info.Problem = noNetwork + err.Error() + "."
		return
	}
	if st.Size() > 2*gb { // iPXE reads no more under BIOS
		os.Remove(to)
		info.Problem = noNetwork + "it is too large. Take a smaller ISO of this system."
		return
	}
	info.RAM = int(float64(st.Size())/gb + 2.5)
}
