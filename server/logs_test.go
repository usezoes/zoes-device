package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/hub"
)

// talker is a device whose log is what a test writes to it.
type talker struct {
	*fakeSession
	say   chan device.Line
	asked chan device.LogAsk
}

func (d *talker) Platform() device.Platform                            { return device.IOS }
func (d *talker) Available(context.Context) error                      { return nil }
func (d *talker) List(context.Context) ([]device.Info, error)          { return []device.Info{d.Info()}, nil }
func (d *talker) Open(context.Context, string) (device.Session, error) { return d, nil }
func (d *talker) Logs(ctx context.Context, q device.LogAsk, on func(device.Line)) error {
	d.asked <- q
	for l := range d.say {
		on(l)
	}
	return errors.New("the simulator shut down")
}
func (d *talker) Crashes(context.Context) ([]device.Crash, error) {
	return []device.Crash{{ID: "1", App: "shop", What: "divide by zero"}}, nil
}

func TestALogStreamsTheLinesAskedForAndSaysWhyItEnded(t *testing.T) {
	d := &talker{&fakeSession{}, make(chan device.Line), make(chan device.LogAsk, 1)}
	h := hub.New(d)
	defer h.Close()
	srv := httptest.NewServer(New(h, Options{}))
	defer srv.Close()
	r, err := http.Get(srv.URL + "/api/devices/A/logs?app=shop&level=warn&q=cart")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if q := <-d.asked; q.App != "shop" || !q.Follow || q.Since.IsZero() {
		t.Fatalf("%+v", q)
	}
	for _, l := range []device.Line{{Level: "info", Text: "cart opened"}, {Level: "error", Text: "Cart is empty"}, {Level: "fatal", Text: "no texture"}} {
		d.say <- l
	}
	lines := bufio.NewScanner(r.Body)
	next := func() (v logged) {
		for lines.Scan() {
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				json.Unmarshal([]byte(data), &v)
				break
			}
		}
		return
	}
	if v := next(); len(v.Lines) != 1 || v.Lines[0].Text != "Cart is empty" {
		t.Fatalf("%+v", v)
	}
	close(d.say)
	if v := next(); v.Error != "the simulator shut down" {
		t.Fatalf("%+v", v)
	}
}

func TestCrashesAreListedAndADeviceWithoutALogSaysSo(t *testing.T) {
	d := &talker{&fakeSession{}, make(chan device.Line), make(chan device.LogAsk, 1)}
	h := hub.New(d)
	defer h.Close()
	srv := httptest.NewServer(New(h, Options{}))
	defer srv.Close()
	if code, body := call(t, "GET", srv.URL+"/api/devices/A/crashes", ""); code != 200 || !strings.Contains(body, "divide by zero") {
		t.Fatalf("%d %s", code, body)
	}
	plain, _ := newServer(t)
	if code, _ := call(t, "GET", plain.URL+"/sim/token/api/devices/A/crashes", ""); code != http.StatusNotImplemented {
		t.Fatal(code)
	}
}
