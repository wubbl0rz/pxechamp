package server

import (
	"bytes"
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/ui"
	"golang.org/x/crypto/ssh"
)

// commit and buildTime are stamped in by scripts/build.sh (-ldflags -X).
var commit, buildTime string

// repo is where the source is.
const repo = "https://github.com/wubbl0rz/pxechamp"

type about struct {
	Listen string `json:"listen"`
	Data   string `json:"data"`
	PXE    bool   `json:"pxe"` // ProxyDHCP and TFTP run (dev builds: only with --interface)
}

// netInfo is the interface PXE clients are answered on and the base URL of the boot files.
type netInfo struct {
	Interface string `json:"interface"`
	IP        string `json:"ip"`
	Source    string `json:"source"` // flag (--interface), setting (web UI) or route (default route)
	base      string
}

type webApp struct {
	db         *sql.DB
	auth       *auth
	about      about
	upd        *updater
	clients    *clients
	isos       *isos
	plugins    *plugins
	share      *winShare
	consoles   *consoles
	net        atomic.Pointer[netInfo]
	zone       timezone
	installs   installs
	defaultsMu sync.Mutex        // one change of the defaults for Quick install at a time
	key        func() *ownKey    // see secureKey
	screenKey  func() ssh.Signer // nil = it can not be read or written
	sshHost    func() ssh.Signer // the host key for logins from a terminal, the same

	sshMu    sync.Mutex
	sshOn    net.Listener // nil = there is no machine to log in to (serveSSH)
	sshFails fails

	splashMu   sync.Mutex // one change of the splash pictures at a time
	shell, dos *toolBox

	upgradeMu sync.Mutex
	newer     *newRelease // nil = none is known (upgrade.go)
	// somebody clicked Look now
	askedForRelease bool

	// the PXE listeners: flagIface is --interface (it wins over the setting), startPXE starts
	// them on an interface and returns how to stop them (tests replace it)
	pxeMu     sync.Mutex
	flagIface string
	port      string
	startPXE  func(name string, ip net.IP, base string) (func(), error)
	stopPXE   func()

	// tests replace them
	sendWake func(ifname string, macs ...string) error
	search   func(ifname string, quiet bool) ([]neighbour, *net.IPNet, error)
	findMu   sync.Mutex // one search at a time
	findAt   time.Time  // when the last one began
	findEnd  time.Time  // and ended
	findOn   string     // on which interface
	findSaid string     // what the log has about it
	large    string     // the network that warnLarge has warned of (pxeMu)
}

// newWebApp opens the database in the data directory and logs the setup code when needed.
// password: set as the admin password when none is (dev builds: "dev"), "" = setup code.
func newWebApp(ab about, entries []*Entry, password string) (*webApp, error) {
	if err := os.MkdirAll(ab.Data, 0o755); err != nil {
		return nil, err
	}
	db, err := openDB(filepath.Join(ab.Data, "pxechamp.db"))
	if err != nil {
		return nil, err
	}
	a, err := newAuth(db, password)
	if err != nil {
		return nil, err
	}
	upd, err := newUpdater(db, ab.Data, entries)
	if err != nil {
		return nil, err
	}
	_, port, _ := net.SplitHostPort(ab.Listen)
	cs, err := newClients(db, upd.ev)
	if err != nil {
		return nil, err
	}
	upd.gone = cs.takeBack
	if err := os.MkdirAll(themeDir(ab.Data), 0o755); err != nil { // there to copy into
		slog.Error("theme", "err", err)
	}
	app := &webApp{db: db, auth: a, about: ab, upd: upd, clients: cs, isos: newISOs(db, ab.Data, upd), plugins: newPlugins(ab.Data, upd, entries), consoles: cs.consoles, installs: installs{runs: map[string]*installRun{}, gave: map[string]int64{}}, port: port, share: newWinShare(ab.Data),
		screenKey: sshKeyFile(ab.Data, screenKeyFile, "the screen of Linux can not be shown"),
		sshHost:   sshKeyFile(ab.Data, sshHostFile, "nobody can log in from a terminal"),
		sendWake:  sendWake,
		search:    search,
		key: sync.OnceValue(func() *ownKey {
			k, err := loadKey(ab.Data)
			if err != nil {
				slog.Error("no Secure Boot key: machines boot without it, but none can be enrolled until this is repaired and PXEChamp restarted", "err", err)
				return nil
			}
			return k
		})}
	app.startPXE = func(name string, ip net.IP, base string) (func(), error) {
		return startPXE(name, ip, base, func() string { return uefiFile(db) }, app.ownIPXE, cs)
	}
	return app, nil
}

// applyInterface picks the interface (--interface, the setting, the default route) and
// (re)starts the PXE listeners on it.
func (app *webApp) applyInterface() error {
	app.pxeMu.Lock()
	defer app.pxeMu.Unlock()
	n := &netInfo{Interface: app.flagIface, Source: "flag"}
	if n.Interface == "" {
		n.Interface, n.Source = settingOr(app.db, "interface", ""), "setting"
	}
	if n.Interface == "" {
		var err error
		if n.Interface, err = defaultInterface(); err != nil {
			return err
		}
		n.Source = "route"
	}
	own, err := interfaceNet(n.Interface)
	if err != nil {
		return err
	}
	ip := own.IP
	n.IP, n.base = ip.String(), "http://"+ip.String()
	if app.port != "80" {
		n.base += ":" + app.port
	}
	if app.stopPXE != nil {
		app.stopPXE()
		app.stopPXE = nil
	}
	if app.about.PXE {
		if app.stopPXE, err = app.startPXE(n.Interface, ip, n.base); err != nil {
			return err
		}
	}
	app.net.Store(n)
	slog.Info("pxe", "interface", n.Interface, "ip", n.IP, "from", n.Source, "on", app.about.PXE)
	app.warnLarge(n.Interface, own)
	return nil
}

