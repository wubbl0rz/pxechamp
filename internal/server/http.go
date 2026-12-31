package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func serveHTTP(listen string, app *webApp) error {
	s := &http.Server{Handler: logRequests(handler(app)), ReadHeaderTimeout: 10 * time.Second}
	lc := net.ListenConfig{Control: giveUp}
	l, err := lc.Listen(context.Background(), "tcp", listen)
	if errors.Is(err, syscall.EADDRINUSE) {
		_, port, _ := net.SplitHostPort(listen)
		return fmt.Errorf("port %s is taken by another program: stop it, or pick another port with --listen :PORT", port)
	}
	if err != nil {
		return err
	}
	ready()
	return s.Serve(l)
}

// ready tells systemd that all ports are open (Type=notify), and ends an upgrade (replaceProgram).
func ready() {
	if exe, err := os.Executable(); err == nil {
		os.Remove(exe + ".old")
	}
	if os.Getenv(upgradeEnv) == "new" {
		os.Unsetenv(upgradeEnv)
	}
	if c, err := net.Dial("unixgram", os.Getenv("NOTIFY_SOCKET")); err == nil {
		c.Write([]byte("READY=1"))
		c.Close()
	}
}

// giveUp ends connections whose client takes no data for a minute, as iPXE does on its side
// (Entry.ipxe). The kernel alone tries for a quarter of an hour, and the web UI would say
// "loading" until then.
func giveUp(_, _ string, c syscall.RawConn) error {
	var err error
	if e := c.Control(func(fd uintptr) {
		err = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT, 60_000)
	}); e != nil {
		return e
	}
	return err
}

// handler serves the boot files, the web UI and its API.
func handler(app *webApp) http.Handler {
	mux := http.NewServeMux()
	app.register(mux)
	data := app.about.Data
	mux.HandleFunc("GET /boot.ipxe", func(w http.ResponseWriter, r *http.Request) {
		states, err := loadStates(app.db)
		s, err2 := loadSettings(app.db)
		var b bytes.Buffer
		n := app.net.Load()
		if err == nil && err2 == nil {
			for _, e := range app.upd.list() {
				if app.windowsProblem(e) != nil {
					delete(states, e.ID) // the web UI says why it is not in the menu
				}
			}
			err = writeMenu(&b, net.ParseIP(n.IP), n.base, app.upd.list(), data, menuOptions{states, s.MenuTimeout, s.SecureBoot, r.URL.Query().Has("own"), app.secureKey() != nil})
		}
		if err != nil || err2 != nil {
			slog.Error("menu", "err", err, "settings", err2)
			http.Error(w, "the menu failed, see the server log", http.StatusInternalServerError)
			return
		}
		w.Write(b.Bytes())
		app.clients.noteMenu(remoteIP(r))
		go app.paintAhead(remoteIP(r))
	})
	mux.HandleFunc("GET /splash.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(app.splashFor(r.URL.Query().Get("mac"), r.URL.Query().Has("again")))
	})
	mux.HandleFunc("GET /loading.png", func(w http.ResponseWriter, r *http.Request) {
		b, err := app.loadingFor(r.URL.Query().Get("mac"))
		if err != nil {
			slog.Warn("no picture of the loading screen", "err", err)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	})
	// The files of the installed version of an entry, with range requests (sanboot).
	mux.HandleFunc("GET /files/{id}/{path...}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		e := app.upd.entry(id)
		if e == nil {
			http.NotFound(w, r)
			return
		}
		name := r.PathValue("path")
		if e.iso != nil {
			var ok bool
			if name, ok = strings.CutPrefix(name, e.iso.stamp()+"/"); !ok { // of the ISO that was there before
				http.NotFound(w, r)
				return
			}
		}
		dir, file := os.DirFS(filepath.Join(data, "entries", e.files(), "current")), id+"/"+name
		if own := e.ownFile(name); own != nil {
			dir = own
		} else if uses := app.upd.entry(e.Uses); uses != nil {
			if own := uses.ownFile(name); own != nil {
				dir = own
			}
		}
		if e.Windows {
			dir = windowsFS{app, e.shareName(data), app.windowsBuild(e), e.isWindows11()}
		}
		if id == "start-system" {
			machine := r.URL.Query().Get("net")
			if app.clients.startAlone(remoteIP(r)) {
				machine = ""
			}
			dir = grubFS{dir, app.net.Load().base, machine}
		}
		if e.iso != nil && !e.Windows && e.ownFile(name) == nil {
			var err error
			if dir, err = e.iso.open(); err != nil {
				slog.Error("iso", "file", e.iso.Name, "err", err)
				http.NotFound(w, r)
				return
			}
			if e.iso.info != nil && e.iso.info.ESXi {
				dir = esxiFS{dir, "http://" + r.Host + "/files/" + id + "/" + e.iso.stamp()}
			}
		}
		sw, size := app.sendFile(w, r, dir, name, file)
		if r.Method == http.MethodGet && sw.status != http.StatusPartialContent {
			app.clients.served(remoteIP(r), file, sw.bytes, size)
		}
	})
	// asked by the menu (menu.go), without login: they can use up a wish but never set one
	mux.HandleFunc("GET /client/next", app.handleNext)
	mux.HandleFunc("GET /client/picked", app.handlePicked)
	mux.HandleFunc("GET /client/failed", app.handleFailed)
	mux.HandleFunc("GET /client/grub", app.handleGrub)
	mux.HandleFunc("GET /client/console", app.handleConsole)
	mux.HandleFunc("GET /client/watcher", app.handleWatcher)
	mux.HandleFunc("GET /client/linux", app.handleLinux)
	mux.HandleFunc("GET /client/timezone", app.handleTimezone)
	mux.HandleFunc("POST /client/install", app.handleInstaller)
	mux.HandleFunc("POST /client/report", app.handleReport)
	mux.HandleFunc("POST /client/hwtest", app.handleHWTest)
	mux.HandleFunc("POST /client/hardware", app.handleHardware)
	mux.HandleFunc("POST /client/key", app.handleHasKey)
	mux.HandleFunc("POST /client/disk", app.handleLocalDisk)
	mux.HandleFunc("GET /client/pxechamp.cer", app.handleCert)
	mux.HandleFunc("GET /client/mmx64.efi", app.handleMokManager)
	mux.HandleFunc("GET /client/uefi-shell", app.handleShellList)
	mux.HandleFunc("GET /client/freedos", app.handleDOS)
	mux.HandleFunc("GET /client/wimboot", func(w http.ResponseWriter, r *http.Request) { // for a Windows PE of the user
		http.ServeFileFS(w, r, embeddedFiles, "windows/wimboot")
	})
	mux.HandleFunc("GET /custom/uefi-shell/{file}", app.handleShellFile)
	mux.HandleFunc("GET /custom/freedos/{file}", app.handleDOSFile)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if _, err := getSetting(app.db, "admin_hash"); err != nil {
			slog.Error("healthz", "err", err)
			http.Error(w, "the database fails, see the server log", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok\n"))
	})
	return mux
}

