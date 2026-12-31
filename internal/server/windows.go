package server

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"text/template"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/isofs"
	"github.com/wubbl0rz/pxechamp/internal/smb"
	"github.com/wubbl0rz/pxechamp/internal/wim"
)

// A Windows entry (windows: true) starts WinPE with wimboot over HTTP. In there pxechamp.cmd
// connects to a share of this process, and setup.exe starts from it. Both read the medium:
// windows.iso, never unpacked, or a folder with the same files, made from an ESD file.

const (
	isoName = "windows.iso"
	esdName = "install.esd" // of the Media Creation Tool
)

// windowsBoot is the boot: of every Windows entry; wimboot wants the names in As.
var windowsBoot = &Boot{Kernel: "wimboot", Initrd: []Initrd{
	{File: "winpeshl.ini", As: "winpeshl.ini"}, {File: "pxechamp.cmd", As: "pxechamp.cmd"}, {File: driversCab, As: driversCab},
	{File: "boot/bcd", As: "BCD"}, {File: "boot/boot.sdi", As: "boot.sdi"}, {File: "sources/boot.wim", As: "boot.wim"},
}}

// openMedium opens the medium in the version directory dir of an entry.
func openMedium(dir string) (fs.FS, error) {
	f, err := os.Open(filepath.Join(dir, isoName))
	if errors.Is(err, fs.ErrNotExist) {
		r, err := os.OpenRoot(dir)
		if err != nil {
			return nil, err
		}
		return r.FS(), nil
	}
	if err != nil {
		return nil, err
	}
	return isofs.OpenUDF(f)
}

