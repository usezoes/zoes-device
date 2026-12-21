package server

import (
	"context"
	"strings"
	"testing"

	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/hub"
)

// maker has one emulator, and makes another.
type maker struct {
	shelfBackend
	off string
}

func (m *maker) Shutdown(_ context.Context, id string) error { m.off = id; return nil }
func (m *maker) Erase(_ context.Context, id string) (string, error) {
	m.off = id
	return "avd:" + id, nil
}
func (m *maker) Offer(context.Context) device.Offer {
	return device.Offer{Platform: device.IOS, Name: "iPhone 17", OS: "iOS 26.5"}
}
func (m *maker) Create(context.Context) (device.Info, error) {
	return device.Info{ID: "B", Name: "iPhone 17", Platform: device.IOS}, nil
}

func TestDevicesAreTurnedOffErasedAndMade(t *testing.T) {
	m := &maker{shelfBackend: shelfBackend{&shelf{}}}
	srv := serve(t, New(hub.New(m), Options{}))
	for _, c := range []struct {
		method, route, body string
		code                int
		says                string
	}{
		{"POST", "devices/A/shutdown", "", 200, `"ok":true`},
		{"POST", "devices/A/erase", "", 200, `"id":"avd:A"`},
		{"POST", "devices/nope/erase", "", 404, "no such device"},
		{"GET", "new", "", 200, `"offers":[{"platform":"ios","name":"iPhone 17","os":"iOS 26.5"}]`},
		{"POST", "new", `{"platform":"ios"}`, 200, `"id":"B"`},
		{"POST", "new", `{"platform":"android"}`, 501, "can't"},
		{"POST", "new", `?`, 400, "platform"},
	} {
		if code, body := call(t, c.method, srv.URL+"/api/"+c.route, c.body); code != c.code || !strings.Contains(body, c.says) {
			t.Errorf("%s %s: %d %s", c.method, c.route, code, body)
		}
	}
	if m.off != "A" {
		t.Fatal(m.off)
	}
}