// followAddress moves on when the address of the interface has changed (a new DHCP lease).
func (app *webApp) followAddress() {
	n := app.net.Load()
	if ip, err := interfaceIP(n.Interface); err != nil || ip.String() == n.IP {
		return
	}
	if err := app.applyInterface(); err != nil {
		slog.Error("pxe", "interface", n.Interface, "err", err)
	}
}

// register adds the API and the web UI to mux.
func (app *webApp) register(mux *http.ServeMux) {
	a, api := app.auth, http.NewServeMux()
	api.HandleFunc("GET /api/auth", a.handleState)
	api.HandleFunc("POST /api/setup", a.handleSetup)
	api.HandleFunc("POST /api/login", a.handleLogin)
	api.HandleFunc("POST /api/logout", a.handleLogout)
	api.HandleFunc("PUT /api/password", a.protect(a.handlePassword))
	api.HandleFunc("GET /api/tokens", a.protect(a.handleTokens))
	api.HandleFunc("POST /api/tokens", a.protect(a.handleNewToken))
	api.HandleFunc("DELETE /api/tokens/{id}", a.protect(a.handleDeleteToken))
	api.HandleFunc("GET /api/state", a.protect(app.handleState))
	api.HandleFunc("GET /api/v1/images", a.protect(app.handleImages))
	api.HandleFunc("GET /api/v1/events", a.protect(app.handleEvents))
	api.HandleFunc("PUT /api/entries/{id}", a.protect(app.handleEntry))
	api.HandleFunc("POST /api/v1/images/{id}/update", a.protect(app.handleUpdate))
	api.HandleFunc("POST /api/v1/images/update", a.protect(func(w http.ResponseWriter, r *http.Request) {
		app.upd.enqueueEnabled(false)
		w.WriteHeader(http.StatusNoContent)
	}))
	api.HandleFunc("GET /api/v1/machines", a.protect(app.handleClients))
	api.HandleFunc("GET /api/v1/machines/{mac}", a.protect(app.handleClientDetails))
	api.HandleFunc("GET /api/v1/machines/{mac}/log", a.protect(app.handleClientLog))
	api.HandleFunc("GET /api/v1/machines/{mac}/logs/{log}", a.protect(app.handleOldLog))
	api.HandleFunc("DELETE /api/logs", a.protect(app.handleDeleteLogs))
	api.HandleFunc("GET /api/log", a.protect(handleServerLog))
	api.HandleFunc("GET /api/clients/{mac}/messages", a.protect(app.handleMessages))
	api.HandleFunc("PUT /api/v1/machines/{mac}", a.protect(app.handleClient))
	api.HandleFunc("POST /api/clients", a.protect(app.handleAddClient))
	api.HandleFunc("GET /api/clients/find", a.protect(app.handleFind))
	api.HandleFunc("POST /api/clients/find", a.protect(app.handleFind))
	api.HandleFunc("DELETE /api/clients/{mac}", a.protect(app.handleRemoveClient))
	api.HandleFunc("GET /api/clients/{mac}/screen", a.protect(app.handleScreen))
	api.HandleFunc("POST /api/clients/{mac}/keys", a.protect(app.handleKeys))
	api.HandleFunc("POST /api/clients/{mac}/start", a.protect(app.handleStartFound))
	api.HandleFunc("GET /api/clients/{mac}/shell", a.protect(app.handleShell))
	api.HandleFunc("GET /api/clients/{mac}/file", a.protect(app.handleFile))
	api.HandleFunc("POST /api/v1/machines/{mac}/now", a.protect(app.handleBootNow))
	api.HandleFunc("POST /api/v1/machines/{mac}/restart", a.protect(app.handleRestart))
	api.HandleFunc("POST /api/v1/machines/{mac}/wake", a.protect(app.handleWake))
	api.HandleFunc("GET /api/install/plans", a.protect(app.handlePlanOffer))
	api.HandleFunc("POST /api/install/plans", a.protect(app.handlePlan))
	api.HandleFunc("GET /api/install/{mac}", a.protect(app.handleInstallStatus))
	api.HandleFunc("PUT /api/install/{mac}", a.protect(app.handleInstallAnswers))
	api.HandleFunc("GET /api/install/defaults", a.protect(app.handleInstallDefaults))
	api.HandleFunc("PUT /api/install/defaults", a.protect(app.handleSaveInstallDefaults))
	api.HandleFunc("POST /api/install/keys", a.protect(app.handleAddKey))
	api.HandleFunc("DELETE /api/install/keys/{fingerprint}", a.protect(app.handleDeleteKey))
	api.HandleFunc("POST /api/install/scripts", a.protect(app.handleSaveScript))
	api.HandleFunc("PUT /api/install/scripts/{id}", a.protect(app.handleSaveScript))
	api.HandleFunc("DELETE /api/install/scripts/{id}", a.protect(app.handleDeleteScript))
	api.HandleFunc("PUT /api/install/windows-defaults", a.protect(app.handleSaveWindowsDefaults))
	api.HandleFunc("POST /api/install/answer-files", a.protect(app.handleAddAnswerFile))
	api.HandleFunc("DELETE /api/install/answer-files/{id}", a.protect(app.handleDeleteAnswerFile))
	api.HandleFunc("PUT /api/settings", a.protect(app.handleSettings))
	api.HandleFunc("POST /api/upgrade", a.protect(app.handleUpgrade))
	api.HandleFunc("POST /api/upgrade/look", a.protect(app.handleLook))
	api.HandleFunc("POST /api/splash", a.protect(app.handleSplashUpload))
	api.HandleFunc("GET /api/splash/{name}", a.protect(app.handleSplashGet))
	api.HandleFunc("PUT /api/splash/{name}", a.protect(app.handleSplash))
	api.HandleFunc("DELETE /api/splash/{name}", a.protect(app.handleSplashDelete))
	api.HandleFunc("GET /api/themes/{name}", a.protect(app.handleTheme))
	app.registerISOs(api)
	app.registerToolFiles(api)
	app.registerDrivers(api)
	app.registerDev(mux, api)
	api.HandleFunc("/api/", a.protect(func(w http.ResponseWriter, r *http.Request) {
		problem(w, http.StatusNotFound, "no such API endpoint")
	}))
	// CSRF: writing requests only from this origin (Sec-Fetch-Site / Origin)
	mux.Handle("/api/", http.NewCrossOriginProtection().Handler(api))
	mux.Handle("/", spa(webFS))
}