// unpackESD makes a medium in dir from an ESD file: the setup files are its image 1, boot.wim is
// image 3, and Windows itself stays packed. The file is moved into dir, and for an older setup these images leave its list.
func unpackESD(ctx context.Context, file, dir string, prog progress) error {
	f, err := os.OpenFile(file, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	w, err := wim.Open(f, st.Size())
	if err != nil {
		return err
	}
	if len(w.Images) < 4 {
		return fmt.Errorf("the ESD file has %d images, want setup files, two boot images and Windows", len(w.Images))
	}
	setup, err := w.Size(1)
	if err != nil {
		return err
	}
	pe, err := w.Size(3)
	if err != nil {
		return err
	}
	var last time.Time
	var before, got int64 // bytes of the steps before this one, bytes of both so far
	w.Progress = func(done, _ int64) error {
		got = max(got, before+done)
		if time.Since(last) > reportEvery {
			last = time.Now()
			prog("extracting", got, setup+pe)
		}
		return ctx.Err()
	}
	if err := w.Extract(1, dir); err != nil {
		return err
	}
	before = setup
	boot, err := os.Create(filepath.Join(dir, "sources", "boot.wim"))
	if err != nil {
		return err
	}
	debug.FreeOSMemory() // both steps need several 100 MiB: not at the same time, and not for longer
	defer debug.FreeOSMemory()
	if err := errors.Join(w.Export(3, boot), boot.Close()); err != nil {
		return err
	}
	if w.Images[3].Build < win24H2 { // its setup fails at an image that is no Windows
		if err := w.Drop(3, f); err != nil {
			return err
		}
	}
	return os.Rename(file, filepath.Join(dir, "sources", esdName))
}

// checkMedium looks for what a setup needs.
func checkMedium(dir string) error {
	m, err := openMedium(dir)
	if err != nil {
		return fmt.Errorf("the download cannot be read: %w", err)
	}
	for _, name := range []string{"boot/bcd", "boot/boot.sdi", "sources/boot.wim", "setup.exe"} {
		if _, err := fs.Stat(m, name); err != nil {
			return fmt.Errorf("the download has no %s", name)
		}
	}
	_, err = fs.Stat(m, "sources/install.wim")
	if _, err2 := fs.Stat(m, "sources/install.esd"); err != nil && err2 != nil {
		return errors.New("the download has no sources/install.wim or install.esd")
	}
	return nil
}

// winShare serves the media of the Windows entries over SMB, read-only, one share per entry.
type winShare struct {
	data, password string // a new password per start; every client can read it in pxechamp.cmd

	mu    sync.Mutex
	media map[string]medium // by entry
	isos  map[string]fs.FS  // the ISOs of the user, by share
	srv   *smb.Server
	addr  string // where it listens or should, "" = off
	err   error  // why it does not listen
}

type medium struct {
	version string
	fs.FS
}

func newWinShare(data string) *winShare {
	return &winShare{data: data, password: rand.Text(), media: map[string]medium{}}
}

// medium returns what a share has: the medium of the installed version of an entry, or an ISO of the
// user. A replaced one is not closed here but with its last open file (by the garbage collector).
func (s *winShare) medium(share string) (fs.FS, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, ok := s.isos[share]; ok {
		return m, nil
	}
	id, version, _ := strings.Cut(share, "_")
	v := installed(s.data, id)
	if v == "" || v != version {
		delete(s.media, id)
		return nil, fs.ErrNotExist
	}
	if m, ok := s.media[id]; ok && m.version == v {
		return m.FS, nil
	}
	m, err := openMedium(filepath.Join(s.data, "entries", id, v))
	if err != nil {
		return nil, err
	}
	m = withDrivers{m, s.data, versionBuild(v)}
	s.media[id] = medium{v, m}
	return m, nil
}

// listen makes the server listen on addr with a share for each of ids, "" = stop. It reports
// whether its state changed. A new share does not disturb the clients of the others.
func (s *winShare) listen(addr string, ids []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if addr == s.addr && s.err == nil {
		if s.srv != nil {
			s.add(ids)
		}
		return false
	}
	if s.srv != nil {
		s.srv.Close()
		s.srv = nil
	}
	old := fmt.Sprint(s.addr, s.err)
	s.addr, s.err = addr, nil
	if addr != "" {
		s.err = s.start(addr, ids)
	}
	if fmt.Sprint(s.addr, s.err) == old {
		return false
	}
	slog.Info("windows share", "listen", addr, "err", s.err)
	return true
}

func (s *winShare) start(addr string, ids []string) error {
	_, port, _ := net.SplitHostPort(addr)
	l, err := net.Listen("tcp4", addr)
	switch {
	case errors.Is(err, syscall.EADDRINUSE):
		return fmt.Errorf("port %s is taken by another program: stop it, or change the port in the settings", port)
	case errors.Is(err, syscall.EACCES):
		return fmt.Errorf("port %s needs root or CAP_NET_BIND_SERVICE", port)
	case err != nil:
		return err
	}
	s.srv = smb.New("pxechamp", s.password)
	s.add(ids)
	go s.srv.Serve(loggedListener{l})
	return nil
}

// add shares ids. One that has gone stays, empty.
func (s *winShare) add(ids []string) {
	for _, id := range ids {
		s.srv.Share(id, shareFS{s, id})
	}
}

// shareFS is a medium as long as it is there.
type shareFS struct {
	share *winShare
	id    string
}

func (m shareFS) Open(name string) (fs.File, error) {
	medium, err := m.share.medium(m.id)
	if err != nil {
		return nil, err
	}
	return medium.Open(name)
}

// shareName is the share of a Windows entry. It is another one when the version or the file of an ISO changes:
// a running setup never gets files of two.
func (e *Entry) shareName(data string) string {
	if e.iso != nil {
		return e.ID + "-" + e.iso.stamp()
	}
	return e.ID + "_" + installed(data, e.ID)
}

// loggedListener logs who connects: Windows Setup of that client is about to start.
type loggedListener struct{ net.Listener }

func (l loggedListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		ip, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		slog.Info("windows share", "client", ip)
	}
	return c, err
}

// problem says why no Windows entry can boot, nil when the share runs or is not wanted.
func (s *winShare) problem() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// isWindows11 tells whether the Windows entry e is a Windows 11: its setup checks the PC.
func (e *Entry) isWindows11() bool {
	const id = "windows-11-pro"
	return e.base() == id || e.iso != nil && e.iso.info.Same == id
}

