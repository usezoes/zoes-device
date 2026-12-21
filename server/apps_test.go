package server

import (
	"archive/tar"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/hub"
)

// shelf is a session with apps: what was asked of it, and what the file it was given held.
type shelf struct {
	device.Session
	did  []string
	held map[string]string
}

func (s *shelf) Info() device.Info { return device.Info{ID: "A", Platform: device.IOS, Booted: true} }
func (s *shelf) Close() error      { return nil }
func (s *shelf) Installed(context.Context) ([]device.App, error) {
	return []device.App{{ID: "shop", Name: "Shop"}}, nil
}
func (s *shelf) Install(_ context.Context, path string) (string, error) {
	s.held = map[string]string{}
	filepath.WalkDir(path, func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(filepath.Dir(path), p)
			s.held[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	return "shop", nil
}
func (s *shelf) Launch(_ context.Context, id string) error {
	s.did = append(s.did, "launch "+id)
	if id != "shop" {
		return device.ErrNotFound
	}
	return nil
}
func (s *shelf) Terminate(_ context.Context, id string) error {
	s.did = append(s.did, "terminate "+id)
	return nil
}
func (s *shelf) Uninstall(_ context.Context, id string) error {
	s.did = append(s.did, "uninstall "+id)
	return nil
}

func serve(t *testing.T, s *Server) *httptest.Server {
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return srv
}

type shelfBackend struct{ s *shelf }

func (b shelfBackend) Platform() device.Platform       { return device.IOS }
func (b shelfBackend) Available(context.Context) error { return nil }
func (b shelfBackend) List(context.Context) ([]device.Info, error) {
	return []device.Info{b.s.Info()}, nil
}
func (b shelfBackend) Open(context.Context, string) (device.Session, error) { return b.s, nil }

func TestAppsAreListedOpenedClosedAndRemoved(t *testing.T) {
	s := &shelf{}
	var touched int
	srv := serve(t, New(hub.New(shelfBackend{s}), Options{OnInput: func(string) { touched++ }}))
	if code, body := call(t, "GET", srv.URL+"/api/devices/A/apps", ""); code != 200 || !strings.Contains(body, `"name":"Shop"`) {
		t.Fatalf("%d %s", code, body)
	}
	for _, c := range [][3]string{{"POST", "/shop/launch"}, {"POST", "/shop/terminate"}, {"DELETE", "/shop"}} {
		if code, body := call(t, c[0], srv.URL+"/api/devices/A/apps"+c[1], ""); code != 200 {
			t.Fatalf("%v: %d %s", c, code, body)
		}
	}
	if got := strings.Join(s.did, ", "); got != "launch shop, terminate shop, uninstall shop" {
		t.Fatalf("got %s", got)
	}
	if touched != 3 {
		t.Fatalf("looking isn't input and each act is, got %d", touched)
	}
	if code, _ := call(t, "POST", srv.URL+"/api/devices/A/apps/other/launch", ""); code != http.StatusNotFound {
		t.Fatalf("got %d", code)
	}
}

func TestAnAppIsTakenAsAFileOrAsAFolderInATar(t *testing.T) {
	s := &shelf{}
	srv := serve(t, New(hub.New(shelfBackend{s}), Options{}))
	if code, body := call(t, "POST", srv.URL+"/api/devices/A/apps?name=shop.apk", "zip"); code != 200 || !strings.Contains(body, `"id":"shop"`) {
		t.Fatalf("%d %s", code, body)
	}
	if s.held["shop.apk"] != "zip" {
		t.Fatalf("got %v", s.held)
	}
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, f := range [][2]string{{"Shop.app/Info.plist", "plist"}, {"Shop.app/Assets/a.png", "png"}, {"../out", "no"}, {"Shop.app/../../out", "no"}, {"Other.app/x", "no"}} {
		w.WriteHeader(&tar.Header{Name: f[0], Mode: 0o644, Size: int64(len(f[1])), Typeflag: tar.TypeReg})
		w.Write([]byte(f[1]))
	}
	w.Close()
	if code, body := call(t, "POST", srv.URL+"/api/devices/A/apps?name=Shop.app", b.String()); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if len(s.held) != 2 || s.held["Shop.app/Info.plist"] != "plist" || s.held["Shop.app/Assets/a.png"] != "png" {
		t.Fatalf("got %v", s.held)
	}
}

func TestALinkInAnAppCantReachOutOfIt(t *testing.T) {
	s, out := &shelf{}, t.TempDir()
	srv := serve(t, New(hub.New(shelfBackend{s}), Options{}))
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	w.WriteHeader(&tar.Header{Name: "Shop.app/link", Linkname: out, Typeflag: tar.TypeSymlink})
	w.WriteHeader(&tar.Header{Name: "Shop.app/link/planted", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	w.Write([]byte("x"))
	w.Close()
	call(t, "POST", srv.URL+"/api/devices/A/apps?name=Shop.app", b.String())
	if left, _ := os.ReadDir(out); len(left) != 0 {
		t.Fatalf("%v was written outside the app", left)
	}
}

func TestWhatIsNoAppIsRefusedBeforeTheDeviceSeesIt(t *testing.T) {
	s := &shelf{}
	srv := serve(t, New(hub.New(shelfBackend{s}), Options{}))
	for _, name := range []string{"", "notes.txt", "..%2Fshop.apk", "Shop.app"} {
		if code, body := call(t, "POST", srv.URL+"/api/devices/A/apps?name="+name, "not a tar"); code != http.StatusBadRequest {
			t.Errorf("%q: %d %s", name, code, body)
		}
	}
	if s.held != nil {
		t.Fatalf("got %v", s.held)
	}
}