// menuItem is a choice of the boot menu.
type menuItem struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// entryJSON is an entry as the web UI sees it.
type entryJSON struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Category  string   `json:"category"`
	Tags      []string `json:"tags,omitempty"`
	Always    bool     `json:"always,omitempty"` // nobody can turn it off
	Arch      []string `json:"arch"`
	Downloads bool     `json:"downloads"` // boots files that are downloaded
	Kernel    bool     `json:"kernel"`    // takes extra kernel arguments
	// the choices to pick as a next boot, when it asks for one in the menu
	Variants []menuItem   `json:"variants,omitempty"`
	Advanced []menuItem   `json:"advanced,omitempty"` // its options in the advanced view
	Systems  []systemJSON `json:"systems,omitempty"`  // its options with a file: which ones to download
	entryState
	Own          string         `json:"own,omitempty"`  // not built in: plugin (DATA/custom/image-plugins/ID) or iso
	ISO          string         `json:"iso,omitempty"`  // the file in DATA/custom/isos that it boots, see isoJSON
	Same         string         `json:"same,omitempty"` // of an ISO: the entry with the same system
	InstalledAt  *time.Time     `json:"installed_at"`
	CheckedAt    *time.Time     `json:"checked_at"`
	Status       string         `json:"status"` // off, ok, pick (no system is picked), pending (never updated), queued, updating, failed
	Progress     *progressEvent `json:"progress"`
	Files        string         `json:"files"`                   // the entry whose files it boots, mostly itself
	DownloadSize int64          `json:"download_size,omitempty"` // bytes of a big download, about
	Note         string         `json:"note,omitempty"`          // to know before turning it on
	Login        string         `json:"login,omitempty"`
	Languages    []string       `json:"languages,omitempty"` // to pick one of
	Language     string         `json:"language,omitempty"`  // the picked one, or the first
	Added        []languageJSON `json:"added,omitempty"`     // the languages that are on
	Problem      string         `json:"problem,omitempty"`   // on and downloaded, but not in the menu
	Warning      string         `json:"warning,omitempty"`   // in the menu, but not right for every machine
	SecureBoot   bool           `json:"secure_boot"`         // starts with Secure Boot on
	Screen       string         `json:"screen"`              // yes, graphical or no: the web UI can show its screen
}

type systemJSON struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	File        string     `json:"file"` // as in the progress
	Size        int64      `json:"size"` // about, until it is there
	Picked      bool       `json:"picked"`
	InstalledAt *time.Time `json:"installed_at"` // when it was downloaded
}

func unixTime(s int64) *time.Time {
	if s == 0 {
		return nil
	}
	t := time.Unix(s, 0).UTC()
	return &t
}