// windowsBuild returns the build of the Windows entry e, like 26100, 0 = not known.
func (app *webApp) windowsBuild(e *Entry) int {
	if e.iso != nil {
		return e.iso.info.Windows.Build
	}
	return versionBuild(installed(app.about.Data, e.ID))
}

func versionBuild(version string) int {
	version, _, _ = strings.Cut(version, ".")
	build, _ := strconv.Atoi(version)
	return build
}

// oldWindows tells whether a build of Windows is one before win24H2.
func oldWindows(build int) bool { return build > 0 && build < win24H2 }

// windowsProblem says why the Windows entry e can not boot, nil for any other.
func (app *webApp) windowsProblem(e *Entry) error {
	if !e.Windows {
		return nil
	}
	if oldWindows(app.windowsBuild(e)) && settingOr(app.db, "windows_port", "445") != "445" {
		return errors.New("this Windows needs the Windows share port 445, see the settings")
	}
	return app.share.problem()
}

// syncShare starts the share when a Windows entry is on and downloaded, and stops it when none
// is. Like ProxyDHCP it listens only on the PXE interface, and in dev builds only with one.
func (app *webApp) syncShare() {
	if slim {
		return
	}
	states, err := loadStates(app.db)
	if err != nil {
		slog.Error("windows share", "err", err)
		return
	}
	var ids []string
	addr, isos := "", map[string]fs.FS{}
	for _, e := range app.upd.list() {
		if e.Windows && e.iso != nil {
			if m, err := e.iso.open(); err != nil {
				slog.Error("iso", "file", e.iso.Name, "err", err)
			} else {
				isos[e.shareName(app.about.Data)] = withDrivers{m, app.about.Data, app.windowsBuild(e)}
			}
		}
	}
	app.share.mu.Lock()
	app.share.isos = isos
	app.share.mu.Unlock()
	for _, e := range app.upd.list() {
		if !e.Windows {
			continue
		}
		ids = append(ids, e.shareName(app.about.Data))
		if _, err := app.share.medium(e.shareName(app.about.Data)); err == nil && states[e.ID].Enabled && app.about.PXE {
			addr = net.JoinHostPort(app.net.Load().IP, settingOr(app.db, "windows_port", "445"))
		}
	}
	if app.share.listen(addr, ids) {
		app.upd.ev.send("images", nil)
	}
}

// followShare keeps the share in step with the entries, the settings and the address.
func (app *webApp) followShare() {
	events, _ := app.upd.ev.subscribe()
	for tick := time.Tick(30 * time.Second); ; {
		app.syncShare()
		for wait := true; wait; {
			select {
			case msg := <-events:
				wait = strings.HasPrefix(msg, "event: progress")
			case <-tick:
				wait = false
			}
		}
	}
}

// windowsFS is what iPXE loads for the entry with the share id: our files, and the rest from the medium.
type windowsFS struct {
	app   *webApp
	id    string
	build int
	w11   bool // Windows 11
}

func (w windowsFS) Open(name string) (fs.File, error) {
	var b strings.Builder
	name, alone := strings.CutPrefix(name, unattended+"/")
	switch name {
	case "wimboot":
		b.Write(embedded("windows/wimboot"))
	case driversCab:
		b.Write(packDrivers(w.app.about.Data, w.build))
	case "winpeshl.ini", "pxechamp.cmd":
		var text strings.Builder
		if err := template.Must(template.New(name).Parse(string(embedded("windows/"+name)))).Execute(&text, map[string]any{"Unattended": alone, "NoTPM": w.w11 && noTPM(w.app.db), "Page": w.app.webURL(), "Drivers": len(pickDrivers(w.app.about.Data, w.build)) > 0, "Old": oldWindows(w.build), "Share": `\\` + w.app.net.Load().IP + `\` + w.id,
			"Port": settingOr(w.app.db, "windows_port", "445"), "Password": w.app.share.password}); err != nil {
			return nil, err
		}
		b.WriteString(strings.ReplaceAll(text.String(), "\n", "\r\n"))
	default:
		m, err := w.app.share.medium(w.id)
		if err != nil {
			return nil, err
		}
		return m.Open(name)
	}
	r := strings.NewReader(b.String())
	return isofs.File(name, r), nil
}
