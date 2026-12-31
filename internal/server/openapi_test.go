package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// notPublic are the routes that web/static/openapi.yaml leaves out, and why. A new route goes in
// here, or into the file and tokenRoutes.
var notPublic = map[string]string{
	"/":                                      "the web UI",
	"/api/":                                  "the API itself, and what it does not have",
	"GET /api/auth":                          "login",
	"POST /api/setup":                        "login",
	"POST /api/login":                        "login",
	"POST /api/logout":                       "login",
	"PUT /api/password":                      "login",
	"GET /api/state":                         "settings, and what is on the server",
	"GET /api/tokens":                        "a token must not make others",
	"POST /api/tokens":                       "a token must not make others",
	"DELETE /api/tokens/{id}":                "a token must not make others",
	"PUT /api/entries/{id}":                  "adds and deletes images, sets kernel arguments",
	"POST /api/isos":                         "adds and deletes images",
	"POST /api/isos/{file}":                  "adds and deletes images",
	"PUT /api/isos/{file}":                   "adds and deletes images",
	"DELETE /api/isos/{file}":                "adds and deletes images",
	"GET /api/uefi-shell":                    "files that machines run",
	"DELETE /api/uefi-shell":                 "files that machines run",
	"POST /api/uefi-shell/{file}":            "files that machines run",
	"DELETE /api/uefi-shell/{file}":          "files that machines run",
	"GET /api/freedos":                       "files that machines run",
	"DELETE /api/freedos":                    "files that machines run",
	"POST /api/freedos/{file}":               "files that machines run",
	"DELETE /api/freedos/{file}":             "files that machines run",
	"GET /api/drivers":                       "files that machines run",
	"POST /api/drivers/{name}":               "files that machines run",
	"POST /api/drivers/{name}/unpack":        "files that machines run",
	"DELETE /api/drivers/{name}":             "files that machines run",
	"GET /api/uefi-shell/{file}/unpack":      "files that machines run",
	"POST /api/uefi-shell/{file}/unpack":     "files that machines run",
	"GET /api/freedos/{file}/unpack":         "files that machines run",
	"POST /api/freedos/{file}/unpack":        "files that machines run",
	"PUT /api/settings":                      "settings",
	"DELETE /api/logs":                       "deletes the logs of all machines",
	"POST /api/upgrade":                      "replaces the program on the server",
	"POST /api/upgrade/look":                 "belongs to the settings",
	"GET /api/log":                           "what happens on the server, and who uses it",
	"POST /api/splash":                       "settings",
	"GET /api/themes/{name}":                 "settings",
	"GET /api/splash/{name}":                 "settings",
	"PUT /api/splash/{name}":                 "settings",
	"DELETE /api/splash/{name}":              "settings",
	"POST /api/clients":                      "adds machines by hand, after a look at what was found",
	"GET /api/clients/find":                  "tells what else is in the network",
	"POST /api/clients/find":                 "tells what else is in the network",
	"DELETE /api/clients/{mac}":              "deletes the name and the history of a machine",
	"GET /api/clients/{mac}/screen":          "whoever sees the screen sees passwords",
	"GET /api/clients/{mac}/messages":        "belongs to the screen",
	"POST /api/clients/{mac}/keys":           "keys are full control of the machine",
	"POST /api/clients/{mac}/start":          "belongs to the screen",
	"GET /api/clients/{mac}/shell":           "a shell is full control of the machine",
	"GET /api/clients/{mac}/file":            "files are written as root",
	"GET /api/install/plans":                 "belongs to the next one",
	"POST /api/install/plans":                "erases disks",
	"GET /api/install/{mac}":                 "has the password of the new system",
	"PUT /api/install/{mac}":                 "erases a disk",
	"GET /api/install/defaults":              "SSH keys and scripts",
	"PUT /api/install/defaults":              "password of new systems",
	"POST /api/install/keys":                 "SSH keys",
	"DELETE /api/install/keys/{fingerprint}": "SSH keys",
	"POST /api/install/scripts":              "scripts run as root in new systems",
	"PUT /api/install/scripts/{id}":          "scripts run as root in new systems",
	"DELETE /api/install/scripts/{id}":       "scripts run as root in new systems",
	"PUT /api/install/windows-defaults":      "like the other defaults",
	"POST /api/install/answer-files":         "answer files can hold passwords",
	"DELETE /api/install/answer-files/{id}":  "answer files can hold passwords",
	"GET /api/dev":                           "dev builds only",
	"POST /api/dev/reset-password":           "dev builds only",
	"POST /api/dev/fake":                     "dev builds only",
	"DELETE /api/dev/fake":                   "dev builds only",
	"POST /api/dev/clients":                  "dev builds only",
	"DELETE /api/dev/clients":                "dev builds only",
	"GET /fake/{id}/{file}":                  "dev builds only",
	"GET /boot.ipxe":                         "for machines that boot, without a login",
	"GET /splash.png":                        "for machines that boot, without a login",
	"GET /loading.png":                       "for machines that boot, without a login",
	"GET /files/{id}/{path...}":              "for machines that boot, without a login",
	"GET /custom/uefi-shell/{file}":          "for machines that boot, without a login",
	"GET /custom/freedos/{file}":             "for machines that boot, without a login",
	"GET /client/uefi-shell":                 "for machines that boot, without a login",
	"GET /client/freedos":                    "for machines that boot, without a login",
	"GET /client/next":                       "for machines that boot, without a login",
	"GET /client/picked":                     "for machines that boot, without a login",
	"GET /client/failed":                     "for machines that boot, without a login",
	"GET /client/grub":                       "for machines that boot, without a login",
	"GET /client/console":                    "for machines that boot, without a login",
	"GET /client/watcher":                    "for machines that boot, without a login",
	"GET /client/linux":                      "for machines that boot, without a login",
	"GET /client/timezone":                   "for machines that boot, without a login",
	"POST /client/install":                   "for machines that boot, without a login",
	"POST /client/report":                    "for machines that boot, without a login",
	"POST /client/hwtest":                    "for machines that boot, without a login",
	"POST /client/hardware":                  "for machines that boot, without a login",
	"POST /client/key":                       "for machines that boot, without a login",
	"POST /client/disk":                      "for machines that boot, without a login",
	"GET /client/pxechamp.cer":               "for machines that boot, without a login",
	"GET /client/mmx64.efi":                  "for machines that boot, without a login",
	"GET /client/wimboot":                    "for machines that boot, without a login",
	"GET /healthz":                           "for monitoring, without a login",
}

