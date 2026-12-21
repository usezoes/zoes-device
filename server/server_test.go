package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/hub"
)

type fakeBackend struct{ sess *fakeSession }

func (b *fakeBackend) Platform() device.Platform       { return device.IOS }
func (b *fakeBackend) Available(context.Context) error { return nil }
func (b *fakeBackend) List(context.Context) ([]device.Info, error) {
	return []device.Info{b.sess.Info()}, nil
}
func (b *fakeBackend) Open(_ context.Context, id string) (device.Session, error) {
	if id != "A" {
		return nil, device.ErrNotFound
	}
	return b.sess, nil
}
func (b *fakeBackend) Requirements(context.Context) []device.Requirement {
	return []device.Requirement{{Name: "idb_companion", Found: "1.7.8"}}
}

type fakeSession struct {
	device.Session
	mu      sync.Mutex
	values  map[string]string
	rotated device.Orientation
	apps    chan device.App
	lastPID int
}

func (s *fakeSession) Info() device.Info {
	return device.Info{ID: "A", Name: "Phone", Platform: device.IOS, Booted: true}
}
func (s *fakeSession) Close() error { return nil }
func (s *fakeSession) Settings() []device.Setting {
	return []device.Setting{
		{Key: "appearance", Label: "Appearance", Kind: device.Choice, Options: []device.Option{{Value: "light"}, {Value: "dark"}}},
		{Key: "reduce-motion", Label: "Reduce Motion", Kind: device.Toggle},
	}
}
func (s *fakeSession) ReadSettings(context.Context) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]string{"appearance": s.values["appearance"], "reduce-motion": s.values["reduce-motion"]}, nil
}
func (s *fakeSession) SetSetting(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = value
	return nil
}
func (s *fakeSession) Rotate(_ context.Context, o device.Orientation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rotated = o
	return nil
}
func (s *fakeSession) WatchApps(ctx context.Context) (<-chan device.App, error) {
	out := make(chan device.App)
	go func() {
		defer close(out)
		for {
			select {
			case a := <-s.apps:
				out <- a
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}
func (s *fakeSession) AppIcon(_ context.Context, id string) ([]byte, error) {
	if id != "com.example" {
		return nil, device.ErrNotFound
	}
	return []byte("\x89PNG"), nil
}
func (s *fakeSession) Usage(_ context.Context, a device.App) (device.Usage, error) {
	s.mu.Lock()
	s.lastPID = a.PID
	s.mu.Unlock()
	return device.Usage{CPU: 12.5, MemMB: 80}, nil
}

func newServer(t *testing.T) (*httptest.Server, *fakeSession) {
	sess := &fakeSession{values: map[string]string{"appearance": "light", "reduce-motion": "off"}, apps: make(chan device.App, 1)}
	h := hub.New(&fakeBackend{sess: sess})
	t.Cleanup(func() { h.Close() })
	srv := httptest.NewServer(http.StripPrefix("/sim/token", New(h, Options{})))
	t.Cleanup(srv.Close)
	return srv, sess
}

func call(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

func TestThePageAndItsAPIWorkUnderAPrefix(t *testing.T) {
	srv, _ := newServer(t)
	base := srv.URL + "/sim/token/"
	if code, body := call(t, "GET", base, ""); code != 200 || !strings.Contains(body, "app.js") {
		t.Fatalf("page: %d %.100s", code, body)
	}
	if code, body := call(t, "GET", base+"api/devices", ""); code != 200 || !strings.Contains(body, `"id":"A"`) {
		t.Fatalf("devices: %d %s", code, body)
	}
	if code, body := call(t, "GET", base+"api/setup", ""); code != 200 || !strings.Contains(body, "idb_companion") {
		t.Fatalf("setup: %d %s", code, body)
	}
}

func TestSettingsChangeOnlyToValuesTheyList(t *testing.T) {
	srv, sess := newServer(t)
	base := srv.URL + "/sim/token/api/devices/A/settings"
	if code, _ := call(t, "POST", base, `{"key":"appearance","value":"dark"}`); code != 200 {
		t.Fatalf("set appearance: %d", code)
	}
	for _, bad := range []string{`{"key":"appearance","value":"--help"}`, `{"key":"nope","value":"on"}`, `{"key":"reduce-motion","value":"maybe"}`} {
		if code, _ := call(t, "POST", base, bad); code != 400 {
			t.Errorf("%s got %d, want 400", bad, code)
		}
	}
	code, body := call(t, "GET", base, "")
	var got struct {
		Settings []device.Setting
		Values   map[string]string
	}
	json.Unmarshal([]byte(body), &got)
	if code != 200 || len(got.Settings) != 2 || got.Values["appearance"] != "dark" || sess.values["appearance"] != "dark" {
		t.Fatalf("settings: %d %s", code, body)
	}
}

func TestInputRotatesAndRefusesWhatTheDeviceCantDo(t *testing.T) {
	srv, sess := newServer(t)
	base := srv.URL + "/sim/token/api/devices/A/input"
	if code, _ := call(t, "POST", base, `{"type":"rotate","orientation":"landscape_left"}`); code != 200 || sess.rotated != device.LandscapeLeft {
		t.Fatalf("rotate: %d %q", code, sess.rotated)
	}
	if code, _ := call(t, "POST", base, `{"type":"key","code":"KeyA","down":true}`); code != 501 {
		t.Fatalf("a key to a device without a keyboard got %d, want 501", code)
	}
	if code, _ := call(t, "POST", base, `{"type":"dance"}`); code != 400 {
		t.Fatalf("an unknown message got %d, want 400", code)
	}
}

func TestTheAppInFrontArrivesAsAnEvent(t *testing.T) {
	srv, sess := newServer(t)
	sess.apps <- device.App{ID: "com.example", Name: "Example", PID: 42}
	r, err := http.Get(srv.URL + "/sim/token/api/devices/A/app")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if ct := r.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	sc := bufio.NewScanner(r.Body)
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			var a device.App
			json.Unmarshal([]byte(data), &a)
			if a.ID != "com.example" || a.PID != 42 {
				t.Fatalf("app %+v", a)
			}
			break
		}
	}
	if code, body := call(t, "GET", srv.URL+"/sim/token/api/devices/A/usage?app=com.example&pid=42", ""); code != 200 || !strings.Contains(body, `"cpu":12.5`) || sess.lastPID != 42 {
		t.Fatalf("usage: %d %s", code, body)
	}
	if code, _ := call(t, "GET", srv.URL+"/sim/token/api/devices/A/apps/com.example/icon", ""); code != 200 {
		t.Fatalf("icon: %d", code)
	}
	if code, _ := call(t, "GET", srv.URL+"/sim/token/api/devices/A/apps/other/icon", ""); code != 404 {
		t.Fatalf("missing icon: %d", code)
	}
}

func TestWhatAViewerDoesToADeviceIsToldAndWhatItReadsIsNot(t *testing.T) {
	sess := &fakeSession{values: map[string]string{"appearance": "light"}, apps: make(chan device.App, 1)}
	h := hub.New(&fakeBackend{sess: sess})
	defer h.Close()
	var told []string
	srv := httptest.NewServer(New(h, Options{OnInput: func(id string) { told = append(told, id) }}))
	defer srv.Close()
	at := srv.URL + "/api/devices/A/"
	call(t, "GET", at+"settings", "")
	if len(told) != 0 {
		t.Fatalf("told of a read: %v", told)
	}
	call(t, "POST", at+"input", `{"type":"rotate","orientation":"portrait"}`)
	call(t, "POST", at+"settings", `{"key":"appearance","value":"dark"}`)
	if len(told) != 2 || told[0] != "A" {
		t.Fatalf("%v", told)
	}
}