func (app *webApp) handleImages(w http.ResponseWriter, r *http.Request) {
	states, err := loadStates(app.db)
	if err != nil {
		internal(w, err)
		return
	}
	entries := []entryJSON{}
	all := app.upd.list()
	for _, e := range menuOrder(all) {
		if e.ID != e.base() { // it is below its image
			continue
		}
		// the state of the files it boots; nothing while it is off, even when another one keeps them
		var st entryState
		if states[e.ID].Enabled {
			st = states[e.files()]
		}
		if e.system != nil && st.Enabled { // of its own file, not of all systems
			if f, err := os.Stat(filepath.Join(app.about.Data, "entries", e.files(), "current", e.system.File)); err == nil {
				st.Size, st.InstalledAt = f.Size(), f.ModTime().Unix()
			} else {
				st.Version, st.Size, st.InstalledAt = "", 0, 0
			}
		}
		if u := app.upd.entry(e.Uses); u != nil && e.system == nil { // the systems of Quick install are not its files
			for _, o := range u.Options {
				if f, err := os.Stat(filepath.Join(app.about.Data, "entries", u.ID, "current", o.File)); o.File != "" && err == nil {
					st.Size = max(st.Size-f.Size(), 0)
				}
			}
		}
		st.Enabled, st.Args = states[e.ID].Enabled, states[e.ID].Args
		j := entryJSON{ID: e.ID, Name: e.Name, Category: e.Category, Tags: e.Tags, Always: e.Always, Arch: e.Arch, Files: e.files(), Downloads: e.downloads(), Kernel: e.takesArgs(),
			DownloadSize: e.Size, Note: e.Note, Login: e.Login, SecureBoot: e.signed(app.about.Data), Screen: cmp.Or(e.Screen, "no"), entryState: st, InstalledAt: unixTime(st.InstalledAt), CheckedAt: unixTime(st.CheckedAt)}
		j.Languages, j.Language = e.Languages, states[e.ID].language(e)
		if e.Languages != nil {
			app.addLanguages(&j, spoken(all, states, e), states)
			st = j.entryState
		}
		if !st.Enabled && e.system == nil && installed(app.about.Data, e.files()) != "" { // another image has loaded them
			j.DownloadSize = 0
		}
		winThere := e.Windows && st.Enabled && (st.Version != "" || e.iso != nil)
		for _, o := range append([]*Entry{e}, spoken(all, states, e)...) {
			if err := app.windowsProblem(o); err != nil && winThere {
				j.Problem = err.Error()
			}
		}
		if e.plugin {
			j.Own, j.Warning = "plugin", e.warning
		}
		if e.iso != nil {
			j.Own = "iso"
			j.ISO, j.Size, j.Same, j.Warning = e.iso.Name, e.iso.size, e.iso.info.Same, strings.Join(e.iso.info.Warnings, " ")
			if e.iso.info.CD != nil && !e.iso.info.ESXi {
				j.Warning = e.iso.info.verdict()
			}
		}
		if winThere && len(missingDrivers(app.about.Data)) > 0 {
			j.Warning = "Drivers from Microsoft could not be downloaded, for Realtek 10 GbE cards (RTL8127) or virtual machines (VirtIO). Without its driver a machine can't start the setup. The next update tries again."
		}
		picked := e.picked(states[e.ID].Picked)
		for _, o := range e.Options {
			if o.File != "" && o.Entry == "" {
				s := systemJSON{ID: o.id(), Name: o.Name, File: o.File, Size: o.Size, Picked: slices.Contains(picked, o)}
				if f, err := os.Stat(filepath.Join(app.about.Data, "entries", e.ID, "current", o.File)); err == nil {
					s.Size, s.InstalledAt = f.Size(), unixTime(f.ModTime().Unix())
				}
				j.Systems = append(j.Systems, s)
			}
		}
		langs := []*Entry{e}
		if on := startable(all, states, e, app.about.Data); len(on) > 0 {
			langs = on
		}
		choices, def := allChoices(langs, states, app.about.Data)
		for _, c := range choices {
			if i := (menuItem{c.id, c.name}); def < 0 {
				j.Advanced = append(j.Advanced, i)
			} else if len(choices) > 1 {
				j.Variants = append(j.Variants, i)
			}
		}
		if j.Status == "" { // not that of a language
			j.Status, j.Progress = app.imageStatus(e, st, states[e.ID])
		}
		entries = append(entries, j)
	}
	writeJSON(w, map[string]any{"images": entries, "isos": app.isos.list(), "plugins": app.plugins.faults()})
}

// imageStatus returns the status of e and the progress of its update. st: with the state of the files it boots.
func (app *webApp) imageStatus(e *Entry, st, own entryState) (string, *progressEvent) {
	run, prog := app.upd.status(e.files())
	switch {
	case !st.Enabled:
		return "off", nil
	case run != "":
		return run, prog
	case !e.wanted(own):
		return "pick", nil
	case st.Error != "":
		return "failed", nil
	case st.Version == "" && e.downloads():
		return "pending", nil
	}
	return "ok", nil
}

// handleState answers what else the web UI shows, for it alone: the settings and the server.
func (app *webApp) handleState(w http.ResponseWriter, r *http.Request) {
	s, err := loadSettings(app.db)
	if err != nil {
		internal(w, err)
		return
	}
	logs, err := app.clients.logSize()
	if err != nil {
		internal(w, err)
		return
	}
	free, total := diskSpace(app.about.Data)
	c := commit
	if c == "" {
		c = version()
	}
	fingerprint := ""
	if k := app.secureKey(); k != nil {
		fingerprint = k.fingerprint()
	}
	writeJSON(w, map[string]any{
		"server": map[string]any{"listen": app.about.Listen, "data": app.about.Data, "pxe": app.about.PXE, "net": app.net.Load(), "base": app.net.Load().base, "interfaces": interfaces()},
		"free":   free, "total": total, "logs": logs, "settings": s, "splash": app.splashList(), "themes": themes(app.about.Data), "secure_boot_key": fingerprint, "upgrade": app.upgradeState(),
		"build": map[string]any{"version": version(), "commit": c, "time": buildTime, "dev": devBuild, "slim": slim},
	})
}

// eventStream starts an answer of server-sent events.
func eventStream(w http.ResponseWriter) *http.ResponseController {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // else an nginx in front keeps the events until it has some KB
	return http.NewResponseController(w)
}

// handleEvents streams server-sent events: progress (per entry), images (reload /api/v1/images; the web UI
// reloads /api/state too, so a change of the settings sends it as well), run (an update finished), machine
// (reload /api/v1/machines), ping (the stream is alive: the page starts a new one when nothing came for a
// while, see store.svelte.js). Scripts get them all, so openapi.yaml has them all.
func (app *webApp) handleEvents(w http.ResponseWriter, r *http.Request) {
	c, done := app.upd.ev.subscribe()
	defer done()
	rc := eventStream(w)
	const pingEvent = "event: ping\ndata: {}\n\n"
	io.WriteString(w, pingEvent)
	rc.Flush()
	ping := time.NewTicker(10 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-c:
			io.WriteString(w, msg)
		case <-ping.C:
			if token := bearer(r); token != "" {
				if _, err := app.auth.findToken(token); err != nil { // deleted or expired meanwhile
					return
				}
			}
			io.WriteString(w, pingEvent)
		}
		if rc.Flush() != nil {
			return
		}
	}
}