// routes are all patterns that the server registers, of dev builds too.
func routes(t *testing.T) []string {
	files, _ := filepath.Glob("internal/server/*.go")
	var list []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, m := range regexp.MustCompile(`\.Handle(?:Func)?\(([^,]+),`).FindAllStringSubmatch(string(b), -1) {
			p := strings.Trim(m[1], `"`)
			if p == m[1] {
				t.Errorf("%s: the route %s is no plain string, so nobody can check it", f, p)
			}
			list = append(list, p)
		}
	}
	return list
}

type apiSpec struct {
	Paths      map[string]map[string]struct{ Responses map[string]any }
	Components map[string]any
}

func loadSpec(t *testing.T) (s apiSpec) {
	t.Helper()
	b, err := os.ReadFile("web/static/openapi.yaml")
	if err == nil {
		err = yaml.Unmarshal(b, &s)
	}
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Every route is public, so in the description and open to tokens, or on the list above.
func TestRoutesDescribed(t *testing.T) {
	described := map[string]bool{}
	for path, ops := range loadSpec(t).Paths {
		for method := range ops {
			described[strings.ToUpper(method)+" "+path] = true
		}
	}
	all := routes(t)
	for _, r := range all {
		if _, private := notPublic[r]; described[r] == private {
			t.Errorf("%s: described %v, on the list notPublic %v, want one of them", r, described[r], private)
		}
		if _, open := tokenRoutes[r]; open != described[r] {
			t.Errorf("%s: open to tokens %v, described %v", r, open, described[r])
		}
	}
	for _, r := range slices.Concat(slices.Collect(maps.Keys(described)), slices.Collect(maps.Keys(tokenRoutes)), slices.Collect(maps.Keys(notPublic))) {
		if !slices.Contains(all, r) {
			t.Errorf("%s: the server has no such route", r)
		}
	}
}

// Scripts get every event, so each one is in the description.
func TestEventsDescribed(t *testing.T) {
	spec, _ := os.ReadFile("web/static/openapi.yaml")
	files, _ := filepath.Glob("internal/server/*.go")
	sent := map[string]bool{"ping": true}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		for _, m := range regexp.MustCompile(`\bev\.send\("(\w+)"`).FindAllStringSubmatch(string(b), -1) {
			sent[m[1]] = true
		}
	}
	described := map[string]bool{}
	for _, m := range regexp.MustCompile("(?m)^ +\\| `(\\w+)` \\|").FindAllStringSubmatch(string(spec), -1) {
		described[m[1]] = true
	}
	if !maps.Equal(sent, described) {
		t.Errorf("the server sends %v, described are %v", sent, described)
	}
}

