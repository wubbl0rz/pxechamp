package server

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rsc.io/qr"

	"github.com/wubbl0rz/pxechamp/internal/qrcode"
)

// The code is at the top right of every picture, dark on light with a border of 4 modules, right of
// the text: the menu keeps 232 pixels free there.
func TestPaint(t *testing.T) {
	const url = "http://192.168.100.100:8080/clients/52:54:00:99:00:01"
	code, _ := qr.Encode(url, qr.L)
	for _, size := range []image.Point{{1024, 768}, {640, 480}, {1920, 1080}} {
		own := image.NewGray(image.Rectangle{Max: size})
		for i := range own.Pix {
			own.Pix[i] = 0x55
		}
		var pic bytes.Buffer
		png.Encode(&pic, own)
		b, err := paint(pic.Bytes(), url, false)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		gray := func(x, y int) uint8 { return color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y }
		width, height := max(size.X, 1024), max(size.Y, 768)
		if got := img.Bounds().Size(); got != image.Pt(width, height) || gray(width/2, height/2) != 0x55 {
			t.Fatalf("%v became %v", size, got)
		}
		const dot = 5
		left := width - 32 - 185 + 4*dot
		for y := -4; y < code.Size+4; y++ {
			for x := -4; x < code.Size+4; x++ {
				if y+x == -8 || y == -4 && x == code.Size+3 { // the round corners
					continue
				}
				if dark := gray(left+x*dot+2, 32+4*dot+y*dot+2) < 0x80; dark != code.Black(x, y) {
					t.Fatalf("%v: module %d,%d is dark: %v", size, x, y, dark)
				}
			}
		}
		if g := gray(width-233, 100); size.X >= 1024 && g != 0x55 {
			t.Errorf("%v: %x where the text of the menu is", size, g)
		}
	}
}