// entryOr404 returns the entry of the path, or answers 404.
func (app *webApp) entryOr404(w http.ResponseWriter, r *http.Request) *Entry {
	e := app.upd.entry(r.PathValue("id"))
	if e == nil {
		problem(w, http.StatusNotFound, "no image "+r.PathValue("id"))
	}
	return e
}

// checkArgs refuses kernel arguments that would break the line. iPXE splits it at spaces,
// whatever the quotes say, and takes ||, && and ; as the end of the command and # as a comment.
// For the kernel " holds a value with spaces together: an open one swallows the rest.
func checkArgs(args string) error {
	switch {
	case strings.ContainsFunc(args, func(r rune) bool { return r < ' ' || r == 0x7f }):
		return errors.New("the kernel arguments hold a line break, a tab or another control character")
	case strings.ContainsFunc(args, func(r rune) bool { return r > 0x7f }):
		return errors.New("the kernel arguments hold a character that is not ASCII, like ä or a typographic quote")
	case strings.Count(args, `"`)%2 != 0:
		return errors.New(`the kernel arguments hold a " without its partner`)
	case strings.Contains(args, "{{") || slices.ContainsFunc(strings.Fields(args), func(w string) bool { return w == "||" || w == "&&" || w == ";" || w[0] == '#' }):
		return errors.New("the kernel arguments hold ||, &&, ;, # or {{, which would break the boot menu")
	case len(args) > 1024:
		return errors.New("the kernel arguments are longer than 1024 characters")
	}
	return nil
}