// fields lists the fields of a schema with their types, and checks the examples.
func (s apiSpec) fields(t *testing.T, schema map[string]any, path string, into map[string]string) {
	if ref, ok := schema["$ref"].(string); ok {
		name := strings.TrimPrefix(ref, "#/components/schemas/")
		schema, ok = s.Components["schemas"].(map[string]any)[name].(map[string]any)
		if !ok {
			t.Fatalf("%s: no schema %s", path, name)
		}
	}
	kind := fmt.Sprint(schema["type"])
	if list, ok := schema["type"].([]any); ok { // [object, "null"]
		kind = fmt.Sprint(list[0])
	}
	into[path] = kind
	switch kind {
	case "object":
		for name, p := range schema["properties"].(map[string]any) {
			s.fields(t, p.(map[string]any), path+"."+name, into)
		}
	case "array":
		s.fields(t, schema["items"].(map[string]any), path+"[]", into)
	default:
		if got := jsonKind(schema["example"]); path != "" && !strings.HasSuffix(path, "[]") && got != kind {
			t.Errorf("%s: the example is of type %s, want %s", path, got, kind)
		}
	}
}

func jsonKind(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case bool:
		return "boolean"
	case int, float64:
		return "integer"
	}
	return fmt.Sprintf("%T", v)
}

// sent lists the fields of an answer in the same way.
func sent(v any, path string, into map[string]string) {
	switch v := v.(type) {
	case map[string]any:
		into[path] = "object"
		for name, f := range v {
			sent(f, path+"."+name, into)
		}
	case []any:
		into[path] = "array"
		for _, e := range v {
			sent(e, path+"[]", into)
		}
	default:
		into[path] = jsonKind(v)
	}
}

// fill sets every field that JSON shows, so that none is left out.
func fill(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem())
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0))
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() || f.Anonymous {
				fill(v.Field(i))
			}
		}
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64:
		if v.CanSet() {
			v.SetInt(1)
		}
	}
}

func filled[T any]() (v T) {
	fill(reflect.ValueOf(&v).Elem())
	return v
}

// The description has the fields that the server sends, no more and no less, with their types.
func TestAnswersDescribed(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	_, body := ts.call(t, c, "GET", "/api/v1/images", "")
	var images map[string]any
	if err := json.Unmarshal([]byte(body), &images); err != nil {
		t.Fatal(err)
	}
	images["images"] = filled[[]entryJSON]()
	images["isos"] = filled[[]isoJSON]()
	images["plugins"] = filled[[]pluginFault]()
	spec := loadSpec(t)
	for path, answer := range map[string]any{"/api/v1/images": images, "/api/v1/machines": filled[[]clientJSON](), "/api/v1/machines/{mac}": filled[detailsJSON](), "/api/v1/machines/{mac}/log": filled[[]logLine](), "/api/v1/machines/{mac}/logs/{log}": filled[[]logLine]()} {
		b, _ := json.Marshal(answer)
		var v any
		json.Unmarshal(b, &v)
		got, want := map[string]string{}, map[string]string{}
		sent(v, "", got)
		content := spec.Paths[path]["get"].Responses["200"].(map[string]any)["content"].(map[string]any)
		spec.fields(t, content["application/json"].(map[string]any)["schema"].(map[string]any), "", want)
		for f := range maps.Keys(got) {
			if want[f] != got[f] {
				t.Errorf("%s sends %s (%s), described as %q", path, f, got[f], want[f])
			}
		}
		for f := range maps.Keys(want) {
			if got[f] == "" {
				t.Errorf("%s: %s is described, but not sent", path, f)
			}
		}
	}
}