// The address of the web UI is for people: the codes have it, no machine gets it.
func TestWebAddress(t *testing.T) {
	ts, c := newInstallApp(t)
	put := func(address string, status int, want string) {
		t.Helper()
		ts.want(t, c, "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":5,"web_address":"`+address+`"}`, status, want)
	}
	long := "https://" + strings.Repeat("a", maxWebAddress-len("https://.lan:8443")) + ".lan:8443"
	for address, want := range map[string]string{
		"pxechamp.lan": "starts with", "ftp://a": "starts with", "javascript:alert(1)": "starts with", "https://": "the name has", "https://a b": "no address",
		"https://a/x": "only the name", "https://a//": "only the name", "https://a?": "only the name", "https://a#x": "only the name", "https://me:pw@a": "only the name",
		"https://a'$(id)": "the name has", "https://bücher.de": "the name has", "https://a..b": "the name has", "https://[fe80::1%25eth0]": "the name has",
		"https://a:": "the port", "https://a:0": "the port", "https://a:65536": "the port", "https://a:x": "no address", strings.Replace(long, "a", "aa", 1): "room for 52",
	} {
		put(address, 422, `"errors":[{"field":"web_address","detail":"`)
		put(address, 422, want)
	}
	for address, want := range map[string]string{" HTTPS://PXE.Home.arpa/ ": "https://pxe.home.arpa", "http://10.0.0.9:8080": "http://10.0.0.9:8080", "https://[fd00::1]:8443/": "https://[fd00::1]:8443", "": "", long: long} {
		put(address, 204, "")
		ts.want(t, c, "GET", "/api/state", "", 200, `"web_address":"`+want+`"`)
	}

	machines := func() string {
		return ts.menu(t) + ts.get(t, "/client/picked?mac="+mac1+"&entry=quick-install") + ts.get(t, "/client/next?platform=efi&mac="+mac1)
	}
	put("", 204, "")
	plain := machines()
	put(long, 204, "")
	if got := machines(); got != plain || strings.Contains(got, ".lan") {
		t.Errorf("a machine gets the address of the web UI:\n%s", got)
	}
	ts.want(t, c, "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":5}`, 204, "") // an older page keeps it
	if got := ts.app.webURL(); got != long {
		t.Errorf("the address is %q", got)
	}
	code, _ := qrcode.Text(long + "/install/" + installer1)
	if got := ts.newInstaller(t, testToken); !strings.HasSuffix(got, "\n"+code) || strings.Count(code, "\n") != 21 {
		t.Errorf("not the code of the address in %d lines:\n%s", strings.Count(code, "\n"), got)
	}
	want, err := paint(builtinPic("Midnight"), long+"/clients/"+mac1, false)
	if got := ts.get(t, "/splash.png?mac="+mac1); err != nil || got != string(want) {
		t.Errorf("the menu has another code: %v", err)
	}
}

func TestSplashCode(t *testing.T) {
	ts := newTestApp(t)
	plain := string(builtinPic("Midnight"))
	for query, code := range map[string]bool{"": false, "?mac=x": false, "?mac=" + mac1: true} {
		if _, b := ts.call(t, http.DefaultClient, "GET", "/splash.png"+query, ""); (b != plain) != code {
			t.Errorf("%q: a code: %v", query, !code)
		}
	}
	if _, err := paint([]byte(plain[:999]), "http://s", true); err == nil {
		t.Error("painted on a broken picture")
	}
}

// The picture is painted when the machine loads the menu, and used once.
func TestPaintAhead(t *testing.T) {
	ts := newTestApp(t)
	ts.app.setSplash([]string{"Champ"})
	ts.next(t, mac1, "efi")
	want := ts.get(t, "/splash.png?mac="+mac1)
	c := ts.app.clients.byMAC[mac1]
	ts.app.paintAhead(c.IP)
	if c.ahead == nil {
		t.Fatal("nothing painted")
	}
	ts.app.setSplash([]string{"Midnight"})
	if ts.get(t, "/splash.png?mac="+mac1) != want || c.ahead != nil {
		t.Error("not the picture that was painted")
	}
	if ts.get(t, "/splash.png?mac="+mac1) == want {
		t.Error("used twice")
	}
}

// Pixie stands above the logo while an image loads, on the picture that the menu had, and her stars go
// up to the QR code, but not onto its card.
func TestLoading(t *testing.T) {
	t.Parallel()
	ts := withTool(t)
	install(t, ts.app.about.Data, "systemrescue", "13.04")
	ts.next(t, mac1, "efi")
	for id, want := range map[string]bool{"tool": true, "hwtest/20-min": true, server2025 + "/setup": true, server2025: false, "hwtest": false, "netinfo": false, "local": false, "none": false} {
		if got := strings.Contains(ts.get(t, "/client/picked?mac="+mac1+"&entry="+id), loading); got != want {
			t.Errorf("%s: Pixie %v, want %v", id, got, want)
		}
	}
	ts.app.clients.byMAC[mac1].Next = "tool"
	if s := ts.get(t, "/client/next?platform=efi&mac="+mac1); s != "#!ipxe\n"+loading+"set target tool\n" {
		t.Errorf("next boot: %q", s)
	}

	ts.app.setSplash([]string{"Midnight", "Champ", "Network"})
	pixels := func(path string) image.Image {
		t.Helper()
		img, err := png.Decode(strings.NewReader(ts.get(t, path)))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	const query = ".png?mac=" + mac1
	for range 5 { // one of the three at random
		menu, pic := pixels("/splash"+query), pixels("/loading"+query)
		area, card := image.Rect(752, 216, 1022, 676), image.Rect(807, 32, 992, 242)
		changed := 0
		for y := range 768 {
			for x := range 1024 {
				if menu.At(x, y) == pic.At(x, y) {
					continue
				}
				if p := image.Pt(x, y); !p.In(area) || p.In(card) {
					t.Fatalf("pixel %d,%d is not that of the menu", x, y)
				}
				changed++
			}
		}
		if top := (color.RGBA{0x15, 0x18, 0x1d, 0xff}); changed == 0 || pic.At(887, 561) != top {
			t.Fatalf("%d pixels of Flocke, her top is %v", changed, pic.At(887, 561))
		}
	}
	// a machine that is not known: no code, so no trail
	ts.app.setSplash([]string{"Midnight"})
	if got, want := pixels("/loading.png").At(1009, 223), pixels("/splash.png").At(1009, 223); got != want || pixels("/loading"+query).At(1009, 223) == want {
		t.Errorf("a star without a code: %v", got)
	}
}

// The page of a machine gets the path of the picture that is on its monitor, by what the machine says, and nothing
// that a page fetches changes it.
func TestPictureOnPage(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	ts.app.setSplash([]string{"Champ"})
	ts.next(t, mac1, "efi")
	n := 0 // goes on with each connection: the screen of the one before may still be there
	connect := func(cols, rows int) (say func(text string) string) {
		conn := ts.remoteSize(t, mac1, cols, rows)
		return func(text string) string {
			t.Helper()
			n++
			end := fmt.Sprintf("(%d)", n)
			conn.SetDeadline(time.Now().Add(5 * time.Second)) // not for all of them together: painting takes long on a busy machine
			if _, err := io.WriteString(conn, text+end); err != nil {
				t.Fatal(err)
			}
			_, shows := ts.watch(t, c, "/api/clients/"+mac1+"/screen")
			shows(end)
			con := ts.app.consoles.get(mac1)
			con.mu.Lock()
			defer con.mu.Unlock()
			return con.scr.picture
		}
	}
	const url = "http://10.99.0.2/loading.png..."
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	ts.get(t, "/splash.png?mac="+mac1)
	check("no picture", connect(113, 48)("menu"), "")
	say := connect(84, 44)
	check("menu", say("menu"), "/api/splash/Champ?menu")
	check("loading.png fails", say(url+" Connection timed out (https://ipxe.org/4c0a6092)\r\n"), "/api/splash/Champ?menu")
	check("loading", say(url+" ok\r\n"), "/api/splash/Champ?loading")
	ts.app.setSplash([]string{"Midnight"})
	ts.want(t, c, "GET", "/api/splash/Champ?loading", "", 200, "PNG")
	check("still loading", say("vmlinuz... ok\r\n"), "/api/splash/Champ?loading")
	check("it failed", say("http://10.99.0.2/client/failed... ok\r\n"), "/api/splash/Champ?loading") // until the menu is back
	ts.get(t, "/splash.png?again&mac="+mac1)
	check("the menu again", say(strings.Replace(url, "loading", "splash", 1)+" ok\r\n"), "/api/splash/Champ?menu")

	ts.want(t, http.DefaultClient, "GET", "/api/splash/Champ?menu", "", 401, "")
	ts.want(t, c, "GET", "/api/splash/..png?menu", "", 404, "no picture")
	small := image.NewGray(image.Rect(0, 0, 640, 480))
	var b bytes.Buffer
	png.Encode(&b, small)
	os.MkdirAll(ts.app.splashDir(), 0o755)
	os.WriteFile(filepath.Join(ts.app.splashDir(), "own.png"), b.Bytes(), 0o644)
	_, body := ts.call(t, c, "GET", "/api/splash/own.png?loading", "")
	if cfg, err := png.DecodeConfig(strings.NewReader(body)); err != nil || cfg.Width != 1024 || cfg.Height != 768 {
		t.Errorf("a small one: %v %v", cfg, err)
	}
}

// A machine in text mode, as without a monitor, fetches no picture. Its page shows one all the same, the same one
// during a start, with Pixie while an image loads.
func TestPictureInTextMode(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	ts.app.setSplash([]string{"Champ"})
	ts.next(t, mac1, "efi")
	conn := ts.remoteSize(t, mac1, 80, 25)
	_, shows := ts.watch(t, c, "/api/clients/"+mac1+"/screen")
	says := func(text, want string) {
		t.Helper()
		io.WriteString(conn, text)
		shows(want)
	}
	const base, menu, loading = "http://10.99.0.2", `"picture":"/api/splash/Champ?menu"`, `"picture":"/api/splash/Champ?loading"`
	says("\x1b[2J\x1b[37m\x1b[44m one \x1b[43mtwo\x1b[44m \x1b[0m\r\n", "38;2;26;20;8;48;2;232;176;32mtwo\",")
	says(base+"/client/next... ok\r\n", menu)
	ts.app.setSplash([]string{"Midnight"})
	ts.pick(t, "tool")
	says(base+"/client/picked... ok\r\n", loading)
	ts.app.clients.mu.Lock()
	ts.app.clients.byMAC[mac1].loading = nil // all of it is there
	ts.app.clients.mu.Unlock()
	says(base+"/client/watcher... ok\r\nstarts", "starts")
	if got := ts.app.consoles.get(mac1).scr.picture; got != "/api/splash/Champ?loading" {
		t.Errorf("before the kernel starts: %q", got)
	}
	ts.get(t, "/client/failed?mac="+mac1+"&entry=tool")
	says(base+"/client/failed... ok\r\n", menu)
}

// What the page behind the code says: the image did not start, the key is not enrolled.
func TestBootFailed(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	failed := func(id string) {
		t.Helper()
		ts.want(t, http.DefaultClient, "GET", "/client/failed?mac="+mac1+"&entry="+id, "", 200, noWish)
	}
	failed("tool") // not known yet
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, "[]")
	ts.want(t, http.DefaultClient, "GET", "/client/next?mac="+mac1+"&platform=efi&secure=signed", "", 200, noWish)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"needs_key":true`)
	// the key is enrolled, but our iPXE did not start
	ts.want(t, http.DefaultClient, "GET", "/client/next?mac="+mac1+"&platform=efi&secure=signed1", "", 200, noWish)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"needs_key":false`)

	ts.pick(t, "tool")
	failed("/enroll") // no image
	failed("netinfo") // not what it started
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"result":"loading"`)
	failed("tool")
	const broken = `"result":"broken","reason":"The machine could not start it, `
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, broken)
	ts.want(t, c, "GET", "/api/v1/machines/"+mac1+"/log", "", 200, "Boot failed: Tool")
	ts.pick(t, "local") // the menu times out: the reason stays
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, broken)
}