// handleEntry turns an entry on or off, sets its extra kernel arguments and what it downloads.
func (app *webApp) handleEntry(w http.ResponseWriter, r *http.Request) {
	e := app.entryOr404(w, r)
	var req struct {
		Enabled *bool    `json:"enabled"`
		Args    *string  `json:"args"`
		Picked  []string `json:"picked"` // the systems to download, all of them
		Add     string   `json:"add"`    // or one more, or one less: two clicks at once lose none
		Remove  string   `json:"remove"`

		Language       string `json:"language"`        // of a Windows: one more, or the first while it is off
		RemoveLanguage string `json:"remove_language"` // but not the last one
	}
	if e == nil || !readJSON(w, r, &req) {
		return
	}
	if e.ID != e.base() {
		problem(w, http.StatusNotFound, "no image "+e.ID)
		return
	}
	if req.Language != "" {
		if !slices.Contains(e.Languages, req.Language) {
			problem(w, http.StatusBadRequest, e.Name+" is not there in the language "+req.Language)
			return
		}
		if err := app.upd.speak(e, req.Language); err != nil {
			internal(w, err)
			return
		}
	}
	if req.RemoveLanguage != "" {
		if err := app.upd.forget(e, req.RemoveLanguage); errors.As(err, &refused{}) {
			problem(w, http.StatusConflict, err.Error())
			return
		} else if err != nil {
			internal(w, err)
			return
		}
	}
	if req.Args != nil {
		if !e.takesArgs() {
			problem(w, http.StatusBadRequest, e.Name+" takes no kernel arguments")
			return
		}
		if err := e.checkArgs(strings.TrimSpace(*req.Args)); err != nil {
			problem(w, http.StatusBadRequest, err.Error())
			return
		}
		args := strings.Join(strings.Fields(*req.Args), " ")
		if _, err := app.db.Exec(`UPDATE entries SET args = NULLIF(?, '') WHERE id = ?`, args, e.ID); err != nil {
			internal(w, err)
			return
		}
		app.upd.ev.send("images", nil)
	}
	if req.Picked != nil || req.Add != "" || req.Remove != "" {
		for _, id := range slices.Concat(req.Picked, strings.Fields(req.Add), strings.Fields(req.Remove)) {
			if !slices.ContainsFunc(e.Options, func(o Option) bool { return o.File != "" && o.Entry == "" && o.id() == id }) {
				problem(w, http.StatusBadRequest, e.Name+" has no system "+id)
				return
			}
		}
		if err := app.upd.pick(e, func(picked []string) []string {
			if req.Picked != nil { // one with an entry of its own is not in this list
				picked = append(slices.DeleteFunc(slices.Clone(picked), func(id string) bool {
					return !slices.ContainsFunc(e.Options, func(o Option) bool { return o.Entry != "" && o.id() == id })
				}), req.Picked...)
			}
			picked = slices.DeleteFunc(slices.Clone(picked), func(id string) bool { return id == req.Add || id == req.Remove })
			return append(picked, strings.Fields(req.Add)...)
		}); err != nil {
			internal(w, err)
			return
		}
	}
	if req.Enabled != nil {
		if e.Always && !*req.Enabled {
			problem(w, http.StatusBadRequest, e.Name+" is always on")
			return
		}
		if e.iso != nil && !*req.Enabled {
			problem(w, http.StatusBadRequest, e.Name+" is in the menu as long as its ISO is there")
			return
		}
		if err := app.upd.turn(e, *req.Enabled); err != nil {
			internal(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (app *webApp) handleUpdate(w http.ResponseWriter, r *http.Request) {
	e := app.entryOr404(w, r)
	if e == nil {
		return
	}
	states, err := loadStates(app.db)
	on := []*Entry{e}
	if e.Languages != nil && e.ID == e.base() {
		on = spoken(app.upd.list(), states, e)
	}
	switch {
	case err != nil:
		internal(w, err)
	case !e.downloads():
		problem(w, http.StatusBadRequest, e.Name+" has nothing to download")
	case len(on) == 0 || !states[on[0].ID].Enabled:
		problem(w, http.StatusConflict, e.Name+" is off: turn it on first")
	case !on[0].wanted(states[on[0].ID]):
		problem(w, http.StatusConflict, e.Name+" has no system picked: pick one first")
	default:
		for _, o := range on {
			app.upd.enqueue(o.ID)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// settings are the server settings of the web UI.
type settings struct {
	UpdateTime  string `json:"update_time"`       // HH:MM, daily
	MenuTimeout int    `json:"menu_timeout"`      // seconds, 0 = wait forever
	Interface   string `json:"interface"`         // "" = the interface of the default route
	WindowsPort int    `json:"windows_port"`      // of the share Windows Setup reads from
	SecureBoot  bool   `json:"secure_boot"`       // UEFI machines get the signed iPXE
	LinuxScreen bool   `json:"linux_screen"`      // a Linux shows its screen in the web UI (linuxscreen.go)
	WebAddress  string `json:"web_address"`       // for the QR codes, "" = the address the machines use (webURL)
	Releases    bool   `json:"look_for_releases"` // of PXEChamp, once a day (upgrade.go)
	KeepLogs    int    `json:"keep_logs"`         // days, 0 = for ever (logs.go)
	Machines    bool   `json:"automatic_scan"`    // also while nobody has Add machine open (find.go)
	ScanEvery   int    `json:"scan_every"`        // seconds
	NoTPM       bool   `json:"windows_no_tpm"`    // Windows 11 leaves out checks of the PC (windowsFS)
	ZeroTouch   bool   `json:"zero_touch"`        // machines may be installed with nobody there (zerotouch.go)
	PlanHours   int    `json:"zero_touch_hours"`  // so long they may start for it
}

func settingOr(db *sql.DB, key, def string) string {
	if v, err := getSetting(db, key); err == nil && v != "" {
		return v
	}
	return def
}

func loadSettings(db *sql.DB) (settings, error) {
	t, err := strconv.Atoi(settingOr(db, "menu_timeout", "5"))
	p, err2 := strconv.Atoi(settingOr(db, "windows_port", "445"))
	k, err3 := strconv.Atoi(settingOr(db, "keep_logs", "30"))
	machines, every := automaticScan(db)
	return settings{settingOr(db, "update_time", "04:00"), t, settingOr(db, "interface", ""), p, secureBoot(db), linuxScreen(db), settingOr(db, "web_address", ""), lookForReleases(db), k, machines, int(every.Seconds()), noTPM(db), zeroTouch(db), planHours(db)}, errors.Join(err, err2, err3)
}

// secureBoot is the setting Secure Boot, on until somebody turns it off.
func secureBoot(db *sql.DB) bool { return settingOr(db, "secure_boot", "true") == "true" }

// noTPM is the setting Windows 11 on a PC without TPM 2.0, off until somebody turns it on.
func noTPM(db *sql.DB) bool { return settingOr(db, "windows_no_tpm", "false") == "true" }

// uefiFile is the boot file of UEFI machines.
func uefiFile(db *sql.DB) string {
	if secureBoot(db) {
		return signedShim
	}
	return "snponly.efi"
}

func (app *webApp) handleSettings(w http.ResponseWriter, r *http.Request) {
	old, err := loadSettings(app.db)
	if err != nil {
		internal(w, err)
		return
	}
	s := settings{WindowsPort: old.WindowsPort, SecureBoot: old.SecureBoot, LinuxScreen: old.LinuxScreen, WebAddress: old.WebAddress, Releases: old.Releases, KeepLogs: old.KeepLogs, Machines: old.Machines, ScanEvery: old.ScanEvery, NoTPM: old.NoTPM, ZeroTouch: old.ZeroTouch, PlanHours: old.PlanHours}
	if !readJSON(w, r, &s) {
		return
	}
	switch {
	case !hhmm.MatchString(s.UpdateTime):
		problem(w, http.StatusBadRequest, "the update time is not HH:MM")
		return
	case s.MenuTimeout < 0 || s.MenuTimeout > 3600:
		problem(w, http.StatusBadRequest, "the menu timeout is not 0 to 3600 seconds")
		return
	case s.WindowsPort < 1 || s.WindowsPort > 65535:
		problem(w, http.StatusBadRequest, "the port of the Windows share is not 1 to 65535")
		return
	case !slices.Contains([]int{0, 7, 30, 90}, s.KeepLogs):
		problem(w, http.StatusBadRequest, "logs are kept for 7, 30 or 90 days, or 0: for ever")
		return
	case s.ScanEvery < 30 || s.ScanEvery > 86400:
		problem(w, http.StatusBadRequest, "PXEChamp looks for machines every 30 to 86400 seconds")
		return
	case s.PlanHours < 1 || s.PlanHours > 720:
		problem(w, http.StatusBadRequest, "plans of zero touch end after 1 to 720 hours")
		return
	case s.Interface != old.Interface && app.flagIface != "":
		problem(w, http.StatusConflict, "the interface is set with --interface, so it can't be changed here")
		return
	}
	if s.Interface != "" && app.flagIface == "" {
		if _, err := interfaceIP(s.Interface); err != nil {
			problem(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	var bad fieldErrors
	s.WebAddress, err = cleanWebAddress(s.WebAddress)
	if bad.add("web_address", err); bad.refused(w) {
		return
	}
	for k, v := range map[string]string{"update_time": s.UpdateTime,
		"menu_timeout": strconv.Itoa(s.MenuTimeout), "interface": s.Interface, "windows_port": strconv.Itoa(s.WindowsPort), "secure_boot": strconv.FormatBool(s.SecureBoot),
		"linux_screen": strconv.FormatBool(s.LinuxScreen), "web_address": s.WebAddress, "look_for_releases": strconv.FormatBool(s.Releases), "keep_logs": strconv.Itoa(s.KeepLogs),
		"automatic_scan": strconv.FormatBool(s.Machines), "scan_every": strconv.Itoa(s.ScanEvery), "windows_no_tpm": strconv.FormatBool(s.NoTPM), "zero_touch": strconv.FormatBool(s.ZeroTouch), "zero_touch_hours": strconv.Itoa(s.PlanHours)} {
		if err = setSetting(app.db, k, v); err != nil {
			break
		}
	}
	if !s.ZeroTouch { // also when something could not be saved
		app.dropPlans()
	}
	if err != nil {
		internal(w, err)
		return
	}
	if s.KeepLogs != old.KeepLogs {
		app.clients.mu.Lock()
		err := app.clients.pruneLogs(maxLogBytes)
		app.clients.mu.Unlock()
		if err != nil {
			internal(w, err)
			return
		}
	}
	if s.UpdateTime != old.UpdateTime {
		app.upd.reschedule()
	}
	if s.Releases && !old.Releases {
		go app.lookForRelease()
	}
	if s.SecureBoot && !old.SecureBoot {
		app.upd.enqueueNoShim()
	}
	if s.Interface != old.Interface && app.flagIface == "" {
		if err := app.applyInterface(); err != nil { // back to the one that worked
			setSetting(app.db, "interface", old.Interface)
			app.applyInterface()
			problem(w, http.StatusBadRequest, "PXE on "+s.Interface+": "+err.Error())
			return
		}
	}
	app.upd.ev.send("images", nil)
	w.WriteHeader(http.StatusNoContent)
}

// interfaces are the names of the interfaces with an IPv4 address, for the interface setting.
func interfaces() []string {
	list, _ := net.Interfaces()
	names := []string{}
	for _, i := range list {
		if i.Flags&net.FlagLoopback == 0 && i.Flags&net.FlagUp != 0 {
			if _, err := interfaceIP(i.Name); err == nil {
				names = append(names, i.Name)
			}
		}
	}
	return names
}

// Splash pictures: the built-in ones and PNGs in DATA/splash. The setting "splash" lists those
// that are on, one of them at random per boot.
const (
	maxSplash      = 4 << 20
	maxSplashCount = 50
)

// builtinSplash are the built-in pictures (scripts/splash.sh). An upload always ends in .png,
// so the names cannot clash.
var builtinSplash = []string{"Midnight", "Champ", "Network", "Weeb", "Cats"}

var splashName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}\.png$`)

type splashPic struct {
	Name    string `json:"name"`
	Size    int    `json:"size"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	BuiltIn bool   `json:"built_in"`
	On      bool   `json:"on"`
}

func (app *webApp) splashDir() string { return filepath.Join(app.about.Data, "splash") }

// splashList returns the built-in pictures, then the uploaded ones that are PNGs (a crash may
// leave a broken one). Never chosen: the uploaded ones are on. None on: Midnight is.
func (app *webApp) splashList() []splashPic {
	var pics []splashPic
	for _, name := range builtinSplash {
		pics = append(pics, splashPic{Name: name, Size: len(builtinPic(name)), Width: 1024, Height: 768, BuiltIn: true})
	}
	files, _ := filepath.Glob(filepath.Join(app.splashDir(), "*.png"))
	for _, name := range files {
		f, err := os.Open(name)
		if err != nil {
			continue
		}
		st, err := f.Stat()
		cfg, err2 := png.DecodeConfig(f)
		f.Close()
		if err == nil && err2 == nil {
			pics = append(pics, splashPic{Name: filepath.Base(name), Size: int(st.Size()), Width: cfg.Width, Height: cfg.Height})
		}
	}
	chosen := strings.Split(settingOr(app.db, "splash", ""), "/")
	for i, p := range pics {
		pics[i].On = slices.Contains(chosen, p.Name) || chosen[0] == "" && !p.BuiltIn
	}
	if len(splashOn(pics)) == 0 {
		pics[0].On = true
	}
	return pics
}

// splashOn returns the names of the pictures that are on.
func splashOn(pics []splashPic) []string {
	var on []string
	for _, p := range pics {
		if p.On {
			on = append(on, p.Name)
		}
	}
	return on
}

func (app *webApp) setSplash(on []string) error {
	return setSetting(app.db, "splash", strings.Join(on, "/"))
}

func builtinPic(name string) []byte {
	b, _ := fs.ReadFile(embeddedFiles, "splash/"+name+".png")
	return b
}

// randomSplash returns the name of one of the pictures that are on.
func (app *webApp) randomSplash() string {
	on := splashOn(app.splashList())
	return on[rand.IntN(len(on))]
}

func (app *webApp) splashFile(name string) []byte {
	if b, err := os.ReadFile(filepath.Join(app.splashDir(), name)); err == nil {
		return b
	}
	if b := builtinPic(name); b != nil {
		return b
	}
	return builtinPic("Midnight") // the file was deleted just now
}

// handleSplash turns a picture on or off.
func (app *webApp) handleSplash(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On bool `json:"on"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	app.splashMu.Lock()
	defer app.splashMu.Unlock()
	pics := app.splashList()
	i := slices.IndexFunc(pics, func(p splashPic) bool { return p.Name == r.PathValue("name") })
	if i < 0 {
		problem(w, http.StatusNotFound, "no picture "+r.PathValue("name"))
		return
	}
	pics[i].On = req.On
	on := splashOn(pics)
	if len(on) == 0 {
		problem(w, http.StatusConflict, "One picture has to stay on: turn on another one first")
		return
	}
	if err := app.setSplash(on); err != nil {
		internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (app *webApp) handleSplashUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSplash+64<<10)
	f, hdr, err := r.FormFile("file")
	if err != nil {
		problem(w, http.StatusBadRequest, "no picture: "+err.Error())
		return
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSplash+1))
	if err != nil {
		problem(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	switch {
	case len(b) > maxSplash:
		problem(w, http.StatusRequestEntityTooLarge, "the picture is larger than "+ui.Bytes(maxSplash))
		return
	case err != nil:
		problem(w, http.StatusBadRequest, "not a PNG picture")
		return
	case cfg.Width > 4096 || cfg.Height > 4096:
		problem(w, http.StatusBadRequest, fmt.Sprintf("the picture is %d×%d, at most 4096×4096 please", cfg.Width, cfg.Height))
		return
	}
	app.splashMu.Lock()
	defer app.splashMu.Unlock()
	files, _ := filepath.Glob(filepath.Join(app.splashDir(), "*.png"))
	if len(files) >= maxSplashCount {
		problem(w, http.StatusConflict, fmt.Sprintf("there are %d pictures already, delete one first", len(files)))
		return
	}
	name := strings.Trim(regexp.MustCompile(`[^A-Za-z0-9._-]+`).ReplaceAllString(strings.TrimSuffix(filepath.Base(hdr.Filename), filepath.Ext(hdr.Filename)), "-"), ".-_")
	if len(name) > 50 {
		name = name[:50]
	}
	if name == "" {
		name = "splash"
	}
	base := name
	for i := 2; slices.Contains(files, filepath.Join(app.splashDir(), name+".png")); i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	if err := os.MkdirAll(app.splashDir(), 0o755); err != nil {
		internal(w, err)
		return
	}
	on := splashOn(app.splashList())
	err = writeSynced(filepath.Join(app.splashDir(), name+".png"), b)
	if err == nil {
		err = app.setSplash(append(on, name+".png"))
	}
	if err != nil {
		internal(w, err)
		return
	}
	writeJSON(w, map[string]string{"name": name + ".png"})
}

func (app *webApp) handleSplashGet(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache") // a new picture may get the name of a deleted one
	b := builtinPic(name)
	if b == nil && !splashName.MatchString(name) {
		problem(w, http.StatusNotFound, "no picture "+name)
		return
	}
	// as a machine shows it, but without the QR code: that leads to the page that asks
	if q := r.URL.Query(); q.Has("menu") || q.Has("loading") {
		b, err := paint(app.splashFile(name), "", q.Has("loading") && hasPixie(name))
		if err != nil {
			internal(w, err)
			return
		}
		w.Write(b)
		return
	}
	if b != nil {
		w.Write(b)
		return
	}
	http.ServeFile(w, r, filepath.Join(app.splashDir(), name))
}

func (app *webApp) handleSplashDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !splashName.MatchString(name) {
		problem(w, http.StatusNotFound, "no picture "+name)
		return
	}
	app.splashMu.Lock()
	defer app.splashMu.Unlock()
	if err := os.Remove(filepath.Join(app.splashDir(), name)); errors.Is(err, os.ErrNotExist) {
		problem(w, http.StatusNotFound, "no picture "+name)
		return
	} else if err != nil {
		internal(w, err)
		return
	}
	if err := app.setSplash(splashOn(app.splashList())); err != nil { // an upload of the same name starts anew
		internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeSynced writes a file that is either whole or not there after a crash.
func writeSynced(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if err2 := f.Close(); err == nil {
		err = err2
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	return err
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

// readJSON decodes the body into v, or answers 400 and returns false.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(v); err != nil {
		problem(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

// problem writes an RFC 9457 error, the web UI shows its detail.
func problem(w http.ResponseWriter, status int, detail string) {
	writeProblem(w, status, map[string]any{"detail": detail})
}

func writeProblem(w http.ResponseWriter, status int, p map[string]any) {
	p["title"], p["status"] = http.StatusText(status), status
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(p)
}

// fieldErrors is what is wrong with a form, in its order. The web UI shows each at its field.
type fieldErrors []fieldError

type fieldError struct {
	Field  string `json:"field"` // its name in the JSON of the request
	Detail string `json:"detail"`
}

func (e *fieldErrors) add(field string, err error) {
	if err != nil {
		*e = append(*e, fieldError{field, err.Error()})
	}
}

// refused answers with the errors, if there are any.
func (e fieldErrors) refused(w http.ResponseWriter) bool {
	if len(e) > 0 {
		writeProblem(w, http.StatusUnprocessableEntity, map[string]any{"detail": e[0].Detail, "errors": e})
	}
	return len(e) > 0
}

func internal(w http.ResponseWriter, err error) {
	slog.Error("api", "err", err)
	problem(w, http.StatusInternalServerError, "internal error, see the server log")
}