// sendFile serves a file and notes in the log of the machine how that went; file is its name
// there. size: -1 = there is none.
func (app *webApp) sendFile(w http.ResponseWriter, r *http.Request, dir fs.FS, name, file string) (sw *statusWriter, size int64) {
	size = -1
	st, err := fs.Stat(dir, name)
	if err == nil {
		size = st.Size()
	}
	done := func(int64) {}
	// not a directory, nor a question whether the file has changed
	if r.Method == http.MethodGet && (err != nil || !st.IsDir()) && r.Header.Get("If-Modified-Since") == "" {
		done = app.clients.sending(remoteIP(r), "HTTP", file, size, r.Header.Get("Range") != "")
	}
	sw = &statusWriter{ResponseWriter: w, status: http.StatusOK}
	http.ServeFileFS(sw, r, dir, name)
	done(sw.bytes)
	return sw, size
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
	again  bool // a question that a machine repeats: not in the log
}

func (w *statusWriter) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }

func (w *statusWriter) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

// ReadFrom keeps sendfile: the kernel copies the files, not this process.
func (w *statusWriter) ReadFrom(r io.Reader) (int64, error) {
	n, err := io.Copy(w.ResponseWriter, r)
	w.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController flush (server-sent events).
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Hijack is for x/net/websocket, which does not know Unwrap.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

func logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		h.ServeHTTP(sw, r)
		level := slog.LevelInfo
		if sw.again {
			level = slog.LevelDebug
		}
		slog.Log(r.Context(), level, "http", "ip", remoteIP(r), "path", r.URL.Path, "status", sw.status, "bytes", sw.bytes)
	})
}
