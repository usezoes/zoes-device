package android

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// These need a booted device like the tests in device_test.go. They change the device's settings and put them back.

func TestEverySettingRoundTripsThroughTheDevice(t *testing.T) {
	s := openDevice(t).(*session)
	ctx := context.Background()
	for _, st := range s.Settings() {
		before, err := s.ReadSettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		orig, ok := before[st.Key]
		if !ok {
			t.Errorf("%s isn't readable", st.Key)
			continue
		}
		values := []string{"on", "off"}
		if st.Kind != device.Toggle {
			values = values[:0]
			for _, o := range st.Options {
				values = append(values, o.Value)
			}
		}
		for _, v := range values {
			if err := s.SetSetting(ctx, st.Key, v); err != nil {
				t.Errorf("%s=%s: %v", st.Key, v, err)
				continue
			}
			time.Sleep(200 * time.Millisecond)
			if got, _ := s.ReadSettings(ctx); got[st.Key] != v {
				t.Errorf("%s=%s reads back as %q", st.Key, v, got[st.Key])
			}
		}
		if err := s.SetSetting(ctx, st.Key, orig); err != nil {
			t.Errorf("restoring %s=%s: %v", st.Key, orig, err)
		}
	}
}

func TestTheFrontAppFollowsWhatIsLaunched(t *testing.T) {
	s := openDevice(t).(*session)
	shell(t, s, "input", "keyevent", "3")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ch, err := s.WatchApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first := <-ch
	t.Logf("first: %+v", first)
	if !first.Home || first.Name != "Home" {
		t.Fatalf("the launcher isn't Home: %+v", first)
	}
	// Cleared, since Settings would otherwise come back on the page another test left, which may be another app's.
	shell(t, s, "am", "start", "--activity-clear-task", "-a", "android.settings.SETTINGS")
	var app device.App
	for app = range ch {
		t.Logf("then: %+v", app)
		if app.ID == "com.android.settings" {
			break
		}
	}
	if app.ID != "com.android.settings" || app.PID == 0 || app.Version == "" || app.Home {
		t.Fatalf("settings came up as %+v", app)
	}
	u, err := s.Usage(ctx, device.App{ID: app.ID})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("usage by id: %+v", u)
	if u.MemMB == 0 {
		t.Errorf("no memory in %+v", u)
	}
	if u, err = s.Usage(ctx, app); err != nil || u.MemMB == 0 {
		t.Errorf("usage by pid: %+v, %v", u, err)
	}
	shell(t, s, "input", "keyevent", "3")
	cancel()
	for range ch {
	}
}

func TestRotatingTurnsTheScreen(t *testing.T) {
	s := openDevice(t).(*session)
	ctx := context.Background()
	t.Cleanup(func() { s.Rotate(ctx, device.Portrait) })
	shell(t, s, "am", "start", "-W", "-a", "android.settings.SETTINGS") // the launcher stays upright
	for o, landscape := range map[device.Orientation]bool{device.LandscapeLeft: true, device.LandscapeRight: true, device.PortraitUpsideDown: false, device.Portrait: false} {
		if err := s.Rotate(ctx, o); err != nil {
			t.Fatal(err)
		}
		if sc := s.Screen(); (sc.Width > sc.Height) != landscape {
			t.Errorf("%s: the screen reads %+v", o, sc)
		}
	}
}

func TestKeysTypeIntoAField(t *testing.T) {
	s := openDevice(t).(*session)
	openSettings(t, s)
	ctx := context.Background()
	els, err := s.UI(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, el := range els {
		if el.Label == "Search settings" || strings.HasSuffix(el.ID, "search_action_bar") {
			x, y := el.Frame.X+el.Frame.W/2, el.Frame.Y+el.Frame.H/2
			s.Touch(ctx, device.Touch{Phase: device.Down, X: x, Y: y})
			s.Touch(ctx, device.Touch{Phase: device.Up, X: x, Y: y})
			break
		}
	}
	time.Sleep(1500 * time.Millisecond)
	for _, k := range []device.Key{
		{Code: "ShiftLeft", Down: true}, {Code: "KeyW", Down: true}, {Code: "KeyW", Down: false}, {Code: "ShiftLeft", Down: false},
		{Code: "KeyI", Down: true}, {Code: "KeyI", Down: false}, {Code: "NoSuchKey", Down: true},
		{Code: "KeyF", Down: true}, {Code: "KeyF", Down: false}, {Code: "KeyI", Down: true}, {Code: "KeyI", Down: false},
	} {
		if err := s.Key(ctx, k); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(time.Second)
	els, err = s.UI(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(els, func(e device.Element) bool { return e.Label == "Wifi" || e.Value == "Wifi" }) {
		t.Fatalf("no field holds Wifi among %d elements", len(els))
	}
	s.Press(ctx, device.Back)
	s.Press(ctx, device.Home)
}

func TestRequirementsAreFoundOnThisMachine(t *testing.T) {
	openDevice(t)
	start := time.Now()
	reqs := Backend{}.Requirements(context.Background())
	t.Logf("%+v in %s", reqs, time.Since(start))
	if len(reqs) != 1 || reqs[0].Found == "" {
		t.Fatalf("got %+v", reqs)
	}
}
